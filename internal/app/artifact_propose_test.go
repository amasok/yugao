package app

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
)

// The proposals of artifacts (openspec/changes/archive/2026-12-25-pr-artifacts design-write.md 3 章, tasks.md
// 3.2・3.6): put, replaced and withdrawn in the store alone.

func draftNames(ds []readmodel.ArtifactDraft) string {
	var out []string
	for _, d := range ds {
		out = append(out, d.Name.String())
	}
	return strings.Join(out, ",")
}

// An agent puts a proposal on the user's own open pull request; both read it; GitHub is
// not written, and nothing waits to be sent.
func TestProposeArtifact(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newArtFix(t, ghArt(11, 4, "test-report", "old report", artViewer), ghArt(12, 5, "test-report", "theirs", 7))
	if err := f.run(t, SyncOptions{}); err != nil {
		t.Fatal(err)
	}
	writes := f.remote.writes()
	outbox := f.count(t, `SELECT count(*) FROM outbox`)
	got, err := f.review.ProposeArtifact(ctx, syncMCP, ArtifactInput{Change: f.change, Name: "test-report", Body: "# Report\r\n\r\nall green\r\n"})
	if err != nil {
		t.Fatal(err)
	}
	if got.Change != f.change || got.Draft == nil || got.Draft.Name != "test-report" || got.Draft.Type != review.ArtifactMarkdown ||
		got.Draft.ProposedBy != string(syncMCP) || got.Draft.ByUser || got.Draft.Body != "" || got.NextAction == "" {
		t.Fatalf("proposed = %+v (draft %+v)", got, got.Draft)
	}
	// It would replace the viewer's own of that name (not another's), and says so.
	if got.Draft.Replaces != 4 {
		t.Errorf("replaces = %d, want 4", got.Draft.Replaces)
	}
	for _, viewer := range []actor.Actor{pubUser, syncMCP} {
		list := f.list(t, viewer)
		if draftNames(list.Drafts) != "test-report" || list.Drafts[0].Body != "" || list.Drafts[0].Replaces != 4 {
			t.Errorf("%s lists %+v", viewer, list.Drafts)
		}
		if list.CanPropose != true {
			t.Errorf("%s: CanPropose false on one's own open pull request", viewer)
		}
	}
	// One read alone has the body, its line breaks made LF.
	one, err := f.query.ArtifactDraft(ctx, syncMCP, f.change, "test-report")
	if err != nil || one.Body != "# Report\n\nall green\n" || one.BodyBytes != len("# Report\n\nall green\n") {
		t.Fatalf("one = %+v, %v", one, err)
	}
	if _, err := f.query.ArtifactDraft(ctx, syncMCP, f.change, "Test-Report"); !errors.Is(err, review.ErrNoArtifactDraft) {
		t.Errorf("a proposal of another name: %v", err)
	}
	// The change's detail counts it.
	d, err := f.query.Detail(ctx, pubUser, f.change)
	if err != nil || d.PR == nil || d.PR.Artifacts == nil || d.PR.Artifacts.Drafts != 1 || d.PR.Artifacts.Count != 2 {
		t.Errorf("detail's artifacts = %+v, %v", d.PR, err)
	}
	// What was seen is kept for the confirmation screen of the next stage.
	if n := f.count(t, `SELECT count(*) FROM artifact_drafts WHERE change_id = ? AND name = 'test-report' AND seen_number = 4 AND seen_sha <> '' AND proposed_by = ?`, f.change, string(syncMCP)); n != 1 {
		t.Errorf("the row with what was seen: %d", n)
	}
	// Withdrawn: gone for both.
	gone, err := f.review.WithdrawArtifact(ctx, syncMCP, f.change, "test-report")
	if err != nil || gone.Withdrawn != "test-report" || gone.Draft != nil {
		t.Fatalf("withdrawn = %+v, %v", gone, err)
	}
	if list := f.list(t, pubUser); len(list.Drafts) != 0 {
		t.Errorf("after withdrawing: %+v", list.Drafts)
	}
	if _, err := f.review.WithdrawArtifact(ctx, syncMCP, f.change, "test-report"); !errors.Is(err, review.ErrNoArtifactDraft) {
		t.Errorf("withdrawn twice: %v", err)
	}
	if f.remote.writes() != writes || f.count(t, `SELECT count(*) FROM outbox`) != outbox {
		t.Errorf("GitHub was written %d times, the outbox has %d more", f.remote.writes()-writes, f.count(t, `SELECT count(*) FROM outbox`)-outbox)
	}
}

