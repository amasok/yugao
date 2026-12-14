package review

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/actor"
)

// safeForTest stands for termsafe.Safe (the domain does not import it): no control
// character but \n and \t, no U+202E.
func safeForTest(s string) bool {
	for _, r := range s {
		if (r < 0x20 && r != '\n' && r != '\t') || r == 0x7f || r == 0x202e {
			return false
		}
	}
	return true
}

const mark = "<!-- yugao:op=AAAAAAAAAAAAAAAAAAAAAA -->"

var editAt = time.Date(2026, 12, 15, 1, 2, 3, 0, time.UTC)

func snapOf(title, body string) PRSnapshot {
	return PRSnapshot{ChangeID: "chg_1", Title: title, Body: body, TextRead: true}
}

func sp(s string) *string { return &s }

func TestNormalizeNLAndTextDigest(t *testing.T) {
	if got := NormalizeNL("a\r\nb\rc\r\n"); got != "a\nb\rc\n" {
		t.Errorf("NormalizeNL = %q", got)
	}
	if TextDigest("a\r\nb") != TextDigest("a\nb") || TextDigest("a") == TextDigest("b") || len(TextDigest("")) != 64 {
		t.Error("TextDigest")
	}
}

func TestCanonBody(t *testing.T) {
	for in, want := range map[string]string{
		"本文\n\n" + mark + "\n":      "本文",
		"本文  \n\t":                  "本文",
		"<!-- YUGAO : op = x -->本文": "本文",
		"a" + mark + "b" + mark:     "ab",
		"":                          "",
		// Taking one out does not make another.
		"<!<!-- yugao:op=x -->-- yugao:op=AAAAAAAAAAAAAAAAAAAAAA -->z": "z",
		"<!-- yugao:op=<!-- yugao:op=x -->x -->y":                      "x -->y",
	} {
		if got := CanonBody(in); got != want {
			t.Errorf("CanonBody(%q) = %q, want %q", in, got, want)
		}
		if got := CanonBody(CanonBody(in)); got != CanonBody(in) {
			t.Errorf("CanonBody is not stable on %q", in)
		}
	}
}

// Markers nested to cost a round each are taken out a bounded number of times: the body
// is then not read as canonical (a proposal of it is refused), and nothing in what is
// left reads as a marker; it does not take long.
func TestCanonBodyBoundsNestedMarkers(t *testing.T) {
	nested := "<!-- yugao:op=x -->"
	for len(nested) < MaxDescriptionBytes-64 {
		nested = "<!" + nested + "-- yugao:op=x -->"
	}
	start := time.Now()
	s, ok := CanonBodyOK(nested)
	if d := time.Since(start); d > time.Second {
		t.Errorf("took %v", d)
	}
	if ok || strings.Contains(s, "<") || markerRE.MatchString(s) {
		t.Errorf("ok %v, %q…", ok, s[:min(len(s), 80)])
	}
	if _, err := ApplyEdit(nil, nil, &nested, actor.AgentCLI, snapOf("題", "前"), editAt, safeForTest); !errors.Is(err, ErrEditUnsafe) {
		t.Errorf("ApplyEdit of nested markers: %v", err)
	}
	// A few levels come out whole.
	if s, ok := CanonBodyOK("<!<!-- yugao:op=x -->-- yugao:op=y -->本文"); !ok || s != "本文" {
		t.Errorf("two levels: %q %v", s, ok)
	}
}

func TestCopyPRText(t *testing.T) {
	title, body, cut := CopyPRText("  題\r\n ", "a\r\nb\rc  ")
	if title != "  題\n " || body != "a\nb\rc  " || cut {
		t.Errorf("not as GitHub's: %q %q %v", title, body, cut)
	}
	// Cut at MaxImportedBody, at the start of a character.
	long := strings.Repeat("a", MaxImportedBody-1) + "あ"
	_, body, cut = CopyPRText("t", long)
	if !cut || body != strings.Repeat("a", MaxImportedBody-1) {
		t.Errorf("cut %v, %d bytes", cut, len(body))
	}
	_, body, cut = CopyPRText("t", strings.Repeat("a", MaxImportedBody))
	if cut || len(body) != MaxImportedBody {
		t.Errorf("exactly the most: cut %v", cut)
	}
	// \r\n counted after NormalizeNL.
	_, _, cut = CopyPRText("t", strings.Repeat("\r\n", MaxImportedBody/2+1))
	if cut {
		t.Error("cut before NormalizeNL")
	}
	title, _, _ = CopyPRText(strings.Repeat("題", 1000), "")
	if len(title) > MaxSnapshotTitleBytes {
		t.Errorf("title of %d bytes", len(title))
	}
	if title, _, _ := CopyPRText("a\xffb", ""); title != "a�b" {
		t.Errorf("not UTF-8: %q", title)
	}
}

