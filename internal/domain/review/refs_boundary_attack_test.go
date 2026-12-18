package review

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/i18n"
)

// change-refs (#216) attack tests: the limits of PlanRefs and what its errors say.

// 16 edits are the most, and one error anywhere among them (first, middle, last) refuses
// the call: the result is cur, the same rows.
func TestAttackPlanRefsOneErrorRefusesAll(t *testing.T) {
	cur := Refs{{"keep", "v", actor.KindUser}, {"mine", "v", actor.KindAgent}}
	good := func(n int) RefsInput {
		var in RefsInput
		for i := range n {
			in = append(in, set(fmt.Sprintf("g%02d", i), "v"))
		}
		return in
	}
	bads := map[string]RefEdit{
		"bad key":     set("Bad", "v"),
		"empty key":   set("", "v"),
		"key 33":      set(strings.Repeat("k", 33), "v"),
		"value 201":   set("bad", strings.Repeat("v", 201)),
		"empty value": set("bad", ""),
		"ESC":         set("bad", "a\x1b[2J"),
		"U+202E":      set("bad", "a‮b"),
		"NUL":         set("bad", "a\x00b"),
		"space":       set("bad", "a b"),
		"newline":     set("bad", "a\n"),
		"DEL":         set("bad", "a\x7f"),
		"non-ASCII":   set("bad", "é"),
		"unknown op":  {Key: "bad", Op: "x"},
		"empty op":    {Key: "bad"},
		"dup of g00":  set("g00", "w"),
	}
	for name, bad := range bads {
		for _, pos := range []int{0, 7, 14} { // 15 good edits plus the bad one: 16
			in := good(15)
			in = append(in[:pos], append(RefsInput{bad}, in[pos:]...)...)
			for _, by := range []actor.Kind{actor.KindUser, actor.KindAgent} {
				got, err := PlanRefs(cur, by, in)
				if err == nil || !got.Equal(cur) {
					t.Errorf("%s at %d by %s: %+v %v", name, pos, by, got, err)
				}
			}
		}
	}
	// 16 good ones are the most, 17 are refused; 16 new rows are more than 8 rows.
	if _, err := PlanRefs(nil, actor.KindUser, append(good(15), unset("e1"))); !errors.Is(err, ErrTooManyRefs) {
		t.Errorf("16 edits of 16 rows: %v", err)
	}
	if _, err := PlanRefs(nil, actor.KindUser, good(17)); !errors.Is(err, ErrTooManyRefEdits) {
		t.Errorf("17 edits: %v", err)
	}
	// 16 edits that leave 8 rows: 8 put, 8 taken away.
	var in RefsInput
	for i := range 8 {
		in = append(in, set(fmt.Sprintf("n%d", i), "v"), unset(fmt.Sprintf("z%d", i)))
	}
	if got, err := PlanRefs(nil, actor.KindAgent, in); err != nil || len(got) != 8 {
		t.Errorf("16 edits to 8 rows: %d %v", len(got), err)
	}
}