// The user's proposal is not an agent's to replace or to withdraw; an agent's is the user's.
func TestProposeArtifactTheUsersIsKept(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newArtFix(t)
	if err := f.run(t, SyncOptions{}); err != nil {
		t.Fatal(err)
	}
	put := func(by actor.Actor, name, body string) error {
		_, err := f.review.ProposeArtifact(ctx, by, ArtifactInput{Change: f.change, Name: name, Body: body})
		return err
	}
	if err := put(pubUser, "notes", "the user's"); err != nil {
		t.Fatal(err)
	}
	for _, agent := range []actor.Actor{syncMCP, actor.AgentCLI} {
		if err := put(agent, "notes", "the agent's"); !errors.Is(err, review.ErrArtifactDraftByUser) {
			t.Errorf("%s over the user's: %v", agent, err)
		}
		if _, err := f.review.WithdrawArtifact(ctx, agent, f.change, "notes"); !errors.Is(err, review.ErrArtifactDraftByUser) {
			t.Errorf("%s withdrawing the user's: %v", agent, err)
		}
	}
	if one, err := f.query.ArtifactDraft(ctx, pubUser, f.change, "notes"); err != nil || one.Body != "the user's" || !one.ByUser {
		t.Fatalf("the user's after the agents tried: %+v, %v", one, err)
	}
	// An agent's: the user edits it (it becomes the user's), and then withdraws it.
	if err := put(syncMCP, "report", "the agent's"); err != nil {
		t.Fatal(err)
	}
	if err := put(pubUser, "report", "edited"); err != nil {
		t.Fatal(err)
	}
	if err := put(syncMCP, "report", "back"); !errors.Is(err, review.ErrArtifactDraftByUser) {
		t.Errorf("an agent over what the user edited: %v", err)
	}
	if _, err := f.review.WithdrawArtifact(ctx, pubUser, f.change, "report"); err != nil {
		t.Errorf("the user withdrawing: %v", err)
	}
	// Who may: the user in the TUI and the agents, nobody else.
	for by, want := range map[actor.Actor]error{actor.UserWeb: actor.ErrTUIOnly, actor.UserChrome: actor.ErrNotFromChrome,
		actor.Actor("github:me"): actor.ErrUnknownActor, actor.Actor("user:root"): actor.ErrUnknownActor} {
		if err := put(by, "other", "b"); !errors.Is(err, want) {
			t.Errorf("%s: %v, want %v", by, err, want)
		}
		if _, err := f.review.WithdrawArtifact(ctx, by, f.change, "notes"); !errors.Is(err, want) {
			t.Errorf("%s withdrawing: %v, want %v", by, err, want)
		}
	}
	if got := draftNames(f.list(t, pubUser).Drafts); got != "notes" {
		t.Errorf("left: %s", got)
	}
}

