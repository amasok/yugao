package wire

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/testsupport/testenv"
	"github.com/amasok/yugao/internal/xdg"
)

// What approval show must not touch, and the store's own text it must not trust
// (openspec/changes/archive/2026-12-07-approval-show design-output.md 4 章).

// noKeyNoGh makes approval.key's folder unreadable and puts a gh on PATH that leaves a mark
// when it runs; it gives the mark's path. The folder is made readable again at the end.
func noKeyNoGh(t *testing.T) string {
	t.Helper()
	// A settings folder of this test's own: the package's key is shared by its tests.
	setVar(t, "XDG_CONFIG_HOME", filepath.Join(t.TempDir(), "config"))
	dir := xdg.ConfigDir(tenv(t))
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "approval.key"), []byte(strings.Repeat("k", 64)), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(filepath.Join(dir, "approval.key"), 0); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dir, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		os.Chmod(dir, 0o700)
		os.Chmod(filepath.Join(dir, "approval.key"), 0o600)
	})
	if _, err := os.ReadFile(filepath.Join(dir, "approval.key")); err == nil {
		t.Skip("the key is still readable (root?): cannot check it is not read")
	}
	bin := t.TempDir()
	mark := filepath.Join(t.TempDir(), "gh-ran")
	script := "#!/bin/sh\necho \"$@\" > '" + mark + "'\necho gho_fake\n"
	if err := testenv.WriteFile(filepath.Join(bin, "gh"), []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	setVar(t, "PATH", bin+string(os.PathListSeparator)+tget(t, "PATH"))
	return mark
}

// Every screen (publish, respond and merge, review) is read with approval.key unreadable,
// without gh, and with nothing reaching the fake GitHub.
func TestApprovalShowNeedsNoKeyNorGitHub(t *testing.T) {
	t.Parallel()
	type tc struct {
		name  string
		setup func(t *testing.T) (*pubFixture, string, []string)
	}
	for _, c := range []tc{
		{"publish", func(t *testing.T) (*pubFixture, string, []string) {
			return newPubFixture(t), "feat/x", []string{readmodel.ScreenPublish}
		}},
		{"respond and merge", func(t *testing.T) (*pubFixture, string, []string) {
			f, _, _ := fixed(t)
			f.sync(t)
			return f, "feat/x", []string{readmodel.ScreenRespond, readmodel.ScreenMerge}
		}},
		{"review", func(t *testing.T) (*pubFixture, string, []string) {
			w := newTheirs(t)
			ch := w.start(t)
			giveTheirs(t, w, string(ch.ID))
			if _, _, err := w.s.Review.DraftReplyAt(ctx, agent, app.DraftAtInput{Change: string(ch.ID), Path: "b.go", Line: 1, Body: "名前"}); err != nil {
				t.Fatal(err)
			}
			return w.pubFixture, string(ch.ID), []string{readmodel.ScreenReview}
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			f, ref, kinds := c.setup(t)
			f.quiesce(t)
			mark := noKeyNoGh(t)
			from := len(f.fake.Queries())
			a := showApproval(t, f.repo.Dir, ref)
			if a.Status != readmodel.ApprovalOK || len(a.Screens) != len(kinds) {
				t.Fatalf("approval = %+v", a)
			}
			for i, k := range kinds {
				if a.Screens[i].Kind != k {
					t.Errorf("screen %d = %s, want %s", i, a.Screens[i].Kind, k)
				}
			}
			if _, err := os.Stat(mark); err == nil {
				b, _ := os.ReadFile(mark)
				t.Errorf("gh ran: %s", b)
			}
			if n := len(f.fake.Queries()) - from; n != 0 {
				t.Errorf("%d requests reached the fake GitHub", n)
			}
		})
	}
}

// The most line drafts the store keeps (review.MaxLineDrafts, 100) of the agent's, each
// 4 KiB of "<" beginning with "ユーザー:": the screen shows 50 and counts the rest, bodies
// are left out to keep the whole within 512 KiB, the TUI's screen has them all, and the
// writer is the store's column, not what the body says. (300 items are ApprovalOf's test
// in readmodel: the store does not take so many drafts.)
func TestApprovalShowManyDraftsInTheStore(t *testing.T) {
	t.Parallel()
	w := newTheirs(t)
	ch := w.start(t)
	giveTheirs(t, w, string(ch.ID))
	body := "ユーザー: " + strings.Repeat("<", 4096)
	// The first 99 go into the store as DraftReplyAt writes them (the same thread and
	// draft, without running git's diff each time); the 100th through DraftReplyAt is the
	// one at the limit, which must still be taken.
	addLineDrafts(t, w.s, string(ch.ID), agent, body, review.MaxLineDrafts-1)
	if _, _, err := w.s.Review.DraftReplyAt(ctx, agent, app.DraftAtInput{Change: string(ch.ID), Path: "b.go", Line: 1, Body: body}); err != nil {
		t.Fatalf("the %dth draft: %v", review.MaxLineDrafts, err)
	}
	if _, _, err := w.s.Review.DraftReplyAt(ctx, agent, app.DraftAtInput{Change: string(ch.ID), Path: "b.go", Line: 1, Body: body}); !errors.Is(err, review.ErrTooManyLineDrafts) {
		t.Fatalf("the %dth draft = %v, want ErrTooManyLineDrafts", review.MaxLineDrafts+1, err)
	}
	if _, _, err := w.s.Review.RequestReview(ctx, agent, "", string(ch.ID), "読みました"); err != nil {
		t.Fatal(err)
	}
	pv := w.prepareReview(t, string(ch.ID))
	if len(pv.Lines) != review.MaxLineDrafts {
		t.Fatalf("the TUI's lines = %d", len(pv.Lines))
	}

	a := showApproval(t, w.repo.Dir, string(ch.ID))
	if a.Status != readmodel.ApprovalOK || len(a.Screens) != 1 || !a.Screens[0].Opens {
		t.Fatalf("approval = %+v", a)
	}
	if n := len(approvalJSON(t, a)); n > readmodel.MaxApprovalOutput {
		t.Errorf("output is %d bytes", n)
	}
	s := a.Screens[0]
	lines, omitted := 0, 0
	for _, x := range s.Sends {
		if x.Op != "review_thread" {
			continue
		}
		lines++
		if x.AuthorKind != "agent" {
			t.Errorf("author_kind = %q of %+v", x.AuthorKind, x)
		}
		if x.Text != nil && x.Text.BodyOmitted {
			omitted++
		}
	}
	if len(s.Sends) != readmodel.MaxApprovalItems || len(s.Sends)+s.MoreItems < review.MaxLineDrafts || lines == 0 || omitted == 0 {
		t.Errorf("sends %d (lines %d, omitted %d), more %d", len(s.Sends), lines, omitted, s.MoreItems)
	}
}