// The row limit counts the rows after the call: 8 are fine, 9 refuse everything, taking
// one away in the same call makes room, and a user's clearing takes a place.
func TestAttackPlanRefsEightNine(t *testing.T) {
	rows := func(n int, by actor.Kind, v string) Refs {
		var r Refs
		for i := range n {
			r = append(r, Ref{Key: fmt.Sprintf("r%d", i), Value: v, By: by})
		}
		return r
	}
	u, a := actor.KindUser, actor.KindAgent
	for _, tc := range []struct {
		name string
		cur  Refs
		by   actor.Kind
		in   RefsInput
		n    int // 0: refused
	}{
		{"7 + 1 new", rows(7, a, "v"), a, RefsInput{set("z", "v")}, 8},
		{"8 + 1 new", rows(8, a, "v"), a, RefsInput{set("z", "v")}, 0},
		{"8 + the same key", rows(8, a, "v"), a, RefsInput{set("r0", "w")}, 8},
		{"8 + 1 new, 1 taken (agent)", rows(8, a, "v"), a, RefsInput{set("z", "v"), unset("r0")}, 8},
		{"8 + 1 new, the user's one cleared stays", rows(8, u, ""), u, RefsInput{set("z", "v")}, 0},
		{"8 cleared + a forget and a put", rows(8, u, ""), u, RefsInput{forget("r0"), set("z", "v")}, 8},
		{"8 + 1 cleared by the user (a key with no row)", rows(8, a, "v"), u, RefsInput{unset("z")}, 0},
		{"8 + 1 cleared by the agent: no row is made", rows(8, a, "v"), a, RefsInput{unset("z")}, 8},
		{"9 stored (rewritten) + nothing", rows(9, a, "v"), u, RefsInput{set("r0", "w")}, 0},
	} {
		got, err := PlanRefs(tc.cur, tc.by, tc.in)
		switch {
		case tc.n == 0 && (!errors.Is(err, ErrTooManyRefs) || !got.Equal(tc.cur)):
			t.Errorf("%s: %d rows, %v", tc.name, len(got), err)
		case tc.n > 0 && (err != nil || len(got) != tc.n):
			t.Errorf("%s: %d rows, %v", tc.name, len(got), err)
		}
	}
}

// PlanRefs never changes the rows it was given.
func TestAttackPlanRefsKeepsCur(t *testing.T) {
	cur := Refs{{"a", "1", actor.KindAgent}, {"b", "2", actor.KindUser}, {"c", "", actor.KindUser}}
	keep := append(Refs{}, cur...)
	for _, by := range []actor.Kind{actor.KindUser, actor.KindAgent} {
		_, _ = PlanRefs(cur, by, RefsInput{set("a", "9"), unset("b"), forget("c"), set("d", "4")})
		_, _ = PlanRefs(cur, by, RefsInput{set("a", "9"), unset("a")})
		if !cur.Equal(keep) {
			t.Fatalf("cur moved by %s: %+v", by, cur)
		}
	}
}

// Another user's row and the agent: the agent giving the user's own value is nothing, the
// user's cleared key by "unset" is nothing, but a set is refused; the user forgetting makes
// the key the agent's to put.
func TestAttackPlanRefsUserForgetOpensTheKey(t *testing.T) {
	u, a := actor.KindUser, actor.KindAgent
	cur := Refs{{"jira", "", u}, {"prj", "p", u}}
	after, err := PlanRefs(cur, u, RefsInput{forget("jira"), forget("prj")})
	if err != nil || len(after) != 0 {
		t.Fatalf("forget: %+v %v", after, err)
	}
	got, err := PlanRefs(after, a, RefsInput{set("jira", "J-1"), set("prj", "q")})
	if err != nil || !got.Equal(Refs{{"jira", "J-1", a}, {"prj", "q", a}}) {
		t.Errorf("agent after forget: %+v %v", got, err)
	}
	// The agent's own row taken over by the user is the user's from then on.
	mine := Refs{{"x", "1", a}}
	got, _ = PlanRefs(mine, u, RefsInput{set("x", "1")})
	if !got.Equal(Refs{{"x", "1", u}}) {
		t.Errorf("same value by the user: %+v", got)
	}
	if _, err := PlanRefs(got, a, RefsInput{set("x", "2")}); !errors.Is(err, ErrRefUserSet) {
		t.Errorf("agent after the takeover: %v", err)
	}
}