// The limits: the name's form, a name that folds to another's, the size of a body, ten a
// change. Nothing refused is written.
func TestProposeArtifactLimits(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newArtFix(t)
	if err := f.run(t, SyncOptions{}); err != nil {
		t.Fatal(err)
	}
	put := func(name, body string) error {
		_, err := f.review.ProposeArtifact(ctx, syncMCP, ArtifactInput{Change: f.change, Name: name, Body: body})
		return err
	}
	if err := put("Test Report", strings.Repeat("a", review.MaxArtifactDraftBody)); err != nil {
		t.Fatalf("a body at the limit: %v", err)
	}
	for _, tc := range []struct {
		name, body string
		want       error
	}{
		{"big", strings.Repeat("a", review.MaxArtifactDraftBody+1), review.ErrArtifactDraftLong},
		{"big", strings.Repeat("a", 4*review.MaxArtifactDraftBody), review.ErrArtifactDraftLong},
		{"empty", " \n ", review.ErrArtifactDraftEmpty},
		{"esc", "a\x1b[2Jb", review.ErrArtifactDraftUnsafe},
		{"osc", "a\x1b]52;c;aGk=\x07", review.ErrArtifactDraftUnsafe},
		{"bidi", "a\u202eb", review.ErrArtifactDraftUnsafe},
		{"bad\xff", "b", review.ErrArtifactDraftName},
		{"a/b", "b", review.ErrArtifactDraftName},
		{"../x", "b", review.ErrArtifactDraftName},
		{"a\x1b[2Jb", "b", review.ErrArtifactDraftName},
		{"a\nb", "b", review.ErrArtifactDraftName},
		{strings.Repeat("n", review.MaxArtifactDraftName+1), "b", review.ErrArtifactDraftName},
		{"2031", "b", review.ErrArtifactDraftDigits},
		{"test report", "b", review.ErrArtifactDraftClash}, // folds to Test Report
		{"TEST REPORT", "b", review.ErrArtifactDraftClash},
		{"Ｔｅｓｔ Ｒｅｐｏｒｔ", "b", review.ErrArtifactDraftClash}, // the full width forms
	} {
		if err := put(tc.name, tc.body); !errors.Is(err, tc.want) {
			t.Errorf("%.20q / %.10q: %v, want %v", tc.name, tc.body, err, tc.want)
		}
	}
	if n := f.count(t, `SELECT count(*) FROM artifact_drafts`); n != 1 {
		t.Fatalf("%d proposals after the refused ones", n)
	}
	for i := 1; i < review.MaxArtifactDrafts; i++ {
		if err := put(fmt.Sprintf("n%d", i), "b"); err != nil {
			t.Fatal(err)
		}
	}
	if err := put("one-more", "b"); !errors.Is(err, review.ErrArtifactDraftMany) {
		t.Errorf("the eleventh: %v", err)
	}
	if err := put("n1", "again"); err != nil {
		t.Errorf("one of the ten written again: %v", err)
	}
	if list := f.list(t, syncMCP); len(list.Drafts) != review.MaxArtifactDrafts {
		t.Errorf("%d proposals listed", len(list.Drafts))
	}
}

