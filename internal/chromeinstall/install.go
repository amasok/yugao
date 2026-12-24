// Package chromeinstall puts, and takes away, what Chrome needs to run `yugao chrome host`
// (openspec/changes/archive/2026-12-24-chrome-ask design-bridge.md 4 章, ADR 0120): the extension's folder
// (embedded, ext/), the small shell script that starts yugao with the environment decided
// now, and the JSON Chrome reads to find that script. What Chrome will run, outside any
// agent's sandbox, is decided here: the places are checked (place.go), and the caller shows
// the Plan and asks the user on a terminal before Install. After the y the Plan is made
// again, and written only when it is the Same; there is no flag to skip the question. Only
// cmd/yugao imports the package.
//
// The extension (ext/): where.js tells the worker the URL's pull request; github.js is the
// one file that touches GitHub's HTML; frame.*, panel.* and talk.* draw the talks; worker.js
// speaks to the host; words.js has every word, in both languages. Each says the rest at its
// top.
//
// The tests write in a temporary HOME only, never in the user's Chrome. ext_test.go checks
// the extension's files as text; testdata/browser runs them in Chrome for Testing (npm run
// chrome:test, chrome:attack, chrome:page: a host and GitHub pages made up), and shots.mjs
// takes pictures. The real host is internal/wire's TestChromeBrowser, GitHub's real page its
// TestChromeGitHub (scripts/chrome_github.sh; chrome-github.yml runs it every day). The
// signed-in screens are checked by a person before a release
// (docs/design/chrome-release-check.md).
package chromeinstall

import (
	"bytes"
	"embed"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strconv"
	"strings"
	"unicode"

	"github.com/amasok/yugao/internal/env"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/safefile"
	"github.com/amasok/yugao/internal/strictjson"
	"github.com/amasok/yugao/internal/xdg"
)

//go:embed ext
var extFiles embed.FS

// HostName is the native messaging host's name, and the JSON file's.
const HostName = "io.github.amasok.yugao"

// hostMark is the second line of the script: how yugao knows its own.
const hostMark = "# yugao chrome host: written by yugao chrome install"

// envNames are the variables written in the script besides PATH: nothing else of the
// terminal's (tokens and such) is copied.
var envNames = []string{"XDG_CONFIG_HOME", "XDG_DATA_HOME", "XDG_STATE_HOME", "XDG_CACHE_HOME"}

// Options are what a plan is made from.
type Options struct {
	Env  env.Env
	GOOS string // runtime.GOOS
	// Executable is the yugao running now (os.Executable).
	Executable string
	// Version is this yugao's, which the extension tells the host.
	Version string
	// Origin is the one extension the host takes (chromehost.Origin).
	Origin string
	// Inside reports whether a path is in a registered repository.
	Inside func(path string) bool
	// Temporary reports whether a path is in a temporary folder (nil: Temporary's rule).
	Temporary func(path string) bool
}

// Program is one the script runs, as the user is shown it.
type Program struct {
	Path string
	// Group: the group may write it or a folder it is in (Homebrew's usual form).
	Group bool
}

// Var is one variable of the environment.
type Var struct{ Name, Value string }

// Plan is what Install will do.
type Plan struct {
	Yugao, Git Program
	Env        []Var // of envNames, those decided
	Places

	o      Options
	script string
	native []byte
}

// Places are where things are put.
type Places struct {
	Extension string // the folder to read in Chrome
	Host      string // the script
	JSON      string // what Chrome looks for
}

func placesOf(o Options) (Places, error) {
	home, err := env.Home(o.Env)
	data := xdg.DataDir(o.Env)
	if err != nil || !filepath.IsAbs(home) || data == "" {
		return Places{}, i18n.Errorf(tNoHome)
	}
	var chrome string
	switch o.GOOS {
	case "darwin":
		chrome = filepath.Join(home, "Library", "Application Support", "Google", "Chrome")
	case "linux":
		chrome = filepath.Join(home, ".config", "google-chrome")
	default:
		return Places{}, i18n.Errorf(tUnsupported)
	}
	dir := filepath.Join(data, "chrome")
	return Places{Extension: filepath.Join(dir, "extension"), Host: filepath.Join(dir, "host"),
		JSON: filepath.Join(chrome, "NativeMessagingHosts", HostName+".json")}, nil
}

