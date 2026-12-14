package review

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/actor"
)

// Attacks on the rewriting of a pull request's title and body (#166, a.3〜a.4).

// A marker is never left in what CanonBody gives, whatever it was made of.
func TestCanonBodyLeavesNoMarkerAttack(t *testing.T) {
	t.Parallel()
	const tok = "AAAAAAAAAAAAAAAAAAAAAA"
	cases := []string{
		"<!-- yugao:op=" + tok + " -->",
		"<!--yugao:op=" + tok + "-->",
		"<!-- YUGAO : OP = " + tok + " -->",
		"<!--\n\tyugao\n:\nop\n=\n" + tok + "\n-->",
		// Taking the inner one out makes the outer one.
		"<!-- yugao:op=<!-- yugao:op=" + tok + " -->" + tok + " -->",
		"<!-- yug<!--yugao:op=1-->ao:op=" + tok + " -->",
		"<!-- yu<!-- yu<!-- yugao:op=1 -->gao:op=1 -->gao:op=" + tok + " -->",
		"<!<!-- yugao:op=1 -->-- yugao:op=" + tok + " -->",
		"<!-- yugao:op=" + tok + " --<!--yugao:op=x-->>",
		"a\n\n<!-- yugao:op=" + tok + " -->\n\n<!-- yugao:op=" + tok + " -->\n",
		strings.Repeat("<!-- yu", 50) + strings.Repeat("gao:op=1 -->", 50),
	}
	for _, in := range cases {
		out := CanonBody(in)
		if markerRE.MatchString(out) || exactMarkerRE.MatchString(out) {
			t.Errorf("CanonBody(%q) = %q still has a marker", in, out)
		}
		if again := CanonBody(out); again != out {
			t.Errorf("CanonBody is not stable: %q then %q", out, again)
		}
	}
	// The same through ApplyEdit, so no proposal is left with one.
	for _, in := range cases {
		e, err := ApplyEdit(nil, nil, sp(in), actor.AgentCLI, snapOf("t", "old"), editAt, safeForTest)
		if err != nil {
			continue // an empty body is refused nowhere, but a refusal also leaves no marker
		}
		if e.Body != nil && (markerRE.MatchString(*e.Body) || exactMarkerRE.MatchString(*e.Body)) {
			t.Errorf("ApplyEdit(%q) kept %q", in, *e.Body)
		}
	}
}

// A body nested deeper than the strip rounds is refused, never half cleaned.
func TestApplyEditDeepNestingRefusedAttack(t *testing.T) {
	t.Parallel()
	deep := strings.Repeat("<!-- yu", 40) + strings.Repeat("gao:op=1 -->", 40)
	if _, err := ApplyEdit(nil, nil, sp(deep), actor.AgentCLI, snapOf("t", "old"), editAt, safeForTest); !errors.Is(err, ErrEditUnsafe) {
		t.Errorf("deep nesting: %v", err)
	}
	if out := CanonBody(deep); strings.Contains(out, "<") {
		t.Errorf("left %q", out)
	}
}

// A body that is only a marker is an empty body; the body of the copy that has a marker only
// at its end is the same as its text without one.
func TestApplyEditMarkerOnlyAndSameAttack(t *testing.T) {
	t.Parallel()
	e, err := ApplyEdit(nil, nil, sp(mark), actor.AgentCLI, snapOf("t", "text\n\n"+mark), editAt, safeForTest)
	if err != nil {
		t.Fatal(err)
	}
	if e.Body == nil || *e.Body != "" {
		t.Errorf("a marker only is not an empty body: %v", e.Body)
	}
	// The same text as the copy's without its marker: it changes nothing.
	e, err = ApplyEdit(nil, nil, sp("text"), actor.AgentCLI, snapOf("t", "text\r\n\r\n"+mark+"\r\n"), editAt, safeForTest)
	if err != nil {
		t.Fatal(err)
	}
	if !e.Empty() {
		t.Errorf("the same text is a change: %+v", e)
	}
	// A forged marker in the copy (a token that is not yugao's form) is not stripped from the
	// copy's side only: the proposal and the copy are compared the same way.
	e, err = ApplyEdit(nil, nil, sp("text"), actor.AgentCLI, snapOf("t", "text<!--YUGAO:op=zz-->"), editAt, safeForTest)
	if err != nil || !e.Empty() {
		t.Errorf("compared otherwise: %+v %v", e, err)
	}
}

