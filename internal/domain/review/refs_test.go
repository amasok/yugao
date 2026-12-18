package review

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/i18n"
)

// change-refs (#216): the forms and the rules, design.md 1・2 章.

func TestValidRefKey(t *testing.T) {
	for _, tc := range []struct {
		s    string
		want bool
	}{
		{"prj", true},
		{"a", true},
		{"jira-key", true},
		{"desk_task", true},
		{"a0", true},
		{strings.Repeat("a", 32), true},
		{strings.Repeat("a", 33), false},
		{"", false},
		{"0a", false},
		{"_a", false},
		{"-a", false},
		{"Key", false},
		{"prJ", false},
		{"a.b", false},
		{"a b", false},
		{"a:b", false},
		{"a\x00", false},
		{"a\n", false},
		{"ａ", false},
	} {
		if got := ValidRefKey(tc.s); got != tc.want {
			t.Errorf("ValidRefKey(%q) = %v, want %v", tc.s, got, tc.want)
		}
	}
}

func TestValidRefValue(t *testing.T) {
	for _, tc := range []struct {
		s    string
		want bool
	}{
		{"prj-security", true},
		{"https://app.asana.com/0/1/2", true},
		{"https://x.example/a?b=c&d=%E3%81%82#f", true},
		{"desk:3f9a0c1d", true},
		{"!", true},
		{"~", true},
		{strings.Repeat("a", 200), true},
		{strings.Repeat("a", 201), false},
		{"", false},
		{"a b", false},
		{"a\tb", false},
		{"a\nb", false},
		{"a\x7f", false},
		{"a\x00", false},
		{"a‮b", false},
		{"a​b", false},
		{"ａ", false},
		{"あ", false},
		{"a　b", false},
	} {
		if got := ValidRefValue(tc.s); got != tc.want {
			t.Errorf("ValidRefValue(%q) = %v, want %v", tc.s, got, tc.want)
		}
	}
}

func TestRefsOfChecksAgain(t *testing.T) {
	u, a := actor.KindUser, actor.KindAgent
	var many []Ref
	for i := 19; i >= 0; i-- {
		many = append(many, Ref{Key: fmt.Sprintf("k%02d", i), Value: "v", By: a})
	}
	for _, tc := range []struct {
		name string
		in   []Ref
		want Refs
	}{
		{"none", nil, nil},
		{"sorted", []Ref{{"z", "1", a}, {"b", "2", u}}, Refs{{"b", "2", u}, {"z", "1", a}}},
		{"cleared by the user", []Ref{{"j", "", u}}, Refs{{"j", "", u}}},
		{"no value by an agent", []Ref{{"j", "", a}}, nil},
		{"writer not known", []Ref{{"j", "v", "root"}, {"k", "v", ""}, {"l", "v", "agent:cli"}}, nil},
		{"key not of its form", []Ref{{"PRJ", "v", u}, {"", "v", u}, {"a.b", "v", u}}, nil},
		{"value not of its form", []Ref{{"a", "x y", u}, {"b", strings.Repeat("v", 201), a}, {"c", "\x1b[2J", a}}, nil},
		{"the second of a key", []Ref{{"a", "1", u}, {"a", "2", a}}, Refs{{"a", "1", u}}},
	} {
		got := RefsOf(tc.in)
		if !got.Equal(tc.want) {
			t.Errorf("%s: %+v, want %+v", tc.name, got, tc.want)
		}
	}
	got := RefsOf(many)
	if len(got) != MaxRefs || got[0].Key != "k00" || got[MaxRefs-1].Key != "k07" {
		t.Errorf("20 rows: %+v", got)
	}
}

func TestRefsGetValues(t *testing.T) {
	r := Refs{{"a", "1", actor.KindAgent}, {"j", "", actor.KindUser}}
	if x, ok := r.Get("j"); !ok || x.By != actor.KindUser {
		t.Errorf("Get(j) = %+v, %v", x, ok)
	}
	if _, ok := r.Get("z"); ok {
		t.Error("Get(z)")
	}
	if v := r.Values(); len(v) != 1 || v["a"] != "1" {
		t.Errorf("Values = %v", v)
	}
	if v := (Refs{{"j", "", actor.KindUser}}).Values(); v != nil {
		t.Errorf("Values of only a cleared key = %v, want nil", v)
	}
}

