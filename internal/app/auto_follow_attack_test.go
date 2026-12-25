package app

import (
	"context"
	"errors"
	"strings"
	"testing"
	"unicode"

	"github.com/amasok/yugao/internal/domain/review"
)

// Attacks on aligning a base with no one asked (#419): approvals that appear while it runs,
// values of the store or of GitHub that are another's, and branch names GitHub should not
// give.

// An approval in any state that comes up while GitHub is read is neither thrown away nor
// passed over: nothing is written or signed.
func TestAttackAutoFollowApprovalAppearsInAnyState(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		set  string
		told bool // told how many approvals wait
	}{
		"not sent":           {`state = 'pending'`, true},
		"tried and put back": {`state = 'pending', attempts = 1, first_sent_at = '2026-01-01T00:00:00Z'`, false},
		"being sent":         {`state = 'sending'`, false},
		"held":               {`state = 'held'`, false},
		"failed":             {`state = 'failed'`, false},
		"may be on GitHub":   {`state = 'held', verify = 1, attempts = 2`, false},
		"to be looked for":   {`state = 'pending', verify = 1`, false},
	} {
		for when, fetch := range map[string]bool{"read once": false, "after the fetch": true} {
			t.Run(name+" "+when, func(t *testing.T) {
				f := followable(t)
				f.approveRespondOnMain(t)
				f.exec(t, `UPDATE outbox SET state = 'discarded' WHERE state = 'pending'`)
				if fetch { // the base is to be fetched first: it comes up after the fetch
					f.git.setTracking("origin/release", f.git.oid("main"))
					f.remote.setBranch("release", f.git.commit("release", "merged below"))
				}
				was := f.stored(t)
				reads := 0
				at := 1
				if fetch {
					at = 2
				}
				f.hooked(t, nil, func() {
					if reads++; reads == at {
						f.exec(t, `UPDATE outbox SET `+tc.set+` WHERE state = 'discarded'`)
					}
				})
				got := f.follow(t)
				if reads < at {
					t.Fatalf("GitHub read %d times, want %d", reads, at)
				}
				if tc.told && (len(got) != 1 || got[0].Aligned || got[0].Approvals != 1) || !tc.told && len(got) != 0 {
					t.Errorf("followed = %+v", got)
				}
				f.unmoved(t, was)
			})
		}
	}
}

// Values of the store that are not the ones signed are not signed again.
func TestAttackAutoFollowStoreRewritten(t *testing.T) {
	t.Parallel()
	for name, q := range map[string]string{
		"the number":          `UPDATE changes SET pr_number = 2`,
		"the node id":         `UPDATE changes SET pr_node_id = 'PR_2'`,
		"the base":            `UPDATE changes SET base_branch = 'dev'`,
		"the head's branch":   `UPDATE changes SET head_branch = 'feat/other'`,
		"the signature":       `UPDATE changes SET pr_link_sig = 'v1:00'`,
		"no signature":        `UPDATE changes SET pr_link_sig = NULL`,
		"the repository":      `UPDATE repo_meta SET name = 'other'`,
		"the snapshot's base": `UPDATE pr_snapshots SET base_branch = 'dev'`,
	} {
		t.Run(name, func(t *testing.T) {
			f := followable(t)
			f.exec(t, q)
			was := f.stored(t)
			got := f.follow(t)
			if name == "the snapshot's base" {
				// Only GitHub's base counts: the store's snapshot picks nothing.
				if len(got) != 1 || !got[0].Aligned || got[0].To != "release" || !strings.HasPrefix(f.stored(t), "release ") {
					t.Errorf("followed = %+v, stored = %q", got, f.stored(t))
				}
				return
			}
			for _, g := range got {
				if g.Aligned {
					t.Fatalf("aligned: %+v", g)
				}
			}
			f.unmoved(t, was)
		})
	}
}

// What GitHub gives for another pull request, or of another repository or branch, is not
// taken for the linked one.
func TestAttackAutoFollowAnotherPullRequest(t *testing.T) {
	t.Parallel()
	for name, edit := range map[string]func(*review.LinkRead){
		"the head's branch":  func(r *review.LinkRead) { r.HeadBranch = "feat/other" },
		"from a fork":        func(r *review.LinkRead) { r.CrossRepository = true },
		"another repository": func(r *review.LinkRead) { r.Repo = "octo/other" },
		"another number":     func(r *review.LinkRead) { r.Number = 9 },
	} {
		t.Run(name, func(t *testing.T) {
			f := followable(t)
			f.hooked(t, edit, nil)
			was := f.stored(t)
			got := f.follow(t)
			if len(got) != 1 || got[0].Aligned || !errors.Is(got[0].Err, ErrAlignOtherPR) {
				t.Errorf("followed = %+v", got)
			}
			f.unmoved(t, was)
		})
	}
}