// NewPlan decides what Install would do now and checks every place; nothing is written.
func NewPlan(o Options) (*Plan, error) {
	if o.Temporary == nil {
		o.Temporary = func(p string) bool { return Temporary(o.Env, p) }
	}
	places, err := placesOf(o)
	if err != nil {
		return nil, err
	}
	p := &Plan{Places: places, o: o}
	if p.Yugao, err = o.yugao(); err != nil {
		return nil, err
	}
	git, err := env.LookPath(o.Env, "git")
	if err != nil || !filepath.IsAbs(git) {
		return nil, i18n.Errorf(tNoGit)
	}
	if strings.Contains(filepath.Dir(git), ":") {
		return nil, i18n.Errorf(tGitColon, shown(git))
	}
	p.Git.Path = git
	if _, p.Git.Group, err = o.checkProgram(git); err != nil {
		return nil, err
	}
	for _, n := range envNames {
		if v := env.Get(o.Env, n); filepath.IsAbs(v) {
			p.Env = append(p.Env, Var{n, v})
		}
	}
	if err := p.checkPlaces(); err != nil {
		return nil, err
	}
	if p.script, err = p.scriptText(); err != nil {
		return nil, err
	}
	if p.native, err = json.MarshalIndent(nativeHost{Name: HostName, Description: "yugao chrome host", Path: p.Host,
		Type: "stdio", Origins: []string{o.Origin}}, "", "  "); err != nil {
		return nil, err
	}
	return p, nil
}

// yugao is the program the script runs: the yugao found in PATH when it is the one running
// (a link that stays over updates), else the running file itself.
func (o Options) yugao() (Program, error) {
	path := o.Executable
	if q, err := env.LookPath(o.Env, "yugao"); err == nil && filepath.IsAbs(q) {
		a, err1 := os.Stat(q)
		b, err2 := os.Stat(o.Executable)
		if err1 == nil && err2 == nil && os.SameFile(a, b) {
			path = q
		}
	}
	if !filepath.IsAbs(path) {
		return Program{}, i18n.Errorf(tNotFile, shown(path))
	}
	end, group, err := o.checkProgram(path)
	if err != nil {
		return Program{}, err
	}
	if o.Temporary(path) || o.Temporary(end) {
		return Program{}, i18n.Errorf(tTemporary, shown(path))
	}
	return Program{Path: path, Group: group}, nil
}

// Temporary reports whether p is in a temporary folder, where go run builds.
func Temporary(e env.Env, p string) bool {
	for _, d := range []string{env.Get(e, "TMPDIR"), "/tmp", "/private/tmp", "/var/tmp", "/private/var/tmp", "/var/folders", "/private/var/folders"} {
		if filepath.IsAbs(d) && safefile.Within(p, d) {
			return true
		}
	}
	for _, name := range split(p) {
		if strings.HasPrefix(name, "go-build") {
			return true
		}
	}
	return false
}

// checkPlaces refuses the places and what is there: only what yugao put there is replaced.
func (p *Plan) checkPlaces() error {
	for _, d := range []string{filepath.Dir(p.Host), filepath.Dir(p.JSON)} {
		if _, err := p.o.checkPlace(d); err != nil {
			return err
		}
	}
	for _, x := range p.things() {
		there, err := p.o.checkPlace(x.path)
		if err != nil {
			return err
		}
		if there && !x.ours(x.path) {
			return i18n.Errorf(tPlaceForm, shown(x.path))
		}
	}
	return nil
}

// thing is one of the three things put, and how yugao knows its own.
type thing struct {
	path string
	ours func(path string) bool
}

func (p Places) things() []thing {
	return []thing{{p.JSON, oursJSON}, {p.Host, oursHost}, {p.Extension, oursExtension}}
}

// readOwn is the small file at path, when it is the user's and no one else may write it.
func readOwn(path string) ([]byte, bool) {
	b, _, err := safefile.Read(path, safefile.Policy{Max: 64 << 10, Owner: safefile.OwnedByMe, NoGroupWrite: true})
	return b, err == nil
}

// nativeHost is the JSON Chrome reads.
type nativeHost struct {
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Path        string   `json:"path"`
	Type        string   `json:"type"`
	Origins     []string `json:"allowed_origins"`
}

func oursJSON(path string) bool {
	b, ok := readOwn(path)
	if !ok {
		return false
	}
	var h nativeHost
	return strictjson.Bytes(b, &h) == nil && h.Name == HostName && h.Type == "stdio" && filepath.Base(h.Path) == "host" &&
		len(h.Origins) == 1 && strings.HasPrefix(h.Origins[0], "chrome-extension://")
}

