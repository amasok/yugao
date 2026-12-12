//go:build unix

package gitrepo

// The fast-forward's attacks that look in a TMPDIR of their own (t.Setenv) for the
// temporary folders left: serial, apart from fastforward_attack2_test.go's (#149).

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/testsupport/gitfixture"
)

// More settings an agent can write: none of the commands they name runs in any step.
func TestAttackFastForwardMoreSettings(t *testing.T) {
	type setup func(t *testing.T, f *ffFixture, wt, marker string)
	touch := func(m string) string { return "touch " + m + " #" }
	cases := map[string]setup{
		"core.askPass": func(t *testing.T, f *ffFixture, wt, m string) {
			gitIn(t, f.work, "config", "core.askPass", touch(m))
		},
		"core.editor": func(t *testing.T, f *ffFixture, wt, m string) {
			gitIn(t, f.work, "config", "core.editor", touch(m))
			gitIn(t, f.work, "config", "sequence.editor", touch(m))
		},
		"diff textconv": func(t *testing.T, f *ffFixture, wt, m string) {
			gitIn(t, f.work, "config", "diff.x.textconv", touch(m))
			gitIn(t, f.work, "config", "diff.x.command", touch(m))
			gitIn(t, f.work, "config", "diff.external", touch(m))
			writeFile(t, filepath.Join(wt, ".gitattributes"), "* diff=x\n")
			gitIn(t, wt, "add", ".gitattributes")
			gitIn(t, wt, "commit", "-q", "-m", "attrs")
		},
		"merge driver": func(t *testing.T, f *ffFixture, wt, m string) {
			gitIn(t, f.work, "config", "merge.x.driver", touch(m))
			gitIn(t, f.work, "config", "merge.x.name", "x")
			writeFile(t, filepath.Join(f.work, ".git", "info", "attributes"), "* merge=x\n")
		},
		"core.attributesFile": func(t *testing.T, f *ffFixture, wt, m string) {
			attr := filepath.Join(f.root, "attrs")
			writeFile(t, attr, "* filter=x diff=x merge=x\n")
			gitIn(t, f.work, "config", "core.attributesFile", attr)
			gitIn(t, f.work, "config", "diff.x.textconv", touch(m))
		},
		"include.path": func(t *testing.T, f *ffFixture, wt, m string) {
			inc := filepath.Join(f.root, "inc.cfg")
			writeFile(t, inc, "[core]\n\tfsmonitor = "+touch(m)+"\n[filter \"x\"]\n\tsmudge = "+touch(m)+"\n[merge \"x\"]\n\tdriver = "+touch(m)+"\n")
			gitIn(t, f.work, "config", "include.path", inc)
			writeFile(t, filepath.Join(f.work, ".gitattributes"), "* filter=x\n")
		},
		"includeIf": func(t *testing.T, f *ffFixture, wt, m string) {
			inc := filepath.Join(f.root, "inc.cfg")
			writeFile(t, inc, "[core]\n\tfsmonitor = "+touch(m)+"\n\thooksPath = "+filepath.Join(f.root, "hp")+"\n")
			hook(t, filepath.Join(f.root, "hp", ".."), "post-merge", "touch "+m)
			os.Rename(filepath.Join(f.root, "hooks"), filepath.Join(f.root, "hp"))
			gitIn(t, f.work, "config", "includeIf.gitdir:"+f.work+"/.git.path", inc)
		},
		"core.hooksPath": func(t *testing.T, f *ffFixture, wt, m string) {
			hp := filepath.Join(f.root, "hp")
			writeFile(t, filepath.Join(hp, "post-merge"), "#!/bin/sh\ntouch "+m+"\n")
			os.Chmod(filepath.Join(hp, "post-merge"), 0o755)
			os.Chmod(hp, 0o755)
			for _, h := range []string{"reference-transaction", "post-checkout", "post-index-change"} {
				writeFile(t, filepath.Join(hp, h), "#!/bin/sh\ntouch "+m+"\n")
				os.Chmod(filepath.Join(hp, h), 0o755)
			}
			gitIn(t, f.work, "config", "core.hooksPath", hp)
		},
		"extensions.worktreeConfig fsmonitor": func(t *testing.T, f *ffFixture, wt, m string) {
			gitIn(t, f.work, "config", "extensions.worktreeConfig", "true")
			writeFile(t, filepath.Join(f.work, ".git", "config.worktree"), "[core]\n\tfsmonitor = "+touch(m)+"\n\teditor = "+touch(m)+"\n")
		},
		"core.pager and gpg": func(t *testing.T, f *ffFixture, wt, m string) {
			gitIn(t, f.work, "config", "core.pager", touch(m))
			gitIn(t, f.work, "config", "gpg.program", touch(m))
			gitIn(t, f.work, "config", "gpg.ssh.program", touch(m))
			gitIn(t, f.work, "config", "merge.verifySignatures", "true")
			gitIn(t, f.work, "config", "commit.gpgsign", "true")
			gitIn(t, f.work, "config", "core.sshCommand", touch(m))
			gitIn(t, f.work, "config", "transfer.fsckObjects", "false")
			gitIn(t, f.work, "config", "uploadpack.packObjectsHook", touch(m))
			gitIn(t, f.work, "config", "pack.packSizeLimit", "1")
		},
		"core.fsmonitor path and untrackedCache": func(t *testing.T, f *ffFixture, wt, m string) {
			gitIn(t, f.work, "config", "core.fsmonitor", wt+"/hook")
			writeFile(t, filepath.Join(wt, "hook"), "#!/bin/sh\ntouch "+m+"\n")
			os.Chmod(filepath.Join(wt, "hook"), 0o755)
		},
		"alias and pager.*": func(t *testing.T, f *ffFixture, wt, m string) {
			gitIn(t, f.work, "config", "alias.status", "!"+touch(m))
			gitIn(t, f.work, "config", "alias.merge", "!"+touch(m))
			gitIn(t, f.work, "config", "pager.status", touch(m))
			gitIn(t, f.work, "config", "pager.diff", touch(m))
			gitIn(t, f.work, "config", "pager.merge", touch(m))
		},
		"submodule": func(t *testing.T, f *ffFixture, wt, m string) {
			gitIn(t, f.work, "config", "submodule.recurse", "true")
			gitIn(t, f.work, "config", "fetch.recurseSubmodules", "true")
			gitIn(t, f.work, "config", "diff.submodule", "log")
			gitIn(t, f.work, "config", "status.submoduleSummary", "true")
		},
		"remote.* and transfer": func(t *testing.T, f *ffFixture, wt, m string) {
			gitIn(t, f.work, "config", "remote.origin.url", ffURL)
			gitIn(t, f.work, "config", "remote.origin.vcs", "x")
			gitIn(t, f.work, "config", "remote.origin.receivepack", touch(m))
			gitIn(t, f.work, "config", "fetch.fsck.badTimezone", "ignore")
			gitIn(t, f.work, "config", "fetch.negotiationAlgorithm", "skipping")
			gitIn(t, f.work, "config", "fetch.bundleURI", "file:///"+m)
			gitIn(t, f.work, "config", "core.alternateRefsCommand", touch(m))
			gitIn(t, f.work, "config", "core.gitProxy", touch(m))
			gitIn(t, f.work, "config", "protocol.ext.allow", "always")
			gitIn(t, f.work, "config", "protocol.allow", "always")
		},
	}
	for name, set := range cases {
		for _, checkedOut := range []bool{false, true} {
			label := name + "/not checked out"
			if checkedOut {
				label = name + "/checked out"
			}
			t.Run(label, func(t *testing.T) {
				f := newFF(t)
				tmp := t.TempDir()
				t.Setenv("TMPDIR", tmp)
				wt := f.work
				if checkedOut {
					gitIn(t, f.work, "switch", "-q", "feat/x")
				}
				marker := filepath.Join(f.root, "ran")
				set(t, f, wt, marker)
				if checkedOut {
					// the helper may have committed on feat/x: the screen shows the new local
					f.local = gitIn(t, f.work, "rev-parse", "feat/x")
				}
				req := f.req(t)
				err := f.repo.FastForward(context.Background(), req)
				ranMarker(t, marker)
				got := f.branch(t)
				if err == nil && got != f.remote {
					t.Errorf("no error but feat/x = %s", got)
				}
				if err != nil && got != f.local {
					t.Errorf("stopped (%v) but the branch moved", err)
				}
				if err != nil {
					if _, statErr := os.Stat(filepath.Join(f.work, "added.txt")); statErr == nil && checkedOut {
						t.Errorf("stopped (%v) but the work tree changed", err)
					}
				}
				f.leftovers(t, tmp)
			})
		}
	}
}

