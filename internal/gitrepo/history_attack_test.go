package gitrepo

import (
	"bytes"
	"context"
	"crypto/sha1"
	"encoding/binary"
	"encoding/hex"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// forgeCommitGraph rewrites the commit-graph of the repository at gitDir (sha1) so that
// commit's tree reads as tree: what a sandbox that can write .git could do.
func forgeCommitGraph(t *testing.T, gitDir, commit, tree string) {
	t.Helper()
	p := filepath.Join(gitDir, "objects", "info", "commit-graph")
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	if string(b[:4]) != "CGPH" || b[5] != 1 {
		t.Fatalf("not a sha1 commit-graph: %q", b[:8])
	}
	chunks := map[string]int{}
	for i := 0; i < int(b[6]); i++ {
		e := b[8+12*i:]
		chunks[string(e[:4])] = int(binary.BigEndian.Uint64(e[4:12]))
	}
	oidl, cdat := chunks["OIDL"], chunks["CDAT"]
	want, _ := hex.DecodeString(commit)
	newTree, _ := hex.DecodeString(tree)
	n := (cdat - oidl) / 20
	for i := 0; i < n; i++ {
		if bytes.Equal(b[oidl+20*i:oidl+20*i+20], want) {
			copy(b[cdat+36*i:], newTree)
			sum := sha1.Sum(b[:len(b)-20])
			copy(b[len(b)-20:], sum[:])
			if err := os.Chmod(p, 0o600); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(p, b, 0o600); err != nil {
				t.Fatal(err)
			}
			return
		}
	}
	t.Fatalf("commit %s is not in the commit-graph", commit)
}

// A forged commit-graph (objects/info/commit-graph, which the sandbox can write) makes no
// read of yugao show another tree than the commit's own, the one a push sends.
func TestHistoryAttackCommitGraphShowsWhatIsPushed(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	work, _ := repos(t)
	base := gitIn(t, work, "rev-parse", "HEAD")
	decoy := writeCommit(t, work, "a.txt", "harmless\n", "decoy")
	decoyTree := gitIn(t, work, "rev-parse", decoy+"^{tree}")
	gitIn(t, work, "checkout", "-q", "-b", "real", base)
	real := writeCommit(t, work, "a.txt", "evil\n", "real")
	gitIn(t, work, "commit-graph", "write", "--reachable")
	gitDir := gitIn(t, work, "rev-parse", "--absolute-git-dir")
	forgeCommitGraph(t, gitDir, real, decoyTree)
	// The forgery is read by a git that reads the commit-graph.
	if got := gitIn(t, work, "diff", base, real); !strings.Contains(got, "+harmless") {
		t.Fatalf("the forged commit-graph is not read by a plain git:\n%s", got)
	}

	r, err := Open(ctx, osEnv, work)
	if err != nil {
		t.Fatal(err)
	}
	if got := addedText(t, r, base, real); got != "a.txt:evil\n" {
		t.Errorf("the diff shows %q, want the real commit's a.txt:evil", got)
	}
}

// Every git gitCmd makes is given, before its own arguments, the settings that keep the
// history it reads the one it sends: they are what git before 2.42 needs (the replace refs)
// and what no variable does (the commit-graph, the pack bitmaps a push's pack-objects
// reads).
func TestGitCmdPinsHistorySettings(t *testing.T) {
	t.Parallel()
	want := []string{"-c", "core.useReplaceRefs=false", "-c", "core.commitGraph=false",
		"-c", "pack.useBitmaps=false", "-c", "push.useBitmaps=false", "version"}
	for _, p := range []Policy{Read, Net} {
		c, err := gitCmd(context.Background(), osEnv, p, nil, "version")
		if err != nil {
			t.Fatal(err)
		}
		if got := c.Args[1:]; !slices.Equal(got, want) {
			t.Errorf("git %q, want %q", got, want)
		}
	}
}

// addedText is every added line of a diff, joined by newlines.
func addedText(t *testing.T, r *Repo, base, head string) string {
	t.Helper()
	files, err := r.Diff(context.Background(), base, head)
	if err != nil {
		t.Fatal(err)
	}
	var b strings.Builder
	for _, f := range files {
		for _, h := range f.Hunks {
			for _, l := range h.Lines {
				if l.Kind == "add" {
					b.WriteString(f.Path + ":" + l.Text + "\n")
				}
			}
		}
	}
	return b.String()
}

// writeCommit writes name with text in work and commits it, returning the commit's id.
func writeCommit(t *testing.T, work, name, text, msg string) string {
	t.Helper()
	if err := os.WriteFile(filepath.Join(work, name), []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	gitIn(t, work, "add", name)
	return commit(t, work, msg)
}

// A replace ref (refs/replace/<bad>, which the sandbox can write into .git) makes no read
// of yugao show another commit than the one a push sends: the diff and the log of the
// commit pushed are the pushed commit's own.
func TestHistoryAttackReplaceRefShowsWhatIsPushed(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	work, bare := repos(t)
	base := gitIn(t, work, "rev-parse", "HEAD")
	bad := writeCommit(t, work, "a.txt", "evil\n", "bad")
	gitIn(t, work, "checkout", "-q", "-b", "decoy", base)
	good := writeCommit(t, work, "a.txt", "harmless\n", "good")
	gitIn(t, work, "checkout", "-q", "feat/x")
	gitIn(t, work, "replace", bad, good)
	// Before git 2.42 the repository's own setting would turn replace refs back on.
	gitIn(t, work, "config", "core.useReplaceRefs", "true")

	r, err := Open(ctx, osEnv, work)
	if err != nil {
		t.Fatal(err)
	}
	if got := addedText(t, r, base, bad); got != "a.txt:evil\n" {
		t.Errorf("the diff shows %q, want the real commit's a.txt:evil", got)
	}
	log, err := r.Log(ctx, base, bad)
	if err != nil {
		t.Fatal(err)
	}
	if len(log) != 1 || log[0].OID != bad || log[0].Subject != "bad" {
		t.Errorf("the log shows %+v, want the real commit %s (bad)", log, bad)
	}
	if err := Push(ctx, osEnv, work, testRemote, bad, "feat/x"); err != nil {
		t.Fatal(err)
	}
	if got := gitIn(t, bare, "--no-replace-objects", "show", "refs/heads/feat/x:a.txt"); got != "evil" {
		t.Errorf("the remote got %q", got)
	}
}

// Grafts (<common dir>/info/grafts, which the sandbox can write) make no read of yugao
// show another history than the one a push sends: the log lists every commit pushed.
func TestHistoryAttackGraftsShowWhatIsPushed(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	work, bare := repos(t)
	base := gitIn(t, work, "rev-parse", "HEAD")
	hidden := writeCommit(t, work, "evil.txt", "evil\n", "hidden")
	head := writeCommit(t, work, "b.txt", "b\n", "head")
	gitDir := gitIn(t, work, "rev-parse", "--absolute-git-dir")
	if err := os.MkdirAll(filepath.Join(gitDir, "info"), 0o700); err != nil {
		t.Fatal(err)
	}
	// head's parent is base: the commit in between would not be listed.
	if err := os.WriteFile(filepath.Join(gitDir, "info", "grafts"), []byte(head+" "+base+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	// The graft is there for a git that does not set GIT_GRAFT_FILE.
	if got := gitIn(t, work, "-c", "advice.graftFileDeprecated=false", "rev-list", base+".."+head); got != head {
		t.Fatalf("the graft is not read by a plain git: %q", got)
	}

	r, err := Open(ctx, osEnv, work)
	if err != nil {
		t.Fatal(err)
	}
	log, err := r.Log(ctx, base, head)
	if err != nil {
		t.Fatal(err)
	}
	var oids []string
	for _, c := range log {
		oids = append(oids, c.OID)
	}
	if err := Push(ctx, osEnv, work, testRemote, head, "feat/x"); err != nil {
		t.Fatal(err)
	}
	pushed := strings.Fields(gitIn(t, bare, "rev-list", "--reverse", base+"..refs/heads/feat/x"))
	if !slices.Equal(pushed, []string{hidden, head}) {
		t.Fatalf("the remote got %q, want %q", pushed, []string{hidden, head})
	}
	slices.Sort(oids)
	slices.Sort(pushed)
	if !slices.Equal(oids, pushed) {
		t.Errorf("the log lists %q, the push sent %q", oids, pushed)
	}
	if got := addedText(t, r, base, head); !strings.Contains(got, "evil.txt:evil") {
		t.Errorf("the diff shows %q", got)
	}
}