func oursHost(path string) bool {
	b, ok := readOwn(path)
	return ok && strings.HasPrefix(string(b), "#!/bin/sh\n"+hostMark+"\n")
}

func oursExtension(path string) bool {
	fi, err := os.Lstat(path)
	if err != nil || !fi.IsDir() {
		return false
	}
	b, ok := readOwn(filepath.Join(path, "manifest.json"))
	if !ok {
		return false
	}
	var have, want struct {
		Key string `json:"key"`
	}
	m, err := extFiles.ReadFile("ext/manifest.json")
	return err == nil && json.Unmarshal(m, &want) == nil && json.Unmarshal(b, &have) == nil && have.Key == want.Key
}

// quote is v as one word of sh. A newline or another control character is refused.
func quote(name, v string) (string, error) {
	if strings.ContainsFunc(v, unicode.IsControl) {
		return "", i18n.Errorf(tControl, name)
	}
	return "'" + strings.ReplaceAll(v, "'", `'\''`) + "'", nil
}

// scriptText is the script: the environment decided now (a variable not decided is unset, so
// that Chrome's own does not point elsewhere), then yugao.
func (p *Plan) scriptText() (string, error) {
	var b strings.Builder
	b.WriteString("#!/bin/sh\n" + hostMark + "\n")
	set := map[string]string{}
	for _, v := range p.Env {
		set[v.Name] = v.Value
	}
	path, err := quote("PATH", filepath.Dir(p.Git.Path))
	if err != nil {
		return "", err
	}
	b.WriteString("PATH=" + path + "\nexport PATH\n")
	for _, n := range envNames {
		v, ok := set[n]
		if !ok {
			b.WriteString("unset " + n + "\n")
			continue
		}
		q, err := quote(n, v)
		if err != nil {
			return "", err
		}
		b.WriteString(n + "=" + q + "\nexport " + n + "\n")
	}
	exe, err := quote("yugao", p.Yugao.Path)
	if err != nil {
		return "", err
	}
	if _, err := quote("host", p.Host); err != nil {
		return "", err
	}
	b.WriteString("exec " + exe + ` chrome host "$@"` + "\n")
	return b.String(), nil
}

// Same reports whether q would do what p does: the user is asked about one, and the other
// is made after the answer.
func (p *Plan) Same(q *Plan) bool {
	return p.Yugao == q.Yugao && p.Git == q.Git && p.Places == q.Places && p.script == q.script &&
		bytes.Equal(p.native, q.native) && reflect.DeepEqual(p.Env, q.Env)
}

// The prefixes of what is being written or removed: left by an Install that was stopped, and
// taken away by the next.
const (
	partPrefix = ".yugao-part-"
	oldPrefix  = ".yugao-old-"
	held       = "extension" // the name in a folder of oldPrefix (setAside)
)

// Install writes the extension, the script and Chrome's JSON, in this order, each under
// another name first. Doing it again replaces them.
func (p *Plan) Install() error {
	dir, native := filepath.Dir(p.Host), filepath.Dir(p.JSON)
	for _, d := range []string{dir, native} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			return i18n.Errorf(tWrite, shown(d))
		}
	}
	if err := p.checkPlaces(); err != nil { // the folders are there now
		return err
	}
	sweep(dir)
	sweep(native)
	if err := p.putExtension(dir); err != nil {
		return i18n.Errorf(tWrite, shown(p.Extension))
	}
	if err := putFile(p.Host, []byte(p.script), 0o700); err != nil {
		return i18n.Errorf(tWrite, shown(p.Host))
	}
	if err := putFile(p.JSON, append(bytes.Clone(p.native), '\n'), 0o600); err != nil {
		return i18n.Errorf(tWrite, shown(p.JSON))
	}
	return nil
}

// sweep takes away what a stopped Install left in dir, a folder of the user's own.
func sweep(dir string) {
	es, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, e := range es {
		if strings.HasPrefix(e.Name(), partPrefix) || strings.HasPrefix(e.Name(), oldPrefix) {
			os.RemoveAll(filepath.Join(dir, e.Name()))
		}
	}
}