// Line ends and characters the screen cannot show.
func TestApplyEditTextAttack(t *testing.T) {
	t.Parallel()
	snap := snapOf("t", "old")
	// \r\n is \n; a lone \r stays and is refused by the safe check (a control character).
	e, err := ApplyEdit(nil, nil, sp("a\r\nb\r\n"), actor.AgentCLI, snap, editAt, safeForTest)
	if err != nil || e.Body == nil || *e.Body != "a\nb" {
		t.Errorf("crlf: %v %v", e.Body, err)
	}
	for name, in := range map[string]string{
		"lone CR":      "a\rb",
		"CR before LF": "a\r\r\nb",
		"RLO":          "a\u202eb",
		"escape":       "a\x1b[2Jb",
		"NUL":          "a\x00b",
	} {
		if _, err := ApplyEdit(nil, nil, sp(in), actor.AgentCLI, snap, editAt, safeForTest); !errors.Is(err, ErrEditUnsafe) {
			t.Errorf("body %s: %v", name, err)
		}
	}
	// A title with a line end is not a title.
	for _, in := range []string{"a\nb", "a\rb", "a\r\nb"} {
		if _, err := ApplyEdit(nil, sp(in), nil, actor.AgentCLI, snap, editAt, safeForTest); err == nil {
			t.Errorf("title %q taken", in)
		}
	}
	// A safe check that is nil refuses (never skipped).
	if _, err := ApplyEdit(nil, sp("x"), nil, actor.AgentCLI, snap, editAt, nil); !errors.Is(err, ErrEditUnsafe) {
		t.Errorf("nil safe: %v", err)
	}
	if _, err := ApplyEdit(nil, nil, sp("x"), actor.AgentCLI, snap, editAt, nil); !errors.Is(err, ErrEditUnsafe) {
		t.Errorf("nil safe (body): %v", err)
	}
}

// The bounds: a title of 256 characters, a body of 65,000 bytes (after the markers are
// taken out and the end trimmed).
func TestApplyEditBoundsAttack(t *testing.T) {
	t.Parallel()
	snap := snapOf("t", "old")
	for n, ok := range map[int]bool{255: true, 256: true, 257: false} {
		_, err := ApplyEdit(nil, sp(strings.Repeat("題", n)), nil, actor.AgentCLI, snap, editAt, safeForTest)
		if (err == nil) != ok {
			t.Errorf("title of %d characters: %v", n, err)
		}
	}
	for n, ok := range map[int]bool{64999: true, 65000: true, 65001: false} {
		_, err := ApplyEdit(nil, nil, sp(strings.Repeat("a", n)), actor.AgentCLI, snap, editAt, safeForTest)
		if (err == nil) != ok {
			t.Errorf("body of %d bytes: %v", n, err)
		}
	}
	// Bytes, not characters: 21,667 of 3 bytes is 65,001.
	if _, err := ApplyEdit(nil, nil, sp(strings.Repeat("あ", 21667)), actor.AgentCLI, snap, editAt, safeForTest); err == nil {
		t.Error("21,667 three-byte characters taken")
	}
	// Markers and trailing white space do not count: they are taken out first.
	big := strings.Repeat("a", 65000) + "\n\n" + mark + "  \n"
	if _, err := ApplyEdit(nil, nil, sp(big), actor.AgentCLI, snap, editAt, safeForTest); err != nil {
		t.Errorf("65,000 bytes plus a marker: %v", err)
	}
	// An empty title is refused.
	if _, err := ApplyEdit(nil, sp(""), nil, actor.AgentCLI, snap, editAt, safeForTest); err == nil {
		t.Error("an empty title taken")
	}
	// Neither field given writes a proposal that changes nothing.
	e, err := ApplyEdit(nil, nil, nil, actor.AgentCLI, snap, editAt, safeForTest)
	if err != nil || !e.Empty() {
		t.Errorf("nothing given: %+v %v", e, err)
	}
}

// An agent cannot replace or discard the user's proposal, whatever it is replacing.
func TestApplyEditUserProposalAttack(t *testing.T) {
	t.Parallel()
	snap := snapOf("t", "old")
	cur := &PREdit{ChangeID: "chg_1", Title: sp("mine"), SeenTitle: TextDigest("t"), CreatedBy: actor.UserTUI, CreatedAt: editAt, UpdatedAt: editAt}
	for _, by := range []actor.Actor{actor.AgentCLI, actor.Actor("agent:mcp:x"), actor.Actor("agent:mcp:user:tui")} {
		for _, args := range [][2]*string{{sp("theirs"), nil}, {nil, sp("body")}, {nil, nil}, {sp("t"), nil}} {
			if _, err := ApplyEdit(cur, args[0], args[1], by, snap, editAt, safeForTest); !errors.Is(err, ErrEditByUser) {
				t.Errorf("%s replaced the user's: %v", by, err)
			}
		}
		if err := cur.CheckWriter(by); !errors.Is(err, ErrEditByUser) {
			t.Errorf("CheckWriter(%s): %v", by, err)
		}
	}
	for _, by := range []actor.Actor{actor.UserTUI, actor.UserWeb} {
		if _, err := ApplyEdit(cur, sp("mine2"), nil, by, snap, editAt, safeForTest); err != nil {
			t.Errorf("%s: %v", by, err)
		}
	}
	// The user's proposal is not changed in place (the caller's value stays).
	if *cur.Title != "mine" {
		t.Error("cur changed")
	}
	// An agent's can be replaced by an agent and the other field is kept.
	curA := &PREdit{ChangeID: "chg_1", Body: sp("b"), SeenBody: TextDigest("old"), CreatedBy: actor.AgentCLI}
	e, err := ApplyEdit(curA, sp("T2"), nil, actor.Actor("agent:mcp:z"), snap, editAt, safeForTest)
	if err != nil || e.Body == nil || *e.Body != "b" || e.Title == nil || e.CreatedBy != actor.Actor("agent:mcp:z") {
		t.Errorf("%+v %v", e, err)
	}
	// Giving a field the same as the copy's drops it from the proposal.
	e, err = ApplyEdit(curA, nil, sp("old"), actor.AgentCLI, snap, editAt, safeForTest)
	if err != nil || e.Body != nil || e.SeenBody != "" || !e.Empty() {
		t.Errorf("same as the copy: %+v %v", e, err)
	}
}

