package tui

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// The proposals of artifacts on the fakes (openspec/changes/archive/2026-12-25-pr-artifacts design-tui.md
// 4.1・4.2, design-write.md 3.3, tasks.md 3.5).

// ArtifactDraft is the fake's one proposal, with its body.
func (q *fakeQuery) ArtifactDraft(_ context.Context, viewer actor.Actor, ref, name string) (readmodel.ArtifactDraft, error) {
	if viewer != me {
		return readmodel.ArtifactDraft{}, fmt.Errorf("a proposal read as %s", viewer)
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	c, err := q.find(ref)
	if err != nil {
		return readmodel.ArtifactDraft{}, err
	}
	for _, d := range c.arts.Drafts {
		if d.Name.String() == name {
			return d, nil
		}
	}
	return readmodel.ArtifactDraft{}, review.ErrNoArtifactDraft
}

// ArtifactRedraft is the fake's start of writing one's own artifact again, as app decides it.
func (q *fakeQuery) ArtifactRedraft(_ context.Context, viewer actor.Actor, ref string, number int) (string, string, error) {
	if viewer != me {
		return "", "", fmt.Errorf("a redraft read as %s", viewer)
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	c, err := q.find(ref)
	if err != nil {
		return "", "", err
	}
	for _, a := range c.arts.Items {
		if a.Number != number {
			continue
		}
		switch {
		case !a.Mine:
			return "", "", review.ErrArtifactRedraftOthers
		case !a.BodyExact:
			return "", "", review.ErrArtifactRedraftInexact
		}
		return a.Name.String(), a.Body.String(), nil
	}
	return "", "", app.ErrArtifactGone
}

// ProposeArtifact records the proposal and writes it to the fake, as the user's.
func (h *fakeHand) ProposeArtifact(_ context.Context, by actor.Actor, in app.ArtifactInput) (readmodel.ArtifactProposed, error) {
	h.calls = append(h.calls, fmt.Sprintf("propose %s %s %q", by, in.Name, in.Body))
	if h.err != nil {
		return readmodel.ArtifactProposed{}, h.err
	}
	if in.Seen == nil || *in.Seen != h.q.artMark(in.Change, in.Name) {
		return readmodel.ArtifactProposed{}, review.ErrArtifactDraftMoved
	}
	d := readmodel.ArtifactDraft{Name: termsafe.TextOf(in.Name), Type: review.ArtifactMarkdown, Body: termsafe.TextOf(in.Body),
		BodyBytes: len(in.Body), ProposedBy: string(by), CreatedAt: draftAt, UpdatedAt: draftAt, ByUser: true, Mark: *in.Seen + "+"}
	h.q.write(in.Change, func(c *fakeChange) {
		c.arts.Drafts = slices.DeleteFunc(c.arts.Drafts, func(o readmodel.ArtifactDraft) bool { return o.Name == d.Name })
		c.arts.Drafts = append(c.arts.Drafts, d)
		slices.SortFunc(c.arts.Drafts, func(a, b readmodel.ArtifactDraft) int { return strings.Compare(a.Name.String(), b.Name.String()) })
		c.countArts()
	})
	return readmodel.ArtifactProposed{Draft: &d}, nil
}

// artMark is the version of the proposal named name of change id ("": none).
func (q *fakeQuery) artMark(id, name string) (mark string) {
	q.write(id, func(c *fakeChange) {
		for _, d := range c.arts.Drafts {
			if d.Name.String() == name {
				mark = d.Mark
			}
		}
	})
	return mark
}

const draftAt = "2026-12-25T10:31:00Z"

// draftFixture is the design's example (4.2) on one's own pull request: the three artifacts
// and the agent's proposal test-report.
func draftFixture(t *testing.T, w, h int, lang i18n.Lang) (*Model, *fakeChange, *fakeHand) {
	t.Helper()
	m, c, hand := artFixture(t, w, h, lang)
	at, _ := time.Parse(time.RFC3339, draftAt)
	m.opt.Now = func() time.Time { return at.Add(10 * time.Minute) }
	settleWrite(m, c, func(c *fakeChange) {
		c.ov.Role = "mine"
		c.arts.CanPropose = true
		c.arts.Drafts = []readmodel.ArtifactDraft{{Name: "test-report", Type: review.ArtifactMarkdown, Body: "# Report\n\nall green\n",
			BodyBytes: 1229, ProposedBy: "agent:mcp:claude-code", CreatedAt: draftAt, UpdatedAt: draftAt, Mark: "m1"}}
		c.countArts()
	})
	m.opt.Publish = &fakePutter{hand: hand}
	return m, c, hand
}

// typeText types s on the screen, a key a character.
func typeName(m *Model, s string) {
	for _, r := range s {
		artKeys(m, string(r))
	}
}

// The overview's line (4.1) and the list (4.2) as the design draws them.
func TestArtifactDraftsDrawn(t *testing.T) {
	t.Parallel()
	m, c, _ := draftFixture(t, 120, 30, i18n.Ja)
	// (The line is the one the overview's GitHub section and another's pull request draw.)
	if got := strings.Join(m.artifactsLine(120), "\n"); got != "   artifacts 3 (渡していない 1) ・ 案 1 ・ a で開く" {
		t.Errorf("the overview's line = %q", got)
	}
	// All handed: the counts of the artifacts and of the proposals. Proposals alone: said too.
	settleWrite(m, c, func(c *fakeChange) { c.arts.Items[2].Handed = true; c.countArts() })
	if got := strings.Join(m.artifactsLine(120), "\n"); got != "   artifacts 3 ・ 案 1 ・ a で開く" {
		t.Errorf("the overview's line = %q", got)
	}
	settleWrite(m, c, func(c *fakeChange) { c.arts.Items = nil; c.countArts() })
	if got := strings.Join(m.artifactsLine(120), "\n"); got != "   artifacts 0 ・ 案 1 ・ a で開く" {
		t.Errorf("the overview's line = %q", got)
	}
	m, _, _ = draftFixture(t, 120, 24, i18n.Ja)
	artKeys(m, "a")
	hhmm := func() string { at, _ := time.Parse(time.RFC3339, draftAt); return at.Local().Format("15:04") }()
	s := screenOf(m)
	wantOnScreen(t, s,
		"│ 付ける案 (GitHub にはまだありません) ",
		"│▌ ✎  test-report     Markdown  1.2 KiB  案: agent:mcp:claude-code "+hhmm+" ・ 新しく作る ",
		"│ GitHub (3) ",
		"│  #3 coverage        Markdown  4.0 KiB  ○ github:ci-bot ・ 今の head ",
		" enter 開く  e 直す  x 捨てる  c 新しく書く  o ブラウザ  ? すべて")
	// The proposals come first, a blank line between them and GitHub's.
	lines := strings.Split(s, "\n")
	at := func(part string) int {
		return slices.IndexFunc(lines, func(l string) bool { return strings.Contains(l, part) })
	}
	if d, g := at("test-report"), at("GitHub (3)"); d < 0 || g != d+2 || strings.Trim(lines[d+1], "│ ") != "" {
		t.Errorf("the proposal is at line %d, GitHub's heading at %d:\n%s", d, g, s)
	}
	// The cursor goes over both; n is the artifacts' alone.
	artKeys(m, "j")
	wantOnScreen(t, screenOf(m), "│▌ #3 coverage ", "│  ✎  test-report ", " enter 開く  n 渡す/渡さない  c 新しく書く  o ブラウザ  ctrl+r 取り込む  ? すべて")
	artKeys(m, "k", "k")
	wantOnScreen(t, screenOf(m), "│▌ ✎  test-report ")
	// No line is wider than the screen, narrow and in English too.
	for _, w := range []int{60, 80} {
		m, _, _ := draftFixture(t, w, 24, i18n.En)
		artKeys(m, "a")
		for _, l := range strings.Split(screenOf(m), "\n") {
			if cellWidth(l) > w {
				t.Errorf("at %d cells, a line of %d: %q", w, cellWidth(l), l)
			}
		}
		wantOnScreen(t, screenOf(m), "Proposals (not on GitHub yet)", "by agent:mcp:claude-code")
	}
}

// A proposal that would replace one's own artifact says which.
func TestArtifactDraftSaysWhatItReplaces(t *testing.T) {
	t.Parallel()
	m, c, _ := draftFixture(t, 120, 24, i18n.Ja)
	settleWrite(m, c, func(c *fakeChange) { c.arts.Drafts[0].Replaces = 2 })
	artKeys(m, "a")
	wantOnScreen(t, screenOf(m), "・ #2 を置き換える ")
}

// On another person's pull request there is neither the section nor c.
func TestArtifactDraftsOnlyOnOnesOwn(t *testing.T) {
	t.Parallel()
	m, _, hand := artFixture(t, 120, 24, i18n.Ja)
	artKeys(m, "a")
	if s := screenOf(m); strings.Contains(s, "付ける案") || strings.Contains(s, "c 新しく書く") {
		t.Errorf("another person's pull request shows:\n%s", s)
	}
	artKeys(m, "c")
	if v := m.top().(*artifactsView); v.naming || m.input != nil || len(hand.calls) != 0 ||
		m.status != "artifact を付けられるのは、PR が開いている自分の変更だけです" {
		t.Errorf("c on another's: naming %v, input %v, calls %q, status %q", v.naming, m.input != nil, hand.calls, m.status)
	}
}

// c asks for a name, then the body, and writes the proposal as the user's: the cursor goes
// on it. The name's letters are not the list's keys.
func TestArtifactDraftWritten(t *testing.T) {
	t.Parallel()
	m, _, hand := draftFixture(t, 120, 24, i18n.Ja)
	artKeys(m, "a", "j", "c") // (on another person's artifact: a new name is asked for)
	wantOnScreen(t, screenOf(m), "新しい artifact の名前: ▏")
	typeName(m, "qnotes x") // q, n and x are keys of the list
	wantOnScreen(t, screenOf(m), "新しい artifact の名前: qnotes x▏")
	if len(hand.calls) != 0 || len(m.stack) == 0 {
		t.Fatalf("typing a name wrote: %q", hand.calls)
	}
	artKeys(m, "backspace", "backspace", "enter")
	if m.input == nil || m.input.kind != inArtifact || m.input.artName != "qnotes" {
		t.Fatalf("after the name: input %+v", m.input)
	}
	wantOnScreen(t, screenOf(m), "artifact を付ける案 (Markdown。承認するまで GitHub には送りません)")
	m.input.ta.SetValue("# Notes\nline\n")
	artKeys(m, "ctrl+s")
	if want := []string{`propose user:tui qnotes "# Notes\nline\n"`}; !slices.Equal(hand.calls, want) {
		t.Fatalf("calls = %q, want %q", hand.calls, want)
	}
	if m.input != nil {
		t.Fatal("the input stayed open")
	}
	wantOnScreen(t, screenOf(m), "│▌ ✎  qnotes ", "│  ✎  test-report ", "案を置きました: qnotes (GitHub にはまだ送っていません)")
}

// A name that may not be one keeps the line open and says why; esc closes it.
func TestArtifactDraftNameRefused(t *testing.T) {
	t.Parallel()
	for name, want := range map[string]error{
		"12345":       review.ErrArtifactDraftDigits,
		"-x":          review.ErrArtifactDraftName,
		"a/b":         review.ErrArtifactDraftName,
		"Test-Report": review.ErrArtifactDraftClash, // folds to the proposal there is
	} {
		m, _, hand := draftFixture(t, 120, 24, i18n.Ja)
		artKeys(m, "a", "j", "c")
		typeName(m, name)
		artKeys(m, "enter")
		v := m.top().(*artifactsView)
		if !v.naming || m.input != nil || !m.isErr || m.status != i18n.Message(i18n.Ja, want) {
			t.Errorf("%q: naming %v, input %v, status %q (want %q)", name, v.naming, m.input != nil, m.status, i18n.Message(i18n.Ja, want))
		}
		artKeys(m, "esc")
		if v.naming || len(m.stack) == 0 || m.top() != view(v) || len(hand.calls) != 0 {
			t.Errorf("%q: after esc naming %v, top %T, calls %q", name, v.naming, m.top(), hand.calls)
		}
	}
}

// A body that cannot be one is refused before anything is written, and the input stays.
func TestArtifactDraftBodyRefused(t *testing.T) {
	t.Parallel()
	for body, want := range map[string]error{
		"   \n": review.ErrArtifactDraftEmpty,
		strings.Repeat("a", review.MaxArtifactDraftBody+1): review.ErrArtifactDraftLong,
	} {
		m, _, hand := draftFixture(t, 120, 24, i18n.Ja)
		artKeys(m, "a", "j", "c")
		typeName(m, "notes")
		artKeys(m, "enter")
		m.input.ta.SetValue(body)
		artKeys(m, "ctrl+s")
		if m.input == nil || len(hand.calls) != 0 || !m.isErr || m.status != i18n.Message(i18n.Ja, want) {
			t.Errorf("%.10q: input %v, calls %q, status %q", body, m.input != nil, hand.calls, m.status)
		}
	}
}

// e edits the proposal from its body; enter shows it; x discards it after one question.
func TestArtifactDraftEditedShownDiscarded(t *testing.T) {
	t.Parallel()
	m, c, hand := draftFixture(t, 120, 24, i18n.Ja)
	artKeys(m, "a", "e")
	if m.input == nil || m.input.artName != "test-report" || m.input.ta.Value() != "# Report\n\nall green\n" {
		t.Fatalf("e: input %+v", m.input)
	}
	m.input.ta.SetValue("# Report\n\nall green, twice\n")
	artKeys(m, "ctrl+s")
	if want := []string{`propose user:tui test-report "# Report\n\nall green, twice\n"`}; !slices.Equal(hand.calls, want) {
		t.Fatalf("calls = %q, want %q", hand.calls, want)
	}
	// n on it in the list says it needs no handing (#413).
	artKeys(m, "n")
	if len(hand.calls) != 1 || m.status != "付ける案は手元の文で、渡さなくても agent に見えます" {
		t.Errorf("n on a proposal of the list: calls %q, status %q", hand.calls, m.status)
	}
	m.status = ""
	// Its body, drawn, where nothing can be put from (the pull request closed); n says the
	// same.
	settleWrite(m, c, func(c *fakeChange) { c.arts.CanPropose = false })
	artKeys(m, "enter")
	wantOnScreen(t, screenOf(m), "artifact の案 test-report ─ acme/api #42", "案: user:tui", "付ける案 (GitHub にはまだありません。送るのは承認の後です)",
		"all green, twice", " m 整形/原文  e 直す  x 捨てる  o ブラウザ")
	artKeys(m, "n")
	if len(hand.calls) != 1 || m.status != "付ける案は手元の文で、渡さなくても agent に見えます" {
		t.Errorf("n on a proposal: calls %q, status %q", hand.calls, m.status)
	}
	// x asks once; anything but y keeps it.
	artKeys(m, "x")
	wantOnScreen(t, screenOf(m), "artifact の案 test-report を捨てますか? (y/N)")
	artKeys(m, "n")
	if len(hand.calls) != 1 {
		t.Fatalf("x then n discarded: %q", hand.calls)
	}
	artKeys(m, "x", "y")
	if len(hand.calls) != 2 || hand.calls[1] != "discard user:tui test-report m1+" {
		t.Fatalf("calls = %q", hand.calls)
	}
	// Its screen closes, and the list has no section any more.
	if _, ok := m.top().(*artifactsView); !ok {
		t.Fatalf("after discarding: %T", m.top())
	}
	if s := screenOf(m); strings.Contains(s, "✎") || strings.Contains(s, "付ける案 (") || !strings.Contains(s, "案を捨てました: test-report") {
		t.Errorf("after discarding:\n%s", s)
	}
	// e and x on an artifact say what they are for, and write nothing.
	artKeys(m, "e")
	if m.input != nil || !strings.Contains(m.status, "e で直せるのは付ける案です") {
		t.Errorf("e on an artifact: input %v, status %q", m.input != nil, m.status)
	}
	artKeys(m, "x")
	if m.confirm != nil || len(hand.calls) != 2 || !strings.Contains(m.status, "x で捨てられるのは付ける案です") {
		t.Errorf("x on an artifact: calls %q, status %q", hand.calls, m.status)
	}
}

// c on one's own artifact starts from its name and body; a copy that is not the whole of
// it, and a row another person changed last, give nothing to start from.
func TestArtifactRedraft(t *testing.T) {
	t.Parallel()
	m, c, hand := draftFixture(t, 120, 24, i18n.Ja)
	artKeys(m, "a", "j", "j") // #2 design-notes, one's own
	wantOnScreen(t, screenOf(m), "│▌ #2 design-notes ")
	// The name starts as the artifact's: kept, enter starts from its body.
	artKeys(m, "c")
	v := m.top().(*artifactsView)
	if !v.naming || v.name != "design-notes" || m.input != nil {
		t.Fatalf("c on one's own: naming %v, name %q, input %v", v.naming, v.name, m.input != nil)
	}
	artKeys(m, "enter")
	if m.input == nil || m.input.artName != "design-notes" || m.input.ta.Value() != "# Notes\n" {
		t.Fatalf("enter on the name kept: input %+v", m.input)
	}
	artKeys(m, "esc")
	// Changed, it is a new proposal of the name typed, its body empty (a list of one's own
	// artifacts alone can still get a new one).
	artKeys(m, "c")
	typeName(m, "-v2")
	artKeys(m, "enter")
	if m.input == nil || m.input.artName != "design-notes-v2" || m.input.ta.Value() != "" {
		t.Fatalf("enter on the name changed: input %+v", m.input)
	}
	artKeys(m, "esc")
	// Changed and typed back, it is the artifact's again.
	artKeys(m, "c", "x", "backspace", "enter")
	if m.input == nil || m.input.artName != "design-notes" || m.input.ta.Value() != "# Notes\n" {
		t.Fatalf("the name typed back: input %+v", m.input)
	}
	artKeys(m, "esc")
	// The copy was cut: the reason is said, the name starts empty, and no part of the body
	// is carried over.
	settleWrite(m, c, func(c *fakeChange) { c.arts.Items[1].BodyExact = false })
	artKeys(m, "c")
	if !v.naming || v.name != "" || m.input != nil || !m.isErr || m.status != i18n.Message(i18n.Ja, review.ErrArtifactRedraftInexact) ||
		!strings.Contains(m.status, "全文を写していないので、付け直しの初めの値にできません") {
		t.Errorf("c on a cut copy: naming %v, name %q, input %v, status %q", v.naming, v.name, m.input != nil, m.status)
	}
	typeName(m, "design-notes")
	artKeys(m, "enter")
	if m.input == nil || m.input.ta.Value() != "" {
		t.Fatalf("the cut copy's name typed: input %+v", m.input)
	}
	artKeys(m, "esc")
	// A name no proposal can have starts nothing, and is not refused only at the save.
	settleWrite(m, c, func(c *fakeChange) { c.arts.Items[1].BodyExact, c.arts.Items[1].Name = true, "report (v2)" })
	artKeys(m, "c")
	if !v.naming || v.name != "" || m.input != nil {
		t.Errorf("c on a name no proposal can have: naming %v, name %q, input %v", v.naming, v.name, m.input != nil)
	}
	artKeys(m, "esc")
	settleWrite(m, c, func(c *fakeChange) { c.arts.Items[1].Name = "design-notes" })
	// Another person changed it last (it is no longer one's own): a name is asked for, and
	// its body is not carried over.
	settleWrite(m, c, func(c *fakeChange) { c.arts.Items[1].Mine, c.arts.Items[1].BodyExact = false, true })
	artKeys(m, "c")
	if !v.naming || v.name != "" || m.input != nil {
		t.Errorf("c on a row another changed: naming %v, name %q, input %v", v.naming, v.name, m.input != nil)
	}
	if len(hand.calls) != 0 {
		t.Errorf("calls = %q", hand.calls)
	}
}

// What the save would refuse is said at the name, before a body is typed: a name that folds
// to another proposal's, and an eleventh proposal, from one's own artifact too.
func TestArtifactRedraftRefusedAtTheName(t *testing.T) {
	t.Parallel()
	m, c, _ := draftFixture(t, 120, 24, i18n.Ja)
	settleWrite(m, c, func(c *fakeChange) { c.arts.Drafts[0].Name = "Design-Notes" })
	artKeys(m, "a", "j", "j", "c", "enter")
	v := m.top().(*artifactsView)
	if !v.naming || m.input != nil || m.status != i18n.Message(i18n.Ja, review.ErrArtifactDraftClash) {
		t.Errorf("a name that folds to a proposal's: naming %v, input %v, status %q", v.naming, m.input != nil, m.status)
	}
	artKeys(m, "esc")
	settleWrite(m, c, func(c *fakeChange) {
		c.arts.Drafts = nil
		for i := range review.MaxArtifactDrafts {
			c.arts.Drafts = append(c.arts.Drafts, readmodel.ArtifactDraft{Name: termsafe.TextOf("p" + string(rune('a'+i))), Type: review.ArtifactMarkdown, Body: "x\n", ProposedBy: "user:tui", CreatedAt: draftAt, UpdatedAt: draftAt})
		}
		c.countArts()
	})
	for range review.MaxArtifactDrafts + 3 {
		artKeys(m, "k")
	}
	for range review.MaxArtifactDrafts + 1 {
		artKeys(m, "j")
	}
	wantOnScreen(t, screenOf(m), "▌ #2 design-notes ")
	artKeys(m, "c", "enter")
	if !v.naming || m.input != nil || m.status != i18n.Message(i18n.Ja, review.ErrArtifactDraftMany) {
		t.Errorf("an eleventh proposal: naming %v, input %v, status %q", v.naming, m.input != nil, m.status)
	}
}

// The name is typed at the terminal's own cursor (an IME composes there, #207), and the
// end of a long name stays in sight.
func TestArtifactDraftNameCursor(t *testing.T) {
	t.Parallel()
	m, _, _ := draftFixture(t, 60, 24, i18n.Ja)
	artKeys(m, "a", "j", "c")
	if c := m.View().Cursor; c == nil {
		t.Fatal("no cursor on the name's line")
	}
	typeName(m, strings.Repeat("a", 80)+"-tail")
	s := screenOf(m)
	if !strings.Contains(s, "-tail") || m.View().Cursor == nil {
		t.Errorf("a long name's end is out of sight:\n%s", s)
	}
	for _, l := range strings.Split(s, "\n") {
		if cellWidth(l) > 60 {
			t.Errorf("a line of %d cells: %q", cellWidth(l), l)
		}
	}
}

// A proposal of more lines than the textarea keeps is not opened: saved, its end would be
// dropped without a word.
func TestArtifactDraftTooManyLinesNotEdited(t *testing.T) {
	t.Parallel()
	m, c, hand := draftFixture(t, 120, 24, i18n.Ja)
	settleWrite(m, c, func(c *fakeChange) {
		c.arts.Drafts[0].Body = termsafe.TextOf(strings.Repeat("x\n", 20000) + "the end\n")
	})
	artKeys(m, "a", "e")
	if m.input != nil || len(hand.calls) != 0 || !strings.Contains(m.status, "10,000 行を超える案は、ここでは直せません") {
		t.Errorf("e on 20,000 lines: input %v, calls %q, status %q", m.input != nil, hand.calls, m.status)
	}
	// One of as many lines as it keeps is.
	settleWrite(m, c, func(c *fakeChange) { c.arts.Drafts[0].Body = termsafe.TextOf(strings.Repeat("x\n", artInputLines-1)) })
	artKeys(m, "e")
	if m.input == nil || m.input.ta.Value() != strings.Repeat("x\n", artInputLines-1) {
		t.Errorf("e on %d lines: input %v", artInputLines-1, m.input != nil)
	}
}

// What was read for e is dropped while something else is asked or typed, and a pull request
// closed since is said before any typing.
func TestArtifactEditNotOverAnotherQuestion(t *testing.T) {
	t.Parallel()
	m, c, _ := draftFixture(t, 120, 24, i18n.Ja)
	artKeys(m, "a")
	cmd := m.editArtifactDraft("test-report")
	artKeys(m, "x") // the question of discarding is up
	if m.confirm == nil {
		t.Fatal("no question")
	}
	m.Update(cmd())
	if m.input != nil || m.confirm == nil {
		t.Errorf("over the question: input %v, confirm %v", m.input != nil, m.confirm != nil)
	}
	artKeys(m, "n", "j", "c") // the name is being typed
	m.Update(cmd())
	if v := m.top().(*artifactsView); m.input != nil || !v.naming {
		t.Errorf("over the name: input %v, naming %v", m.input != nil, v.naming)
	}
	artKeys(m, "esc", "k")
	settleWrite(m, c, func(c *fakeChange) { c.arts.CanPropose = false })
	artKeys(m, "e")
	if m.input != nil || m.status != "artifact を付けられるのは、PR が開いている自分の変更だけです" {
		t.Errorf("e on a closed pull request: input %v, status %q", m.input != nil, m.status)
	}
}

// A paste goes into the name, on one line.
func TestArtifactDraftNamePasted(t *testing.T) {
	t.Parallel()
	m, _, _ := draftFixture(t, 120, 24, i18n.Ja)
	artKeys(m, "a", "j", "c")
	m.Update(tea.PasteMsg{Content: "release notes\nand more"})
	if v := m.top().(*artifactsView); v.name != "release notes" {
		t.Errorf("name = %q", v.name)
	}
}
