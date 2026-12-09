package workspace

import (
	"bufio"
	"bytes"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/amasok/yugao/internal/i18n"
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
		c := Candidate{Name: name, GitHub: readGitHub(filepath.Join(git, "config"))}
		if fi, err := os.Lstat(filepath.Join(git, "yugao", "yugao.db")); err == nil && fi.Mode().IsRegular() {
			c.HasData = true
		}
		out.Candidates = append(out.Candidates, c)
	}
	return out, nil
}

// CheckRepo checks name right under the folder with Lstat only (design.md 4 章): a folder
// of the user's (not a link), whose .git is a folder of the user's (not a link, not a
// gitfile) that neither the group nor others may write, without .git/commondir. A name
// with nothing there is ErrMissing; one that may not be read a *RepoError.
func (f *Folder) CheckRepo(name string) error {
	if !ValidName(name) {
		return &RepoError{tRepoBadName}
	}
	dir := filepath.Join(f.path, name)
	fi, err := os.Lstat(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return ErrMissing
	}
	if err != nil {
		return err
	}
	switch {
	case fi.Mode()&fs.ModeSymlink != 0:
		return &RepoError{tRepoSymlink}
	case !fi.IsDir():
		return &RepoError{tRepoNotDir}
	case !ownedByMe(fi):
		return &RepoError{tRepoNotMine}
	}
	gi, err := os.Lstat(filepath.Join(dir, ".git"))
	if errors.Is(err, fs.ErrNotExist) {
		return &RepoError{tRepoNotGit}
	}
	if err != nil {
		return err
	}
	switch {
	case gi.Mode()&fs.ModeSymlink != 0:
		return &RepoError{tGitSymlink}
	case !gi.IsDir():
		return &RepoError{tGitFile}
	case !ownedByMe(gi):
		return &RepoError{tGitNotMine}
	case checkPerms && gi.Mode().Perm()&0o022 != 0:
		return &RepoError{tGitWritable}
	}
	if _, err := os.Lstat(filepath.Join(dir, ".git", "commondir")); err == nil {
		return &RepoError{tGitCommondir}
	} else if !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}

// RepoDir is the folder of name right under the folder.
func (f *Folder) RepoDir(name string) string { return filepath.Join(f.path, name) }

// readGitHub is the GitHub owner/name of the repository whose .git/config is path, read
// by yugao (no git, no include followed): the url of the remote origin, else of the first
// remote by name, when it is of github.com. "" when there is none or it cannot be read.
func readGitHub(path string) string {
	fi, err := os.Lstat(path)
	if err != nil || !fi.Mode().IsRegular() {
		return ""
	}
	if openHook != nil {
		openHook(path)
	}
	fd, err := os.OpenFile(path, os.O_RDONLY|noFollow, 0)
	if err != nil {
		return ""
	}
	defer fd.Close()
	st, err := fd.Stat()
	if err != nil || !os.SameFile(fi, st) || !ownedByMe(st) || st.Size() > maxGitConfig {
		return ""
	}
	b, err := io.ReadAll(io.LimitReader(fd, maxGitConfig+1))
	if err != nil || len(b) > maxGitConfig {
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

// openHook, when set (by a test), runs between looking at a .git/config and opening it.
var openHook func(path string)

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