// The base changes once more, or back, while the first new one is fetched: nothing is
// written of either, and nothing is told (the next sync sees what is there then).
func TestAttackAutoFollowBaseMovesWhileFetched(t *testing.T) {
	t.Parallel()
	for name, second := range map[string]string{"again": "dev", "back": "main"} {
		t.Run(name, func(t *testing.T) {
			f := followable(t)
			f.git.setBranch("dev", f.git.oid("main"))
			devTip := f.git.commit("dev", "another")
			f.git.setTracking("origin/dev", f.git.oid("main"))
			f.remote.setBranch("dev", devTip)
			f.git.setTracking("origin/release", f.git.oid("main"))
			tip := f.git.commit("release", "merged below")
			f.remote.setBranch("release", tip)
			was := f.stored(t)
			reads := 0
			f.hooked(t, func(r *review.LinkRead) {
				if reads++; reads > 1 {
					r.BaseBranch, r.BaseOID = second, devTip
				}
			}, nil)
			if got := f.follow(t); len(got) != 0 {
				t.Errorf("followed = %+v", got)
			}
			f.unmoved(t, was)
			if unlock, err := f.lock.LockSend(context.Background()); err != nil {
				t.Errorf("the send lock is still held: %v", err)
			} else {
				unlock()
			}
		})
	}
}

// A base of a name no branch can have is neither fetched, written nor signed, and what is
// told of it holds no character that would move the terminal.
func TestAttackAutoFollowBadBaseNames(t *testing.T) {
	t.Parallel()
	for name, base := range map[string]string{
		"an escape":       "a\x1b[2Jb",
		"a new line":      "a\nb",
		"a bidi override": "a‮b",
		"256 bytes":       strings.Repeat("a", 256),
		"very long":       strings.Repeat("長", 100_000),
		"a refspec":       "a:refs/heads/main",
		"two dots":        "a/../main",
		"an option":       "--upload-pack=x",
		"a lock's name":   "a.lock",
		"not UTF-8":       "a\xffb",
	} {
		t.Run(name, func(t *testing.T) {
			f := followable(t)
			f.hooked(t, func(r *review.LinkRead) { r.BaseBranch = base }, nil)
			was := f.stored(t)
			got := f.follow(t)
			if len(got) != 1 || got[0].Aligned || !errors.Is(got[0].Err, ErrAlignBadBase) {
				t.Fatalf("followed = %+v", got)
			}
			to := string(got[0].To)
			if len([]rune(to)) > 256 || strings.ContainsFunc(to, func(r rune) bool { return unicode.IsControl(r) || unicode.Is(unicode.Cf, r) }) {
				t.Errorf("told %q", to)
			}
			if len(f.hgit.bases) != 0 {
				t.Errorf("fetched %+v", f.hgit.bases)
			}
			f.unmoved(t, was)
		})
	}
}

// Another TUI aligns the same change while this one reads GitHub: one alignment, one record,
// and nothing told by the one that came second.
func TestAttackAutoFollowTwiceAtOnce(t *testing.T) {
	t.Parallel()
	f := followable(t)
	var first []AutoFollowed
	reads := 0
	f.hooked(t, nil, func() {
		if reads++; reads == 1 {
			first = f.follow(t) // (through the same reader: its own read is the second)
		}
	})
	got := f.follow(t)
	if len(first) != 1 || !first[0].Aligned || len(got) != 0 {
		t.Errorf("the other = %+v, this one = %+v", first, got)
	}
	if n := f.countRows(t, `SELECT count(*) FROM auto_follows`); n != 1 {
		t.Errorf("%d records", n)
	}
}

// The longest name a branch may have (255 bytes) is recorded whole: the screen to merge
// still warns of it.
func TestAttackAutoFollowLongestBaseName(t *testing.T) {
	t.Parallel()
	for name, base := range map[string]string{
		"ascii":      strings.Repeat("a", 255),
		"multi-byte": strings.Repeat("長", 85),
	} {
		t.Run(name, func(t *testing.T) {
			f := alignable(t)
			f.git.setBranch(base, f.git.oid("main"))
			f.git.setTracking("origin/"+base, f.git.oid("main"))
			f.remote.setBranch(base, f.git.oid("main"))
			f.moveBase(1, base)
			f.wired(t)
			got := f.follow(t)
			if len(got) != 1 || !got[0].Aligned {
				t.Fatalf("followed = %+v", got)
			}
			fo, err := baseFollowed(context.Background(), testStore{f.st}, review.ChangeID(f.id), base)
			if err != nil || fo == nil || string(fo.To) != base {
				t.Errorf("for the merge = %+v, %v", fo, err)
			}
		})
	}
}