// Every stop leaves no incoming ref and no temporary folder, the branch as it was.
func TestAttackFastForwardNothingLeftAfterStops(t *testing.T) {
	ctx := context.Background()
	stops := map[string]func(t *testing.T, f *ffFixture) (outbox.FFRequest, outbox.FFReason){
		"diverged": func(t *testing.T, f *ffFixture) (outbox.FFRequest, outbox.FFReason) {
			gitIn(t, f.work, "switch", "-q", "feat/x")
			f.local = commit(t, f.work, "local fix")
			return f.req(t), outbox.FFDiverged
		},
		"remote moved": func(t *testing.T, f *ffFixture) (outbox.FFRequest, outbox.FFReason) {
			r := f.req(t)
			other := filepath.Join(f.root, "other")
			commit(t, other, "more")
			gitIn(t, other, "push", "-q", "origin", "feat/x")
			return r, outbox.FFRemoteMoved
		},
		"remote rewound": func(t *testing.T, f *ffFixture) (outbox.FFRequest, outbox.FFReason) {
			r := f.req(t)
			other := filepath.Join(f.root, "other")
			gitIn(t, other, "push", "-q", "-f", "origin", f.local+":refs/heads/feat/x")
			return r, outbox.FFRemoteMoved
		},
		"settings changed": func(t *testing.T, f *ffFixture) (outbox.FFRequest, outbox.FFReason) {
			r := f.req(t)
			gitIn(t, f.work, "config", "core.askPass", "x")
			return r, outbox.FFRunsChanged
		},
		"dirty": func(t *testing.T, f *ffFixture) (outbox.FFRequest, outbox.FFReason) {
			gitIn(t, f.work, "switch", "-q", "feat/x")
			writeFile(t, filepath.Join(f.work, "a.txt"), "x\n")
			return f.req(t), outbox.FFDirty
		},
		"dirty after screen": func(t *testing.T, f *ffFixture) (outbox.FFRequest, outbox.FFReason) {
			gitIn(t, f.work, "switch", "-q", "feat/x")
			r := f.req(t)
			writeFile(t, filepath.Join(f.work, "a.txt"), "x\n")
			return r, outbox.FFDirty
		},
		"local moved": func(t *testing.T, f *ffFixture) (outbox.FFRequest, outbox.FFReason) {
			r := f.req(t)
			gitIn(t, f.work, "update-ref", "refs/heads/feat/x", gitIn(t, f.work, "commit-tree", "-p", f.local, "-m", "x", f.local+"^{tree}"))
			return r, outbox.FFLocalMoved
		},
		"checked out later": func(t *testing.T, f *ffFixture) (outbox.FFRequest, outbox.FFReason) {
			// Checked out after the screen is FFRunsChanged (TestFastForwardCheckedOutAfterTheScreen);
			// here the screen saw it checked out, and a local file is in the way.
			gitIn(t, f.work, "switch", "-q", "feat/x")
			writeFile(t, filepath.Join(f.work, "added.txt"), "mine\n")
			return f.req(t), outbox.FFPathExists
		},
		"unknown remote url": func(t *testing.T, f *ffFixture) (outbox.FFRequest, outbox.FFReason) {
			r := f.req(t)
			r.Allowed = []string{"https://github.com/other/repo.git"}
			return r, outbox.FFNotTheRepository
		},
	}
	for name, mk := range stops {
		t.Run(name, func(t *testing.T) {
			f := newFF(t)
			tmp := t.TempDir()
			t.Setenv("TMPDIR", tmp)
			req, want := mk(t, f)
			before := f.branch(t)
			err := f.repo.FastForward(ctx, req)
			if reason(err) != want {
				t.Fatalf("err = %v, want %s", err, want)
			}
			if f.branch(t) != before {
				t.Error("the branch moved")
			}
			if _, e := os.Stat(filepath.Join(f.work, "added.txt")); e == nil && name != "checked out later" {
				t.Error("the work tree changed")
			}
			f.leftovers(t, tmp)
		})
	}
}

