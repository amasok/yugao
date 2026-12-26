//go:build unix

package wire

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"github.com/amasok/yugao/internal/herdr"
	"github.com/amasok/yugao/internal/testsupport/fakeherdr"
)

// The folder is another program's word: whatever its .git is, the answer comes, and what
// cannot be told is never "in the repository".
func TestAttackRepoPlacesOddGit(t *testing.T) {
	t.Parallel()
	base := realTemp(t)
	api := filepath.Join(base, "api")
	mkRepo(t, api)
	common := filepath.Join(api, ".git")
	fifo := func(p string) {
		t.Helper()
		if err := syscall.Mkfifo(p, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	link := func(to, p string) {
		t.Helper()
		if err := os.Symlink(to, p); err != nil {
			t.Fatal(err)
		}
	}
	mkdir := func(p string) {
		t.Helper()
		if err := os.MkdirAll(p, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	for name, prepare := range map[string]func(dot, git string){
		"a FIFO":           func(dot, _ string) { fifo(dot) },
		"a link to itself": func(dot, _ string) { link(dot, dot) },
		"a NUL":            func(dot, _ string) { write(t, dot, "gitdir: "+common+"\x00\n") },
		"two lines":        func(dot, _ string) { write(t, dot, "gitdir: "+common+"\ngitdir: "+common+"\n") },
		"too long":         func(dot, _ string) { write(t, dot, "gitdir: "+common+strings.Repeat("/.", maxGitPointer)) },
		"no path":          func(dot, _ string) { write(t, dot, "gitdir: \n") },
		"commondir a FIFO": func(dot, git string) {
			mkdir(git)
			write(t, dot, "gitdir: "+git)
			fifo(filepath.Join(git, "commondir"))
		},
		"commondir a folder": func(dot, git string) { write(t, dot, "gitdir: "+git); mkdir(filepath.Join(git, "commondir")) },
		"commondir empty": func(dot, git string) {
			mkdir(git)
			write(t, dot, "gitdir: "+git)
			write(t, filepath.Join(git, "commondir"), "\n")
		},
		"commondir to nowhere": func(dot, git string) {
			mkdir(git)
			write(t, dot, "gitdir: "+git)
			write(t, filepath.Join(git, "commondir"), "../../gone")
		},
		"HEAD that cannot be seen": func(dot, _ string) { link(dot+"-gone/x", dot) },
	} {
		dir := filepath.Join(base, strings.ReplaceAll(name, " ", "-"))
		mkdir(dir)
		prepare(filepath.Join(dir, ".git"), dir+"-git")
		in, err := repoPlaces{}.InRepo(common, dir)
		// (a dangling .git is as none: the walk goes on up, out of every repository)
		if in {
			t.Errorf("%s: in the repository (%v)", name, err)
		}
	}
	loop := filepath.Join(base, "loop")
	link(loop, loop)
	closed := filepath.Join(base, "closed")
	mkdir(filepath.Join(closed, "in"))
	if err := os.Chmod(closed, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(closed, 0o700) })
	folders := []string{loop, "", "relative", "/a\x00b", "/" + strings.Repeat("a", 5000)}
	if os.Geteuid() != 0 {
		folders = append(folders, filepath.Join(closed, "in"))
	}
	for _, folder := range folders {
		if in, err := (repoPlaces{}).InRepo(common, folder); in || err == nil && folder != "" && folder != "relative" {
			t.Errorf("%.40q: %v, %v", folder, in, err)
		}
		if (repoPlaces{}).Within(api, folder) {
			t.Errorf("%.40q is within", folder)
		}
	}
}

// Lists that name a screen twice, or the two that disagree, are not taken as whole, and a
// screen the list of agents does not name has no agent.
func TestAttackHerdrListsDisagree(t *testing.T) {
	t.Parallel()
	dir := realTemp(t)
	f, e := fakeHerdrIn(t, dir)
	p := herdrPanes{c: herdr.New(e, dir), socket: herdrSocket}
	twice := herdrScreen("w1:p2", "w1:t1", dir, `,"agent":"claude","agent_status":"idle"`)
	again := strings.Replace(twice, `"w1:p2"`, `"w1:p9"`, 1)
	f.Answer("agent list", herdrOK(`{"agents":[`+twice+`,`+again+`]}`))
	f.Answer("pane list", herdrOK(`{"panes":[`+herdrScreen("w1:p3", "w1:t1", dir, `,"agent":"claude","agent_status":"idle"`)+`]}`))
	l, err := p.List(ctx, false)
	if err != nil || l.Whole || len(l.Panes) != 2 {
		t.Fatalf("whole %v, %d screens, %v", l.Whole, len(l.Panes), err)
	}
	if l.Panes[1].Agent != "" {
		t.Errorf("an agent the list of agents does not name: %+v", l.Panes[1])
	}
	f.Answer("agent list", fakeherdr.Answer{Out: "{"})
	if _, err := p.List(ctx, false); err == nil {
		t.Error("a broken list was read")
	}
}