// Where no proposal is put: a change with no pull request, another person's, a pull
// request closed, the settings turning the artifacts off.
func TestProposeArtifactTargets(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	in := func(change string) ArtifactInput { return ArtifactInput{Change: change, Name: "notes", Body: "b"} }
	t.Run("no pull request", func(t *testing.T) {
		t.Parallel()
		p := newPubFix(t)
		for _, by := range []actor.Actor{pubUser, syncMCP} {
			if _, err := p.review.ProposeArtifact(ctx, by, in(p.change)); !errors.Is(err, review.ErrNotPublished) {
				t.Errorf("%s: %v", by, err)
			}
		}
	})
	t.Run("closed", func(t *testing.T) {
		t.Parallel()
		f := newArtFix(t)
		if err := f.run(t, SyncOptions{}); err != nil {
			t.Fatal(err)
		}
		if _, err := f.review.ProposeArtifact(ctx, syncMCP, in(f.change)); err != nil {
			t.Fatal(err)
		}
		f.edit(1, func(r *review.PRRead) { r.Snapshot.State = review.PRClosed })
		if err := f.run(t, SyncOptions{Force: true}); err != nil {
			t.Fatal(err)
		}
		_, err := f.review.ProposeArtifact(ctx, pubUser, ArtifactInput{Change: f.change, Name: "more", Body: "b"})
		if !errors.Is(err, review.ErrArtifactPRNotOpen) && !errors.Is(err, review.ErrChangeClosed) {
			t.Errorf("on a closed pull request: %v", err)
		}
		if f.list(t, pubUser).CanPropose {
			t.Error("CanPropose on a closed pull request")
		}
		// What was left there can still be taken away.
		if _, err := f.review.WithdrawArtifact(ctx, pubUser, f.change, "notes"); err != nil {
			t.Errorf("withdrawing from a closed pull request: %v", err)
		}
	})
	t.Run("another person's", func(t *testing.T) {
		t.Parallel()
		f := newArtFix(t)
		f.edit(1, func(r *review.PRRead) { r.Snapshot.Author = &review.PRAuthor{Login: "hanako"} })
		if err := f.run(t, SyncOptions{}); err != nil {
			t.Fatal(err)
		}
		for _, by := range []actor.Actor{pubUser, syncMCP} {
			if _, err := f.review.ProposeArtifact(ctx, by, in(f.change)); err == nil {
				t.Errorf("%s put a proposal on another person's pull request", by)
			}
		}
		if f.list(t, pubUser).CanPropose || f.count(t, `SELECT count(*) FROM artifact_drafts`) != 0 {
			t.Error("another person's pull request takes proposals")
		}
	})
	t.Run("off", func(t *testing.T) {
		t.Parallel()
		f := newArtFix(t)
		if err := f.run(t, SyncOptions{}); err != nil {
			t.Fatal(err)
		}
		rv, q := New(testStore{f.st}, f.git, f.clock, fakeLinks{})
		rv, q = rv.WithoutArtifacts(), q.WithoutArtifacts()
		if _, err := rv.ProposeArtifact(ctx, syncMCP, in(f.change)); !errors.Is(err, ErrArtifactsOff) {
			t.Errorf("propose: %v", err)
		}
		if _, err := rv.WithdrawArtifact(ctx, syncMCP, f.change, "notes"); !errors.Is(err, ErrArtifactsOff) {
			t.Errorf("withdraw: %v", err)
		}
		if _, err := q.ArtifactDraft(ctx, syncMCP, f.change, "notes"); !errors.Is(err, ErrArtifactsOff) {
			t.Errorf("read: %v", err)
		}
		if _, _, err := q.ArtifactRedraft(ctx, pubUser, f.change, 1); !errors.Is(err, ErrArtifactsOff) {
			t.Errorf("redraft: %v", err)
		}
	})
}

// Writing one's own artifact again starts from its name and body, the user's only: not
// from a copy that was cut, nor from a row another person changed last, nor another's.
func TestArtifactRedraft(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	cut := ghArt(12, 2, "cut", strings.Repeat("x", review.MaxArtifactBody), artViewer)
	cut.BodyBytes += 10 // (the copy is the first part of a longer body)
	changed := ghArt(13, 3, "changed", "theirs now", artViewer)
	changed.UpdaterID = 7
	f := newArtFix(t, ghArt(11, 1, "mine", "# my report\n", artViewer), cut, changed, ghArt(14, 4, "theirs", "SECRET", 7))
	if err := f.run(t, SyncOptions{}); err != nil {
		t.Fatal(err)
	}
	name, body, err := f.query.ArtifactRedraft(ctx, pubUser, f.change, 1)
	if err != nil || name != "mine" || body != "# my report\n" {
		t.Fatalf("one's own: %q %q %v", name, body, err)
	}
	for number, want := range map[int]error{2: review.ErrArtifactRedraftInexact, 3: review.ErrArtifactRedraftOthers,
		4: review.ErrArtifactRedraftOthers, 99: ErrArtifactGone} {
		name, body, err := f.query.ArtifactRedraft(ctx, pubUser, f.change, number)
		if !errors.Is(err, want) || name != "" || body != "" {
			t.Errorf("#%d: %q %.10q %v, want %v", number, name, body, err, want)
		}
	}
	// Not an agent's: its own copy is read with get_artifact, which says body_exact.
	for _, by := range []actor.Actor{syncMCP, actor.AgentCLI} {
		if name, body, err := f.query.ArtifactRedraft(ctx, by, f.change, 1); !errors.Is(err, actor.ErrUserOnly) || name+body != "" {
			t.Errorf("%s: %q %q %v", by, name, body, err)
		}
	}
}