// Invalid requests are refused before anything is made.
func TestAttackFastForwardInvalidRequest(t *testing.T) {
	f := newFF(t)
	tmp := t.TempDir()
	t.Setenv("TMPDIR", tmp)
	mods := map[string]func(r *outbox.FFRequest){
		"branch option":   func(r *outbox.FFRequest) { r.Branch = "--upload-pack=x" },
		"branch dotdot":   func(r *outbox.FFRequest) { r.Branch = "a/../b" },
		"change id path":  func(r *outbox.FFRequest) { r.ChangeID = "../../heads/main" },
		"change id empty": func(r *outbox.FFRequest) { r.ChangeID = "" },
		"change id long":  func(r *outbox.FFRequest) { r.ChangeID = strings.Repeat("a", 65) },
		"remote upper":    func(r *outbox.FFRequest) { r.RemoteOID = strings.ToUpper(r.RemoteOID) },
		"remote short":    func(r *outbox.FFRequest) { r.RemoteOID = r.RemoteOID[:10] },
		"local option":    func(r *outbox.FFRequest) { r.LocalOID = "--all" },
		"url newline":     func(r *outbox.FFRequest) { r.URL = ffURL + "\nx" },
		"url option":      func(r *outbox.FFRequest) { r.URL = "--upload-pack=x" },
		"url file":        func(r *outbox.FFRequest) { r.URL = "file:///etc" },
		"url ext":         func(r *outbox.FFRequest) { r.URL = "ext::sh -c 'touch /tmp/x'" },
		"no allowed":      func(r *outbox.FFRequest) { r.Allowed = nil },
		"pin not pinnable": func(r *outbox.FFRequest) {
			r.Runs = append(r.Runs, outbox.PushRun{Kind: outbox.RunConfig, Name: "core.editor", Value: "x", InRepo: true})
		},
	}
	for name, m := range mods {
		t.Run(name, func(t *testing.T) {
			r := f.req(t)
			m(&r)
			if err := f.repo.FastForward(context.Background(), r); err == nil {
				t.Fatal("accepted")
			}
			if f.branch(t) != f.local {
				t.Error("the branch moved")
			}
			f.leftovers(t, tmp)
		})
	}
}

