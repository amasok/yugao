//go:build unix

package chromeinstall

import (
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// The rules the extension's files keep (openspec/changes/chrome-ask design-bridge.md 5.1,
// design-page.md 1 章), read from the files. What they do in Chrome is tested by
// testdata/browser and internal/wire's TestChromeBrowser.

func extFile(t *testing.T, name string) string {
	t.Helper()
	b, err := extFiles.ReadFile("ext/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func extNames(t *testing.T) []string {
	t.Helper()
	es, err := fs.ReadDir(extFiles, "ext")
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, e := range es {
		out = append(out, e.Name())
	}
	return out
}

var (
	// htmlFromText are the ways to make HTML or code of a string, or to load from elsewhere.
	htmlFromText = regexp.MustCompile(`innerHTML|outerHTML|insertAdjacentHTML|document\.write|\beval\b|new Function|DOMParser|setHTML|createContextualFragment|srcdoc|\.href\b|\bfetch\(|XMLHttpRequest|WebSocket|EventSource|sendBeacon|\bimport\(`)
	// otherDoors are where another extension or a page could speak to this one (the one there is,
	// web_accessible_resources, is held by TestExtensionFiles).
	otherDoors = regexp.MustCompile(`onMessageExternal|onConnectExternal|externally_connectable|postMessage\([^)]*['"]\*|addEventListener\('message'`)
	logs       = regexp.MustCompile(`\bconsole\b`)
	// theirMarks are what GitHub's HTML has: one file knows them.
	theirMarks = regexp.MustCompile("data-line-|data-diff-|blob-|diff-\\$|diff-\\(|querySelector(?:All)?\\('t[dr]")
	comments   = regexp.MustCompile(`(?m)^\s*//.*$|\s//\s.*$|(?s)/\*.*?\*/`)
	elsewhere  = regexp.MustCompile(`https?://[^'"\s]+`)
	japanese   = regexp.MustCompile(`[\p{Hiragana}\p{Katakana}\p{Han}]`)
)

func TestExtensionRules(t *testing.T) {
	for _, name := range extNames(t) {
		if strings.HasSuffix(name, ".png") {
			continue
		}
		code := extFile(t, name)
		if !strings.HasSuffix(name, ".json") {
			code = comments.ReplaceAllString(code, "")
		}
		for what, re := range map[string]*regexp.Regexp{"makes HTML or code of text, or loads": htmlFromText, "listens to others": otherDoors, "logs": logs} {
			if m := re.FindString(code); m != "" {
				t.Errorf("%s %s: %s", name, what, m)
			}
		}
		for _, u := range elsewhere.FindAllString(code, -1) {
			if u != "https://github.com" && u != "https://github.com/*" && u != "http://www.w3.org/2000/svg" {
				t.Errorf("%s names %s", name, u)
			}
		}
		if name != "words.js" && japanese.MatchString(code) {
			t.Errorf("%s has Japanese outside words.js: %s", name, japanese.FindString(code))
		}
		if m := theirMarks.FindString(code); (m != "") != (name == "github.js") {
			t.Errorf("%s knows GitHub's marks: %q", name, m)
		}
	}
	for _, name := range []string{"where.js", "worker.js"} {
		if strings.Contains(comments.ReplaceAllString(extFile(t, name), ""), "document.") {
			t.Errorf("%s uses document", name)
		}
	}
}

// Every word is in both languages, with the same values put in, and is used.
func TestExtensionWords(t *testing.T) {
	entry := regexp.MustCompile(`(?m)^  (\w+): \[('(?:[^'\\]|\\.)*'|"[^"]*"),\s*('(?:[^'\\]|\\.)*'|"[^"]*")\],$`)
	hole := regexp.MustCompile(`\{\d\}`)
	src := extFile(t, "words.js")
	all := entry.FindAllStringSubmatch(src, -1)
	if n := len(regexp.MustCompile(`(?m)^  \w+: \[`).FindAllString(src, -1)); len(all) != n || n < 50 {
		t.Fatalf("%d of the %d words are of the form", len(all), n)
	}
	holes := func(s string) string {
		h := hole.FindAllString(s, -1)
		slices.Sort(h)
		return strings.Join(h, "")
	}
	used := extFile(t, "worker.js") + extFile(t, "talk.js") + extFile(t, "panel.js") + extFile(t, "frame.js") + extFile(t, "github.js")
	seen := map[string]bool{}
	for _, m := range all {
		key, ja, en := m[1], m[2], m[3]
		if seen[key] {
			t.Errorf("%s is there twice", key)
		}
		seen[key] = true
		if len(ja) <= 2 || len(en) <= 2 || japanese.MatchString(en) || holes(ja) != holes(en) {
			t.Errorf("%s: %s / %s", key, ja, en)
		}
		// trouble() and off() add Do and Foot to a word's name.
		base := strings.TrimSuffix(strings.TrimSuffix(key, "Do"), "Foot")
		if !strings.Contains(used, "'"+key+"'") && (base == key || !strings.Contains(used, "'"+base+"'")) {
			t.Errorf("%s is not used", key)
		}
	}
}

// What the manifest and the pages name is there, and the page files name no script of their
// own inside (the CSP would stop it).
func TestExtensionFiles(t *testing.T) {
	names := extNames(t)
	for _, want := range []string{"manifest.json", "where.js", "worker.js", "words.js", "talk.js", "talk.css", "panel.html", "panel.js", "github.js", "frame.html", "frame.js"} {
		if !slices.Contains(names, want) {
			t.Errorf("no %s", want)
		}
	}
	var m struct {
		Icons      map[string]string `json:"icons"`
		Background struct {
			Worker string `json:"service_worker"`
		} `json:"background"`
		Side struct {
			Path string `json:"default_path"`
		} `json:"side_panel"`
		Scripts []struct {
			Matches   []string `json:"matches"`
			JS        []string `json:"js"`
			AllFrames bool     `json:"all_frames"`
		} `json:"content_scripts"`
		CSP         map[string]string `json:"content_security_policy"`
		Permissions []string          `json:"permissions"`
		Hosts       []string          `json:"host_permissions"`
		Commands    map[string]any    `json:"commands"`
		Accessible  []struct {
			Resources []string `json:"resources"`
			Matches   []string `json:"matches"`
			Dynamic   bool     `json:"use_dynamic_url"`
		} `json:"web_accessible_resources"`
	}
	if err := json.Unmarshal([]byte(extFile(t, "manifest.json")), &m); err != nil {
		t.Fatal(err)
	}
	files := []string{m.Background.Worker, m.Side.Path}
	for _, f := range m.Icons {
		files = append(files, f)
	}
	for _, s := range m.Scripts {
		files = append(files, s.JS...)
		if !slices.Equal(s.Matches, []string{"https://github.com/*"}) || s.AllFrames {
			t.Errorf("a content script of %v (all frames: %v)", s.Matches, s.AllFrames)
		}
	}
	for _, name := range names {
		if !strings.HasSuffix(name, ".html") {
			continue
		}
		page := extFile(t, name)
		if regexp.MustCompile(`(?i)<script(?:\s[^>]*)?>[^<]|<style|\son\w+=|\sstyle=`).MatchString(page) {
			t.Errorf("%s has a script or a style inside", name)
		}
		for _, x := range regexp.MustCompile(`(?:src|href)="([^"]*)"`).FindAllStringSubmatch(page, -1) {
			files = append(files, x[1])
		}
	}
	for _, f := range files {
		if !slices.Contains(names, f) {
			t.Errorf("%q is named and not there", f)
		}
	}
	if len(m.CSP) != 1 || m.CSP["extension_pages"] != "default-src 'none'; script-src 'self'; style-src 'self'; connect-src 'none'" {
		t.Errorf("the CSP = %v", m.CSP)
	}
	if !slices.Equal(m.Permissions, []string{"nativeMessaging", "storage", "sidePanel"}) || len(m.Hosts) != 0 {
		t.Errorf("the permissions = %v %v", m.Permissions, m.Hosts)
	}
	if _, ok := m.Commands["toggle-visible"]; !ok || len(m.Commands) != 1 {
		t.Errorf("the commands = %v", m.Commands)
	}
	// A page can open the frame's file only, at a URL that is another in every session (what is
	// in it needs a ticket: design-bridge.md 5.2).
	if len(m.Accessible) != 1 || !slices.Equal(m.Accessible[0].Resources, []string{"frame.html"}) ||
		!slices.Equal(m.Accessible[0].Matches, []string{"https://github.com/*"}) || !m.Accessible[0].Dynamic {
		t.Errorf("open to pages: %+v", m.Accessible)
	}
}

// Every file of the extension is put in place as it is (but the manifest's version), only
// the user's to read, and taken away with the rest.
func TestInstallEveryFile(t *testing.T) {
	b := newBox(t)
	p := b.plan()
	if err := p.Install(); err != nil {
		t.Fatal(err)
	}
	es, err := os.ReadDir(p.Extension)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, e := range es {
		got = append(got, e.Name())
		path := filepath.Join(p.Extension, e.Name())
		if mode := modeOf(t, path); mode != 0o600 {
			t.Errorf("%s: %o", e.Name(), mode)
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if e.Name() != "manifest.json" && string(raw) != extFile(t, e.Name()) {
			t.Errorf("%s is not as embedded", e.Name())
		}
	}
	if want := extNames(t); !slices.Equal(got, want) {
		t.Errorf("put %v, want %v", got, want)
	}
	if err := Remove(b.options()); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(p.Extension); !os.IsNotExist(err) {
		t.Errorf("left: %v", err)
	}
}
