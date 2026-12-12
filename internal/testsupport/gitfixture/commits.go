package gitfixture

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// File is a change of one file in a commit Commits makes: Content written as a regular
// file (mode 100644, or 100755 when Exec), or the file removed when Delete.
type File struct {
	Path    string // relative to the working tree, with /
	Content string
	Exec    bool
	Delete  bool
}

// Change is a commit Commits makes: its message and the files it changes.
type Change struct {
	Msg   string
	Files []File
}

// Commits makes the commits of cs on the branch checked out, one after the other, as
// Write (or removing the file) and Commit would for each, and returns their oids. It runs
// git three times whatever the number of commits (Issue #149: a test that makes hundreds
// of commits started three gits for each): rev-parse for the branch and its head, one
// fast-import for all of them, and read-tree to bring the index and the working tree to
// the last one.
//
// The commits are the ones Commit makes: the same author, committer and dates (the
// environment's, or r.Date), the same trees and messages, so the same oids. For that the
// working tree must be clean (Commit would add what else is there; it is not checked, and
// read-tree would drop what was there), and a message must be
// one that Commit keeps as it is but for the newline it adds at its end: no blank line at
// its start or end, no two blank lines together, no space at the end of a line, no CR
// (the test fails otherwise).
func (r *Repo) Commits(cs ...Change) []string {
	r.tb.Helper()
	if len(cs) == 0 {
		return nil
	}
	// The head's oid, then the branch's name (the option applies to the arguments after it).
	parsed := strings.Fields(r.Git("rev-parse", "HEAD", "--symbolic-full-name", "HEAD"))
	if len(parsed) != 2 || len(parsed[0]) < 40 || !strings.HasPrefix(parsed[1], "refs/heads/") {
		r.tb.Fatalf("gitfixture: Commits on %q: not on a branch with a commit", parsed)
	}
	head := []string{parsed[1], parsed[0]}
	who := func(kind string) string {
		name, email, date := os.Getenv("GIT_"+kind+"_NAME"), os.Getenv("GIT_"+kind+"_EMAIL"), os.Getenv("GIT_"+kind+"_DATE")
		if r.Date != "" {
			date = r.Date
		}
		at, err := time.Parse(time.RFC3339, date)
		if name == "" || email == "" || err != nil {
			r.tb.Fatalf("gitfixture: Commits needs GIT_%s_NAME, _EMAIL and an RFC 3339 date (%q): %v", kind, date, err)
		}
		_, off := at.Zone()
		sign := '+'
		if off < 0 {
			sign, off = '-', -off
		}
		return fmt.Sprintf("%s <%s> %d %c%02d%02d", name, email, at.Unix(), sign, off/3600, off%3600/60)
	}
	author, committer := who("AUTHOR"), who("COMMITTER")

	var in strings.Builder
	data := func(s string) { fmt.Fprintf(&in, "data %d\n%s\n", len(s), s) }
	for i, c := range cs {
		msg := c.Msg
		if !strings.HasSuffix(msg, "\n") {
			msg += "\n"
		}
		if !cleanMessage(msg) {
			r.tb.Fatalf("gitfixture: Commits: commit %d's message %q is one Commit would change", i, c.Msg)
		}
		fmt.Fprintf(&in, "commit %s\nmark :%d\nauthor %s\ncommitter %s\n", head[0], i+1, author, committer)
		data(msg)
		if i == 0 {
			fmt.Fprintf(&in, "from %s\n", head[1])
		}
		for _, f := range c.Files {
			// fast-import takes the rest of the line as the path, unless it starts with a quote.
			if f.Path == "" || strings.Contains(f.Path, "\n") || strings.HasPrefix(f.Path, "\"") || strings.HasPrefix(f.Path, "/") {
				r.tb.Fatalf("gitfixture: Commits: path %q", f.Path)
			}
			switch {
			case f.Delete:
				fmt.Fprintf(&in, "D %s\n", f.Path)
			case f.Exec:
				fmt.Fprintf(&in, "M 100755 inline %s\n", f.Path)
				data(f.Content)
			default:
				fmt.Fprintf(&in, "M 100644 inline %s\n", f.Path)
				data(f.Content)
			}
		}
		in.WriteString("\n")
	}
	marks := filepath.Join(r.tb.TempDir(), "marks")
	c := r.cmd("fast-import", "--quiet", "--export-marks="+marks)
	c.Stdin = strings.NewReader(in.String())
	if out, err := c.CombinedOutput(); err != nil {
		r.tb.Fatalf("git fast-import: %v\n%s", err, out)
	}
	r.Git("read-tree", "-u", "--reset", "HEAD")

	f, err := os.Open(marks)
	if err != nil {
		r.tb.Fatal(err)
	}
	defer f.Close()
	oids := make([]string, len(cs))
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		var n int
		var oid string
		if _, err := fmt.Sscanf(sc.Text(), ":%d %s", &n, &oid); err != nil || n < 1 || n > len(cs) {
			r.tb.Fatalf("gitfixture: marks line %q", sc.Text())
		}
		oids[n-1] = oid
	}
	for i, oid := range oids {
		if oid == "" {
			r.tb.Fatalf("gitfixture: no oid for commit %d", i)
		}
	}
	return oids
}

// cleanMessage is whether git commit (its default cleanup, whitespace) keeps msg, which
// ends with a newline, as it is.
func cleanMessage(msg string) bool {
	lines := strings.Split(strings.TrimSuffix(msg, "\n"), "\n")
	// A NUL: git commit refuses the message, fast-import would not.
	if strings.ContainsAny(msg, "\r\x00") || lines[0] == "" || lines[len(lines)-1] == "" {
		return false
	}
	for i, l := range lines {
		if strings.TrimRight(l, " \t\v\f") != l {
			return false
		}
		if l == "" && lines[i-1] == "" {
			return false
		}
	}
	return true
}