func set(k, v string) RefEdit { return RefEdit{Key: k, Op: RefSet, Value: v} }
func unset(k string) RefEdit  { return RefEdit{Key: k, Op: RefUnset} }
func forget(k string) RefEdit { return RefEdit{Key: k, Op: RefForget} }

func TestPlanRefs(t *testing.T) {
	u, a := actor.KindUser, actor.KindAgent
	cur := Refs{{"asana", "https://x/1", a}, {"jira", "", u}, {"prj", "prj-sec", u}}
	for _, tc := range []struct {
		name string
		by   actor.Kind
		cur  Refs
		in   RefsInput
		want Refs
		err  error
	}{
		// The user.
		{"user sets a new key", u, cur, RefsInput{set("desk", "d1")}, Refs{{"asana", "https://x/1", a}, {"desk", "d1", u}, {"jira", "", u}, {"prj", "prj-sec", u}}, nil},
		{"user overwrites an agent's", u, cur, RefsInput{set("asana", "https://x/2")}, Refs{{"asana", "https://x/2", u}, {"jira", "", u}, {"prj", "prj-sec", u}}, nil},
		{"user puts a cleared key", u, cur, RefsInput{set("jira", "J-1")}, Refs{{"asana", "https://x/1", a}, {"jira", "J-1", u}, {"prj", "prj-sec", u}}, nil},
		{"user unsets an agent's: cleared", u, cur, RefsInput{unset("asana")}, Refs{{"asana", "", u}, {"jira", "", u}, {"prj", "prj-sec", u}}, nil},
		{"user unsets a key with no row: cleared", u, nil, RefsInput{unset("x")}, Refs{{"x", "", u}}, nil},
		{"user forgets a cleared key", u, cur, RefsInput{forget("jira")}, Refs{{"asana", "https://x/1", a}, {"prj", "prj-sec", u}}, nil},
		{"user forgets an agent's", u, cur, RefsInput{forget("asana")}, Refs{{"jira", "", u}, {"prj", "prj-sec", u}}, nil},
		{"user forgets a key with no row", u, cur, RefsInput{forget("zz")}, cur, nil},
		{"user same value", u, cur, RefsInput{set("prj", "prj-sec")}, cur, nil},
		// The agent.
		{"agent sets a new key", a, cur, RefsInput{set("desk", "d1")}, Refs{{"asana", "https://x/1", a}, {"desk", "d1", a}, {"jira", "", u}, {"prj", "prj-sec", u}}, nil},
		{"agent changes its own", a, cur, RefsInput{set("asana", "https://x/2")}, Refs{{"asana", "https://x/2", a}, {"jira", "", u}, {"prj", "prj-sec", u}}, nil},
		{"agent unsets its own: row gone", a, cur, RefsInput{unset("asana")}, Refs{{"jira", "", u}, {"prj", "prj-sec", u}}, nil},
		{"agent unsets a key with no row", a, cur, RefsInput{unset("zz")}, cur, nil},
		{"agent same value as the user's", a, cur, RefsInput{set("prj", "prj-sec")}, cur, nil},
		{"agent unsets a cleared key: nothing", a, cur, RefsInput{unset("jira")}, cur, nil},
		{"agent changes the user's", a, cur, RefsInput{set("prj", "other")}, cur, ErrRefUserSet},
		{"agent unsets the user's", a, cur, RefsInput{unset("prj")}, cur, ErrRefUserSet},
		{"agent puts a cleared key", a, cur, RefsInput{set("jira", "J-1")}, cur, ErrRefUserCleared},
		{"agent forgets", a, cur, RefsInput{forget("asana")}, cur, ErrRefForget},
		{"one refused refuses all", a, cur, RefsInput{set("desk", "d1"), set("prj", "other")}, cur, ErrRefUserSet},
		// Others.
		{"unknown writer", "root", cur, RefsInput{set("desk", "d1")}, cur, actor.ErrUnknownActor},
		{"no edits", u, cur, nil, cur, ErrNoRefs},
		{"bad key", u, cur, RefsInput{set("desk", "d1"), set("Bad", "v")}, cur, ErrBadRefKey},
		{"bad value", u, cur, RefsInput{set("desk", "d1"), set("x", "a b")}, cur, ErrBadRefValue},
		{"empty value to set", u, cur, RefsInput{set("x", "")}, cur, ErrBadRefValue},
		{"unknown op", u, cur, RefsInput{{Key: "x", Op: "drop"}}, cur, ErrBadRefValue},
		{"a key twice", u, cur, RefsInput{set("x", "1"), unset("x")}, cur, ErrDupRefKey},
	} {
		got, err := PlanRefs(tc.cur, tc.by, tc.in)
		if !errors.Is(err, tc.err) || (tc.err == nil) != (err == nil) {
			t.Errorf("%s: err %v, want %v", tc.name, err, tc.err)
			continue
		}
		if !got.Equal(tc.want) {
			t.Errorf("%s: %+v, want %+v", tc.name, got, tc.want)
		}
	}
}