func TestCheckEditable(t *testing.T) {
	for _, tc := range []struct {
		c    Change
		want error
	}{
		{Change{Role: RoleMine, State: StatePublished}, nil},
		{Change{Role: RoleMine, State: StateOpen}, ErrNotPublished},
		{Change{Role: RoleMine, State: StateClosed}, ErrChangeClosed},
		{Change{Role: RoleTheirs, State: StateOpen}, ErrTheirs},
		{Change{Role: RoleTheirs, State: StateClosed}, ErrTheirs},
	} {
		if err := tc.c.CheckEditable(); !errors.Is(err, tc.want) || (tc.want == nil) != (err == nil) {
			t.Errorf("%s %s: %v, want %v", tc.c.Role, tc.c.State, err, tc.want)
		}
	}
}

// ApplyEdit replaces the fields given only, with the digest of the copy they were made on.
func TestApplyEditReplacesTheFieldsGiven(t *testing.T) {
	snap := snapOf("題", "本文\r\nです\n\n"+mark)
	e, err := ApplyEdit(nil, nil, sp("本文\nです\n\n- 足した"), actor.AgentCLI, snap, editAt, safeForTest)
	if err != nil {
		t.Fatal(err)
	}
	if e.Title != nil || e.SeenTitle != "" || e.Body == nil || *e.Body != "本文\nです\n\n- 足した" ||
		e.SeenBody != TextDigest(snap.Body) || e.CreatedBy != actor.AgentCLI || !e.CreatedAt.Equal(editAt) || e.ChangeID != "chg_1" {
		t.Fatalf("first: %+v", e)
	}
	// The title now: the body is kept as it was, with its seen.
	later := editAt.Add(time.Minute)
	snap2 := snapOf("題", "変わった本文")
	e2, err := ApplyEdit(&e, sp("新しい題"), nil, actor.AgentMCP("x"), snap2, later, safeForTest)
	if err != nil {
		t.Fatal(err)
	}
	if e2.Body == nil || *e2.Body != *e.Body || e2.SeenBody != e.SeenBody || e2.Title == nil || *e2.Title != "新しい題" ||
		e2.SeenTitle != TextDigest("題") || e2.CreatedBy != actor.AgentMCP("x") || !e2.CreatedAt.Equal(editAt) || !e2.UpdatedAt.Equal(later) {
		t.Errorf("second: %+v", e2)
	}
	// A field the same as the copy's is nil (it changes nothing); with the markers and the
	// white space at the end, and \r\n.
	e3, err := ApplyEdit(&e2, sp("題"), sp("変わった本文  \n"+mark), actor.UserTUI, snap2, later, safeForTest)
	if err != nil {
		t.Fatal(err)
	}
	if !e3.Empty() || e3.SeenTitle != "" || e3.SeenBody != "" {
		t.Errorf("the same as the copy: %+v", e3)
	}
}

// A marker of the proposal is not kept (the after's are GitHub's, WithInherited).
func TestApplyEditTakesTheMarkersOut(t *testing.T) {
	e, err := ApplyEdit(nil, nil, sp("偽の印\n<!-- yugao:op=BBBBBBBBBBBBBBBBBBBBBB -->\n<!--yugao:op=zz-->"), actor.AgentCLI,
		snapOf("題", "前"), editAt, safeForTest)
	if err != nil || e.Body == nil || *e.Body != "偽の印" {
		t.Fatalf("%v %+v", err, e)
	}
}