// More than MaxFFCommits new commits is refused, nothing written.
func TestAttackFastForwardTooManyCommits(t *testing.T) {
	f := newFF(t)
	other := filepath.Join(f.root, "other")
	// The empty commits commit makes, made by one git (Issue #149).
	cs := make([]gitfixture.Change, outbox.MaxFFCommits+1)
	for i := range cs {
		cs[i] = gitfixture.Change{Msg: "c"}
	}
	oids := gitfixture.At(t, other).Commits(cs...)
	f.remote = oids[len(oids)-1]
	gitIn(t, other, "push", "-q", "origin", "feat/x")
	tmp := t.TempDir()
	t.Setenv("TMPDIR", tmp)
	if err := f.repo.FastForward(context.Background(), f.req(t)); reason(err) != outbox.FFTooMany {
		t.Fatalf("err = %v", err)
	}
	if f.branch(t) != f.local {
		t.Error("the branch moved")
	}
	f.leftovers(t, tmp)
	// and nothing was copied into the local object store
	if err := exec.Command("git", "-C", f.work, "cat-file", "-e", f.remote).Run(); err == nil {
		t.Error("the commits were copied although too many")
	}
}

// Two fast-forwards at once for the same change: the branch ends at the commit, no ref
// or folder is left.
func TestAttackFastForwardConcurrent(t *testing.T) {
	f := newFF(t)
	tmp := t.TempDir()
	t.Setenv("TMPDIR", tmp)
	req := f.req(t)
	var wg sync.WaitGroup
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_ = f.repo.FastForward(context.Background(), req)
		}()
	}
	wg.Wait()
	if got := f.branch(t); got != f.remote {
		t.Errorf("feat/x = %s", got)
	}
	f.leftovers(t, tmp)
	if out := gitIn(t, f.work, "fsck", "--no-dangling"); strings.Contains(out, "error") {
		t.Errorf("fsck: %s", out)
	}
}

// CleanFastForward touches only old yugao-ff-* folders of the user's that are not links.
func TestAttackCleanFastForwardTemp(t *testing.T) {
	f := newFF(t)
	tmp := t.TempDir()
	t.Setenv("TMPDIR", tmp)
	old := time.Now().Add(-2 * time.Hour)
	mkOld := func(n string) string {
		p := filepath.Join(tmp, n)
		os.MkdirAll(p, 0o755)
		os.Chtimes(p, old, old)
		return p
	}
	stale := mkOld("yugao-ff-old")
	fresh := filepath.Join(tmp, "yugao-ff-new")
	os.Mkdir(fresh, 0o755)
	other := mkOld("not-yugao")
	target := mkOld("target-of-link")
	writeFile(t, filepath.Join(target, "keep"), "x")
	os.Symlink(target, filepath.Join(tmp, "yugao-ff-link"))
	if err := f.repo.CleanFastForward(context.Background()); err != nil {
		t.Fatal(err)
	}
	for p, want := range map[string]bool{stale: false, fresh: true, other: true, filepath.Join(target, "keep"): true} {
		if _, err := os.Lstat(p); (err == nil) != want {
			t.Errorf("%s exists = %v, want %v", filepath.Base(p), err == nil, want)
		}
	}
	// a hostile ref under incoming with a bad name is left alone, others removed
	gitIn(t, f.work, "update-ref", IncomingRefs+"ch_1", f.local)
	gitIn(t, f.work, "update-ref", IncomingRefs+"a.b", f.local)
	if err := f.repo.CleanFastForward(context.Background()); err != nil {
		t.Fatal(err)
	}
	if out := gitIn(t, f.work, "for-each-ref", IncomingRefs); strings.Contains(out, "ch_1") {
		t.Errorf("ch_1 not removed: %s", out)
	}
}