func putFile(path string, b []byte, mode fs.FileMode) error {
	f, err := os.CreateTemp(filepath.Dir(path), partPrefix+"*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name()) // nothing once it is renamed
	_, err = f.Write(b)
	if err == nil {
		err = f.Chmod(mode)
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}

func (p *Plan) putExtension(dir string) error {
	tmp, err := os.MkdirTemp(dir, partPrefix+"*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	files, err := fs.Sub(extFiles, "ext")
	if err != nil {
		return err
	}
	if err := fs.WalkDir(files, ".", func(name string, d fs.DirEntry, err error) error {
		if err != nil || name == "." {
			return err
		}
		to := filepath.Join(tmp, filepath.FromSlash(name))
		if d.IsDir() {
			return os.Mkdir(to, 0o700)
		}
		b, err := fs.ReadFile(files, name)
		if err == nil && name == "manifest.json" {
			b, err = manifestOf(b, p.o.Version)
		}
		if err != nil {
			return err
		}
		return os.WriteFile(to, b, 0o600)
	}); err != nil {
		return err
	}
	old, err := setAside(p.Extension)
	if err != nil {
		return err
	}
	if err := os.Rename(tmp, p.Extension); err != nil {
		if old != "" {
			_ = os.Rename(filepath.Join(old, held), p.Extension) // as it was
			_ = os.Remove(old)
		}
		return err
	}
	if old != "" {
		os.RemoveAll(old) // left over: swept by the next Install
	}
	return nil
}

// setAside moves the folder at path into a new folder next to it and returns that one ("":
// there was nothing). What was at path is held in it.
func setAside(path string) (string, error) {
	if _, err := os.Lstat(path); errors.Is(err, fs.ErrNotExist) {
		return "", nil
	}
	hold, err := os.MkdirTemp(filepath.Dir(path), oldPrefix+"*")
	if err != nil {
		return "", err
	}
	if err := os.Rename(path, filepath.Join(hold, held)); err != nil {
		os.Remove(hold)
		return "", err
	}
	return hold, nil
}

var versionRE = regexp.MustCompile(`^v?(\d+)\.(\d+)\.(\d+)`)

// manifestOf is the manifest b of the yugao of version: version_name is the version as it is
// (the host compares it), version the numbers Chrome takes.
func manifestOf(b []byte, version string) ([]byte, error) {
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		return nil, err
	}
	m["version_name"] = version
	if v := versionRE.FindStringSubmatch(version); v != nil {
		var ns []string
		for _, s := range v[1:] {
			n, err := strconv.Atoi(s)
			if err != nil || n > 65535 {
				ns = nil
				break
			}
			ns = append(ns, strconv.Itoa(n))
		}
		if s := strings.Join(ns, "."); s != "" && s != "0.0.0" {
			m["version"] = s
		}
	}
	var out bytes.Buffer
	e := json.NewEncoder(&out)
	e.SetEscapeHTML(false)
	e.SetIndent("", "  ")
	err := e.Encode(m)
	return out.Bytes(), err
}

// Item is one of the things to take away.
type Item struct {
	Path  string
	There bool
}

// Find is what Remove would take away: Chrome's JSON, the script and the extension. One that
// yugao did not put there is an error, and then nothing is removed.
func Find(o Options) ([]Item, error) {
	places, err := placesOf(o)
	if err != nil {
		return nil, err
	}
	var out []Item
	for _, x := range places.things() {
		_, err := os.Lstat(x.path)
		there := !errors.Is(err, fs.ErrNotExist)
		if there && !x.ours(x.path) {
			return nil, i18n.Errorf(tRemoveForm, shown(x.path))
		}
		out = append(out, Item{Path: x.path, There: there})
	}
	return out, nil
}

// Remove takes away what Find finds, looked at again now.
func Remove(o Options) error {
	items, err := Find(o)
	if err != nil {
		return err
	}
	for _, it := range items {
		if !it.There {
			continue
		}
		fi, err := os.Lstat(it.Path)
		if err == nil && fi.IsDir() {
			// Aside first: what is left of a removal that fails is not half an extension.
			var old string
			if old, err = setAside(it.Path); err == nil && old != "" {
				err = os.RemoveAll(old)
			}
		} else if err == nil {
			err = os.Remove(it.Path)
		}
		if err != nil {
			return i18n.Errorf(tRemove, shown(it.Path))
		}
	}
	if places, err := placesOf(o); err == nil {
		for _, dir := range []string{filepath.Dir(places.Host), filepath.Dir(places.JSON)} {
			if fi, err := os.Lstat(dir); err == nil && fi.IsDir() && safefile.OwnedByMe(fi) {
				sweep(dir)
			}
		}
		_ = os.Remove(filepath.Dir(places.Host)) // when it is empty
	}
	return nil
}