// The user's proposal is neither replaced nor discarded by an agent; the user's replaces
// an agent's.
func TestApplyEditUserProposalIsTheUsers(t *testing.T) {
	snap := snapOf("題", "前")
	user := PREdit{ChangeID: "chg_1", Body: sp("ユーザーの"), SeenBody: TextDigest("前"), CreatedBy: actor.UserTUI}
	for _, by := range []actor.Actor{actor.AgentCLI, actor.AgentMCP("x"), "nobody"} {
		if _, err := ApplyEdit(&user, nil, sp("エージェントの"), by, snap, editAt, safeForTest); !errors.Is(err, ErrEditByUser) {
			t.Errorf("%s: %v", by, err)
		}
		if err := user.CheckWriter(by); !errors.Is(err, ErrEditByUser) {
			t.Errorf("CheckWriter %s: %v", by, err)
		}
	}
	if _, err := ApplyEdit(&user, nil, sp("web の"), actor.UserWeb, snap, editAt, safeForTest); err != nil {
		t.Errorf("user:web: %v", err)
	}
	agent := PREdit{ChangeID: "chg_1", Body: sp("エージェントの"), SeenBody: TextDigest("前"), CreatedBy: actor.AgentCLI}
	e, err := ApplyEdit(&agent, nil, sp("ユーザーの"), actor.UserTUI, snap, editAt, safeForTest)
	if err != nil || e.CreatedBy != actor.UserTUI {
		t.Errorf("the user over an agent's: %v %+v", err, e)
	}
	if err := (*PREdit)(nil).CheckWriter(actor.AgentCLI); err != nil {
		t.Errorf("no proposal: %v", err)
	}
}

func TestApplyEditRefuses(t *testing.T) {
	snap := snapOf("題", "前")
	for name, tc := range map[string]struct {
		title, body *string
		snap        PRSnapshot
		want        error
	}{
		"not read":           {nil, sp("b"), PRSnapshot{ChangeID: "chg_1"}, ErrEditNotRead},
		"title not read":     {sp("t"), nil, PRSnapshot{ChangeID: "chg_1"}, ErrEditNotRead},
		"body cut":           {nil, sp("b"), PRSnapshot{ChangeID: "chg_1", TextRead: true, BodyCut: true}, ErrEditTooLong},
		"bidi in the body":   {nil, sp("a‮b"), snap, ErrEditUnsafe},
		"escape in the body": {nil, sp("a\x1b[31mb"), snap, ErrEditUnsafe},
		"lone \\r":           {nil, sp("a\rb"), snap, ErrEditUnsafe},
		"bidi in the title":  {sp("a‮b"), nil, snap, ErrEditUnsafe},
		"empty title":        {sp("  "), nil, snap, ErrTitle},
		"title of 257":       {sp(strings.Repeat("題", 257)), nil, snap, ErrTitle},
		"newline in title":   {sp("a\nb"), nil, snap, ErrTitle},
		"body too long":      {nil, sp(strings.Repeat("a", MaxDescriptionBytes+1)), snap, ErrDescription},
		"body not UTF-8":     {nil, sp("a\xffb"), snap, ErrDescriptionUTF8},
	} {
		if _, err := ApplyEdit(nil, tc.title, tc.body, actor.AgentCLI, tc.snap, editAt, safeForTest); !errors.Is(err, tc.want) {
			t.Errorf("%s: %v, want %v", name, err, tc.want)
		}
	}
	// A title on a cut body is taken (only a body needs the whole).
	if _, err := ApplyEdit(nil, sp("t"), nil, actor.AgentCLI, PRSnapshot{TextRead: true, BodyCut: true}, editAt, safeForTest); err != nil {
		t.Errorf("title on a cut body: %v", err)
	}
	// Without a check of safety nothing is taken.
	if _, err := ApplyEdit(nil, sp("t"), nil, actor.AgentCLI, snap, editAt, nil); !errors.Is(err, ErrEditUnsafe) {
		t.Errorf("nil safe: %v", err)
	}
	// Of 65,000 bytes after the markers are taken out: taken.
	if _, err := ApplyEdit(nil, nil, sp(strings.Repeat("a", MaxDescriptionBytes)+"\n"+mark), actor.AgentCLI, snap, editAt, safeForTest); err != nil {
		t.Errorf("65,000 bytes and a marker: %v", err)
	}
	// \r\n is not refused.
	if e, err := ApplyEdit(nil, nil, sp("a\r\nb"), actor.AgentCLI, snap, editAt, safeForTest); err != nil || *e.Body != "a\nb" {
		t.Errorf("CRLF: %v", err)
	}
}
