package workspace

import (
	"bufio"
	"bytes"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/safefile"
)

// The bounds of looking right under the folder (design.md 4 章).
const (
	MaxEntries   = 2000
	maxNamesRead = 20000 // names read before sorting (a folder with more is cut)
	maxGitConfig = 64 << 10
)

// Candidate is a folder right under the folder that may be registered.
type Candidate struct {
	Name    string // as the folder spells it
	GitHub  string // from its .git/config ("" when not a GitHub repository)
	HasData bool   // .git/yugao/yugao.db is there (not opened)
}

// Scan is what is right under the folder.
type Scan struct {
	Candidates []Candidate
	Excluded   int  // folders that may not be registered
	Truncated  bool // more than MaxEntries entries: the first MaxEntries were looked at
}

// ErrMissing is a registered name with nothing right under the folder.
var ErrMissing = i18n.Errorf(tMissing)

// RepoError is a registered folder that may not be read: Why says why.
type RepoError struct{ Why i18n.Text }

func (e *RepoError) Error() string { return e.Why.In(i18n.Default()) }

// Localize writes the error in l (i18n.Localizer).
func (e *RepoError) Localize(l i18n.Lang) string { return e.Why.In(l) }

// Scan looks right under the folder, in the order of the names, with Lstat and the
// reading of each candidate's .git/config only: no git runs, nothing is made.
func (f *Folder) Scan() (Scan, error) {
	var out Scan
	d, err := os.Open(f.path)
	if err != nil {
		return out, err
	}
	var names []string
	for len(names) < maxNamesRead {
		got, err := d.Readdirnames(1000)
		names = append(names, got...)
		if err == io.EOF || len(got) == 0 {
			break
		}
		if err != nil {
			d.Close()
			return out, err
		}
	}
	d.Close()
	sort.Strings(names)
	n := 0
	for _, name := range names {
		if strings.HasPrefix(name, ".") {
			continue
		}
		if n >= MaxEntries {
			out.Truncated = true
			break
		}
		n++
		if !ValidName(name) {
			out.Excluded++
			continue
		}
		if err := f.CheckRepo(name); err != nil {
			out.Excluded++
			continue
		}
		git := filepath.Join(f.path, name, ".git")
		c := Candidate{Name: name, GitHub: f.p.readGitHub(filepath.Join(git, "config"))}
		if fi, err := os.Lstat(filepath.Join(git, "yugao", "yugao.db")); err == nil && fi.Mode().IsRegular() {
			c.HasData = true
		}
		out.Candidates = append(out.Candidates, c)
	}
	return out, nil
}

// RepoDir is the folder of name right under the folder.
func (f *Folder) RepoDir(name string) string { return filepath.Join(f.path, name) }

// readGitHub is the GitHub owner/name of the repository whose .git/config is path, read
// by yugao (no git, no include followed): the url of the remote origin, else of the first
// remote by name, when it is of github.com. "" when there is none or it cannot be read.
func (p *probe) readGitHub(path string) string {
	fi, err := os.Lstat(path)
	if err != nil || !fi.Mode().IsRegular() {
		return ""
	}
	if p.opening != nil {
		p.opening(path)
	}
	b, _, err := safefile.ReadSeen(path, fi, safefile.Policy{Max: maxGitConfig, Owner: p.mine})
	if err != nil {
		return ""
	}
	remotes := remoteURLs(b)
	url, ok := remotes["origin"]
	if !ok {
		var names []string
		for n := range remotes {
			names = append(names, n)
		}
		sort.Strings(names)
		if len(names) == 0 {
			return ""
		}
		url = remotes[names[0]]
	}
	return GitHubOf(url)
}

var (
	sectionLine = regexp.MustCompile(`^\[\s*remote\s+"((?:[^"\\]|\\.)*)"\s*\]`)
	urlLine     = regexp.MustCompile(`^url\s*=\s*(.*)$`)
)

// remoteURLs are the first url of each [remote "<name>"] section of a git config.
func remoteURLs(b []byte) map[string]string {
	out := map[string]string{}
	remote := ""
	sc := bufio.NewScanner(bytes.NewReader(b))
	sc.Buffer(make([]byte, 0, 4096), maxGitConfig+1)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || line[0] == '#' || line[0] == ';' {
			continue
		}
		if line[0] == '[' {
			remote = ""
			if m := sectionLine.FindStringSubmatch(line); m != nil {
				remote = m[1]
			}
			continue
		}
		if remote == "" {
			continue
		}
		if m := urlLine.FindStringSubmatch(line); m != nil {
			if _, ok := out[remote]; !ok {
				out[remote] = configValue(m[1])
			}
		}
	}
	return out
}

// configValue is a git config value without its quotes and its trailing comment.
func configValue(v string) string {
	var b strings.Builder
	quoted := false
	for i := 0; i < len(v); i++ {
		c := v[i]
		switch {
		case c == '"':
			quoted = !quoted
		case !quoted && (c == '#' || c == ';'):
			return strings.TrimSpace(b.String())
		case c == '\\' && i+1 < len(v):
			i++
			b.WriteByte(v[i])
		default:
			b.WriteByte(c)
		}
	}
	return strings.TrimSpace(b.String())
}

// RepoGitHub is the GitHub owner/name the git config of the repository f found names, read
// as Scan reads it for the folder tab of the registration (no git, no include followed,
// the user's regular file only). "" when there is none.
func RepoGitHub(f Found) string {
	if f.Common.IsZero() {
		return ""
	}
	return osProbe().readGitHub(filepath.Join(f.Common.String(), "config"))
}

var githubURL = regexp.MustCompile(`^(?:https://github\.com/|git@github\.com:|ssh://git@github\.com/)([^/]+)/([^/]+?)(?:\.git)?/?$`)

// GitHubOf is the owner/name of a remote's url on github.com (https, scp-like or ssh), ""
// for any other.
func GitHubOf(url string) string {
	m := githubURL.FindStringSubmatch(url)
	if m == nil {
		return ""
	}
	s := m[1] + "/" + m[2]
	if !ValidGitHub(s) {
		return ""
	}
	return s
}