// A proposal is not put on a copy not read, or on a body cut; a title may be on a cut body.
func TestApplyEditCopyStateAttack(t *testing.T) {
	t.Parallel()
	if _, err := ApplyEdit(nil, sp("x"), nil, actor.AgentCLI, PRSnapshot{ChangeID: "c", Title: "t"}, editAt, safeForTest); !errors.Is(err, ErrEditNotRead) {
		t.Errorf("not read: %v", err)
	}
	cut := snapOf("t", "b")
	cut.BodyCut = true
	if _, err := ApplyEdit(nil, nil, sp("x"), actor.AgentCLI, cut, editAt, safeForTest); !errors.Is(err, ErrEditTooLong) {
		t.Errorf("cut body: %v", err)
	}
	if _, err := ApplyEdit(nil, sp("x"), nil, actor.AgentCLI, cut, editAt, safeForTest); err != nil {
		t.Errorf("a title on a cut body: %v", err)
	}
	// The digest the proposal keeps is that of the copy (CRLF-insensitive).
	snap := snapOf("t\r\nu", "a\r\nb")
	e, err := ApplyEdit(nil, nil, sp("z"), actor.AgentCLI, snap, editAt, safeForTest)
	if err != nil || e.SeenBody != TextDigest("a\nb") || e.SeenBody != TextDigest("a\r\nb") {
		t.Errorf("seen: %+v %v", e, err)
	}
	// A zero time and a later one are kept as given.
	now := time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC)
	e, _ = ApplyEdit(nil, sp("z"), nil, actor.AgentCLI, snap, now, safeForTest)
	if !e.CreatedAt.Equal(now) || !e.UpdatedAt.Equal(now) {
		t.Errorf("times: %+v", e)
	}
}

// CopyPRText at its bounds.
func TestCopyPRTextBoundsAttack(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		n   int
		cut bool
	}{{MaxImportedBody - 1, false}, {MaxImportedBody, false}, {MaxImportedBody + 1, true}} {
		_, b, cut := CopyPRText("t", strings.Repeat("a", c.n))
		if cut != c.cut || len(b) > MaxImportedBody {
			t.Errorf("%d bytes: cut %v, kept %d", c.n, cut, len(b))
		}
	}
	// A character that straddles the limit is dropped whole; the result is valid UTF-8.
	for pad := 0; pad < 4; pad++ {
		raw := strings.Repeat("a", MaxImportedBody-pad) + "😀😀"
		_, b, cut := CopyPRText("t", raw)
		if !cut || len(b) > MaxImportedBody || strings.ToValidUTF8(b, "") != b || !strings.HasPrefix(raw, b) {
			t.Errorf("pad %d: cut %v, %d bytes", pad, cut, len(b))
		}
	}
	// CRLF shortens the text: a body of 65,537 bytes that is 65,536 after is not cut.
	raw := strings.Repeat("a", MaxImportedBody-1) + "\r\n"
	if _, b, cut := CopyPRText("t", raw); cut || len(b) != MaxImportedBody {
		t.Errorf("crlf at the limit: cut %v, %d", cut, len(b))
	}
	// Invalid UTF-8 and a lone \r are left to the next layers: valid UTF-8 out, \r kept.
	title, body, _ := CopyPRText("a\xffb\r", "x\xc3\r")
	if strings.ToValidUTF8(title, "") != title || strings.ToValidUTF8(body, "") != body || !strings.HasSuffix(title, "\r") {
		t.Errorf("%q %q", title, body)
	}
	// A title of any length is cut at MaxSnapshotTitleBytes, in whole characters.
	title, _, _ = CopyPRText(strings.Repeat("あ", 1000), "")
	if len(title) > MaxSnapshotTitleBytes || len(title)%3 != 0 {
		t.Errorf("title of %d bytes", len(title))
	}
	// An empty text is read as empty.
	if a, b, cut := CopyPRText("", ""); a != "" || b != "" || cut {
		t.Error("empty")
	}
}

// What CanonBody does on bodies made to be slow stays fast.
func TestCanonBodySpeedAttack(t *testing.T) {
	t.Parallel()
	shapes := []string{
		strings.Repeat("<!--yugao:op=", 5000),
		strings.Repeat("<!--yugao:op=1-->", 4000),
		strings.Repeat("<!-- yu", 9000) + strings.Repeat("gao:op=1 -->", 5000),
		strings.Repeat("<!--", 16000),
		strings.Repeat(" \t\r\n", 16000),
	}
	start := time.Now()
	for _, s := range shapes {
		CanonBody(s)
	}
	if d := time.Since(start); d > 5*time.Second {
		t.Errorf("took %v", d)
	}
}