func TestPlanRefsLimits(t *testing.T) {
	u, a := actor.KindUser, actor.KindAgent
	var seven Refs
	for i := range 7 {
		seven = append(seven, Ref{Key: fmt.Sprintf("k%d", i), Value: "v", By: a})
	}
	if got, err := PlanRefs(seven, a, RefsInput{set("z", "v")}); err != nil || len(got) != 8 {
		t.Errorf("8th: %d, %v", len(got), err)
	}
	eight := append(seven, Ref{Key: "k7", Value: "", By: u}) // a cleared row counts
	if _, err := PlanRefs(eight, a, RefsInput{set("z", "v")}); !errors.Is(err, ErrTooManyRefs) {
		t.Errorf("9th by an agent: %v", err)
	}
	if _, err := PlanRefs(eight, u, RefsInput{unset("z")}); !errors.Is(err, ErrTooManyRefs) {
		t.Errorf("9th cleared by the user: %v", err)
	}
	if got, err := PlanRefs(eight, u, RefsInput{forget("k7"), set("z", "v")}); err != nil || len(got) != 8 {
		t.Errorf("forget one, put one: %d, %v", len(got), err)
	}
	edits := func(n int) RefsInput {
		var in RefsInput
		for i := range n {
			in = append(in, unset(fmt.Sprintf("e%02d", i)))
		}
		return in
	}
	if _, err := PlanRefs(nil, a, edits(16)); err != nil {
		t.Errorf("16 edits: %v", err)
	}
	if _, err := PlanRefs(nil, a, edits(17)); !errors.Is(err, ErrTooManyRefEdits) {
		t.Errorf("17 edits: %v", err)
	}
}

// The errors never carry the value, and a key's form error not the key either.
func TestRefErrorsQuoteNoValue(t *testing.T) {
	u, a := actor.KindUser, actor.KindAgent
	cur := Refs{{"prj", "secret-value-1", u}, {"jira", "", u}}
	for _, tc := range []struct {
		by    actor.Kind
		in    RefsInput
		quote string // the key the error may name, "" none
	}{
		{u, RefsInput{set("BADKEY", "secret-value-2")}, ""},
		{u, RefsInput{set("okkey", "secret value-2")}, "okkey"},
		{a, RefsInput{set("prj", "secret-value-2")}, "prj"},
		{a, RefsInput{set("jira", "secret-value-2")}, "jira"},
		{u, RefsInput{set("dup", "secret-value-2"), set("dup", "secret-value-3")}, "dup"},
	} {
		_, err := PlanRefs(cur, tc.by, tc.in)
		if err == nil {
			t.Fatalf("%+v: no error", tc.in)
		}
		for _, l := range []i18n.Lang{i18n.Ja, i18n.En} {
			msg := i18n.Message(l, err)
			if strings.Contains(msg, "secret") {
				t.Errorf("%q quotes the value", msg)
			}
			if strings.Contains(msg, "BADKEY") {
				t.Errorf("%q quotes the bad key", msg)
			}
			if tc.quote != "" && !strings.Contains(msg, tc.quote) {
				t.Errorf("%q does not name %s", msg, tc.quote)
			}
		}
	}
}