// No error of the plan carries a value or a bad key, in either language; the keys it
// names are of the form.
func TestAttackRefErrorsQuoteNothingHidden(t *testing.T) {
	u, a := actor.KindUser, actor.KindAgent
	cur := Refs{{"prj", "stored-secret-1", u}, {"jira", "", u}, {"mine", "agent-secret-2", a}}
	longVal := "LONGSECRET" + strings.Repeat("v", 200)
	for _, tc := range []struct {
		by RefsInput
		k  actor.Kind
	}{
		{RefsInput{set("PRJ-SECRETKEY", "v")}, u},
		{RefsInput{set("good", longVal)}, u},
		{RefsInput{set("good", "has space SECRETV")}, u},
		{RefsInput{set("good", "esc\x1b[2JSECRETV")}, u},
		{RefsInput{set("prj", "new-secret-3")}, a},
		{RefsInput{unset("prj")}, a},
		{RefsInput{set("jira", "new-secret-3")}, a},
		{RefsInput{forget("mine")}, a},
		{RefsInput{set("a", "new-secret-3"), set("a", "new-secret-4")}, u},
		{RefsInput{{Key: "good", Op: "SECRETOP", Value: "new-secret-3"}}, u},
		{nil, u},
		{RefsInput{set("good", "v")}, "root"},
	} {
		_, err := PlanRefs(cur, tc.k, tc.by)
		if err == nil {
			t.Fatalf("%+v: no error", tc.by)
		}
		for _, l := range []i18n.Lang{i18n.Ja, i18n.En} {
			msg := i18n.Message(l, err)
			for _, bad := range []string{"secret", "SECRET", "LONG", "\x1b", "new-", "stored-", "agent-secret"} {
				if strings.Contains(msg, bad) {
					t.Errorf("%+v: %q quotes %q", tc.by, msg, bad)
				}
			}
		}
	}
	// A too long key or a lookalike key is not quoted either.
	for _, k := range []string{strings.Repeat("k", 40) + "KEYSECRET", "KEYSECRET", "ｋeysecret", "a\x1b[2Jkeysecret"} {
		err := CheckRefsInput(RefsInput{set(k, "v")})
		if !errors.Is(err, ErrBadRefKey) {
			t.Errorf("%q: %v", k, err)
			continue
		}
		for _, l := range []i18n.Lang{i18n.Ja, i18n.En} {
			if m := i18n.Message(l, err); strings.Contains(strings.ToLower(m), "keysecret") {
				t.Errorf("%q quotes the key", m)
			}
		}
	}
}

// RefsOf: more than 8 good rows are cut after sorting, the first row of a key stays, and
// a bad row before it does not hide it.
func TestAttackRefsOfCutsAndDedupes(t *testing.T) {
	var rows []Ref
	for i := 12; i >= 0; i-- {
		rows = append(rows, Ref{Key: fmt.Sprintf("k%02d", i), Value: "v", By: actor.KindAgent})
	}
	rows = append([]Ref{{Key: "k00", Value: "bad value", By: actor.KindAgent}}, rows...)
	rows = append(rows, Ref{Key: "k01", Value: "second", By: actor.KindUser})
	got := RefsOf(rows)
	if len(got) != MaxRefs || got[0].Key != "k00" || got[0].Value != "v" || got[7].Key != "k07" {
		t.Errorf("RefsOf = %+v", got)
	}
	if got[1].Value != "v" || got[1].By != actor.KindAgent {
		t.Errorf("the first row of a key stays: %+v", got[1])
	}
	if RefsOf([]Ref{{Key: "a", By: actor.KindAgent}}) != nil {
		t.Error("an agent's row without a value is kept")
	}
}

// The forms at the edges: a newline at the end (a regexp's $ would let it by), full width
// letters, 32 and 200 characters.
func TestAttackFormEdges(t *testing.T) {
	for k, want := range map[string]bool{
		"a": true, strings.Repeat("a", 32): true, strings.Repeat("a", 33): false,
		"a\n": false, "\na": false, "ａ": false, "a b": false, "a/b": false, "a:b": false, "a9_-": true, "A": false,
	} {
		if ValidRefKey(k) != want {
			t.Errorf("key %q: %v", k, !want)
		}
	}
	for v, want := range map[string]bool{
		"!": true, "~": true, strings.Repeat("~", 200): true, strings.Repeat("~", 201): false,
		"a\n": false, "a ": false, " a": false, "\x7f": false, "\x80": false, "é": false, "a​b": false, "a\x00": false,
	} {
		if ValidRefValue(v) != want {
			t.Errorf("value %q: %v", v, !want)
		}
	}
}
