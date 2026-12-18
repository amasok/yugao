package review

import (
	"errors"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/i18n"
)

func TestValidPrj(t *testing.T) {
	for _, tc := range []struct {
		s    string
		want bool
	}{
		{"prj-security", true},
		{"web.v2", true},
		{"a", true},
		{"0_x", true},
		{strings.Repeat("a", 64), true},
		{strings.Repeat("a", 65), false},
		{"", false},
		{".a", false},
		{"-a", false},
		{"_a", false},
		{"Prj", false},
		{"prJ", false},
		{"a b", false},
		{"a\n", false},
		{"a\x00", false},
		{"https://x.example/a", false},
		{"a/b", false},
		{"a:b", false},
		{"ａ", false},
	} {
		if got := ValidPrj(tc.s); got != tc.want {
			t.Errorf("ValidPrj(%q) = %v, want %v", tc.s, got, tc.want)
		}
	}
}

func TestValidAsagao(t *testing.T) {
	for _, tc := range []struct {
		s    string
		want bool
	}{
		{"1209876543210987", true},
		{"0", true},
		{strings.Repeat("9", 20), true},
		{strings.Repeat("9", 21), false},
		{"desk:3f9a0c1d2e4b5a69", true},
		{"desk:a", true},
		{"desk:" + strings.Repeat("z", 32), true},
		{"desk:" + strings.Repeat("z", 33), false},
		{"desk:", false},
		{"desk:A", false},
		{"desk:a.b", false},
		{"desk:a-b", false},
		{"desk:a b", false},
		{"desk:a\n", false},
		{"Desk:a", false},
		{"desk", false},
		{"", false},
		{"12a", false},
		{" 12", false},
		{"12\n", false},
		{"-1", false},
		{"https://app.asana.com/0/1/2", false},
	} {
		if got := ValidAsagao(tc.s); got != tc.want {
			t.Errorf("ValidAsagao(%q) = %v, want %v", tc.s, got, tc.want)
		}
	}
}

func TestPlanRefs(t *testing.T) {
	const user, agent = actor.KindUser, actor.KindAgent
	none := Refs{}
	agentP := Refs{Prj: "p", PrjBy: agent}
	userP := Refs{Prj: "p", PrjBy: user}
	userCleared := Refs{PrjBy: user}
	both := Refs{Prj: "p", PrjBy: user, Asagao: "12", AsagaoBy: agent}
	for _, tc := range []struct {
		name string
		cur  Refs
		by   actor.Kind
		in   RefsInput
		want Refs
		err  error
	}{
		{"nothing touched", none, agent, RefsInput{}, none, ErrNoRefs},
		{"agent puts", none, agent, RefsInput{Prj: sp("p")}, agentP, nil},
		{"agent puts asagao", none, agent, RefsInput{Asagao: sp("desk:ab")}, Refs{Asagao: "desk:ab", AsagaoBy: agent}, nil},
		{"agent changes its own", agentP, agent, RefsInput{Prj: sp("q")}, Refs{Prj: "q", PrjBy: agent}, nil},
		{"agent takes its own away", agentP, agent, RefsInput{Prj: sp("")}, none, nil},
		{"agent takes away none", none, agent, RefsInput{Prj: sp("")}, none, nil},
		{"agent same as its own", agentP, agent, RefsInput{Prj: sp("p")}, agentP, nil},
		{"agent same as the user's", userP, agent, RefsInput{Prj: sp("p")}, userP, nil},
		{"agent other than the user's", userP, agent, RefsInput{Prj: sp("q")}, userP, ErrRefUserSet},
		{"agent takes the user's away", userP, agent, RefsInput{Prj: sp("")}, userP, ErrRefUserSet},
		{"agent puts the user's cleared", userCleared, agent, RefsInput{Prj: sp("p")}, userCleared, ErrRefUserCleared},
		{"agent clears the user's cleared", userCleared, agent, RefsInput{Prj: sp("")}, userCleared, nil},
		{"agent another key of the user's change", userP, agent, RefsInput{Asagao: sp("12")}, Refs{Prj: "p", PrjBy: user, Asagao: "12", AsagaoBy: agent}, nil},
		{"agent: one refused refuses both", Refs{Asagao: "12", AsagaoBy: user}, agent, RefsInput{Prj: sp("p"), Asagao: sp("13")},
			Refs{Asagao: "12", AsagaoBy: user}, ErrRefUserSet},
		{"agent: the cleared one refuses the other", Refs{AsagaoBy: user}, agent, RefsInput{Prj: sp("p"), Asagao: sp("13")},
			Refs{AsagaoBy: user}, ErrRefUserCleared},
		{"user puts", none, user, RefsInput{Prj: sp("p")}, userP, nil},
		{"user over the agent's", agentP, user, RefsInput{Prj: sp("q")}, Refs{Prj: "q", PrjBy: user}, nil},
		{"user same as the agent's", agentP, user, RefsInput{Prj: sp("p")}, userP, nil},
		{"user changes its own", userP, user, RefsInput{Prj: sp("q")}, Refs{Prj: "q", PrjBy: user}, nil},
		{"user clears", userP, user, RefsInput{Prj: sp("")}, userCleared, nil},
		{"user clears the agent's", agentP, user, RefsInput{Prj: sp("")}, userCleared, nil},
		{"user puts again after clearing", userCleared, user, RefsInput{Prj: sp("p")}, userP, nil},
		{"user leaves the other key", both, user, RefsInput{Prj: sp("q")}, Refs{Prj: "q", PrjBy: user, Asagao: "12", AsagaoBy: agent}, nil},
		{"bad prj", none, user, RefsInput{Prj: sp("P")}, none, ErrBadPrj},
		{"bad prj with a good asagao", none, agent, RefsInput{Prj: sp(strings.Repeat("a", 65)), Asagao: sp("12")}, none, ErrBadPrj},
		{"bad asagao", none, agent, RefsInput{Asagao: sp("desk:")}, none, ErrBadAsagao},
		{"bad asagao with a good prj", none, user, RefsInput{Prj: sp("p"), Asagao: sp(strings.Repeat("1", 21))}, none, ErrBadAsagao},
		{"bad value before the user's", userP, agent, RefsInput{Prj: sp("a b")}, userP, ErrBadPrj},
		{"unknown writer", none, actor.KindGitHub, RefsInput{Prj: sp("p")}, none, actor.ErrUnknownActor},
		{"nobody", none, "", RefsInput{Prj: sp("p")}, none, actor.ErrUnknownActor},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := PlanRefs(tc.cur, tc.by, tc.in)
			if !errors.Is(err, tc.err) || (tc.err == nil) != (err == nil) {
				t.Fatalf("err = %v, want %v", err, tc.err)
			}
			if got != tc.want {
				t.Errorf("= %+v, want %+v", got, tc.want)
			}
		})
	}
}

// The forms at their limits: PlanRefs takes exactly what ValidPrj and ValidAsagao take.
func TestPlanRefsForms(t *testing.T) {
	bad := []string{strings.Repeat("a", 65), ".a", "-a", "Ab", "a b", "a\nb", "https://x.example", "a‮b"}
	for _, s := range bad {
		if _, err := PlanRefs(Refs{}, actor.KindAgent, RefsInput{Prj: sp(s)}); !errors.Is(err, ErrBadPrj) {
			t.Errorf("prj %q: %v", s, err)
		}
	}
	for _, s := range []string{strings.Repeat("a", 64), "a.b_c-d"} {
		if _, err := PlanRefs(Refs{}, actor.KindAgent, RefsInput{Prj: sp(s)}); err != nil {
			t.Errorf("prj %q: %v", s, err)
		}
	}
	badA := []string{strings.Repeat("1", 21), "desk:", "desk:" + strings.Repeat("a", 33), "desk:A", "desk:a.b", "desk:a-b", "1 2", "1\n",
		"https://app.asana.com/0/1/2"}
	for _, s := range badA {
		if _, err := PlanRefs(Refs{}, actor.KindAgent, RefsInput{Asagao: sp(s)}); !errors.Is(err, ErrBadAsagao) {
			t.Errorf("asagao %q: %v", s, err)
		}
	}
	for _, s := range []string{strings.Repeat("1", 20), "desk:a", "desk:" + strings.Repeat("a", 32)} {
		if _, err := PlanRefs(Refs{}, actor.KindAgent, RefsInput{Asagao: sp(s)}); err != nil {
			t.Errorf("asagao %q: %v", s, err)
		}
	}
}

// The errors name the key, never the value.
func TestPlanRefsErrorsNameTheKeyOnly(t *testing.T) {
	_, err := PlanRefs(Refs{Prj: "secretvalue", PrjBy: actor.KindUser}, actor.KindAgent, RefsInput{Prj: sp("othervalue")})
	_, err2 := PlanRefs(Refs{AsagaoBy: actor.KindUser}, actor.KindAgent, RefsInput{Asagao: sp("4242")})
	_, err3 := PlanRefs(Refs{}, actor.KindAgent, RefsInput{Prj: sp("BADVALUE")})
	for _, l := range []i18n.Lang{i18n.Ja, i18n.En} {
		m := i18n.Message(l, err)
		if !strings.Contains(m, "prj") || strings.Contains(m, "secretvalue") || strings.Contains(m, "othervalue") {
			t.Errorf("%q", m)
		}
		if m := i18n.Message(l, err2); !strings.Contains(m, "asagao") || strings.Contains(m, "4242") {
			t.Errorf("%q", m)
		}
		if m := i18n.Message(l, err3); strings.Contains(m, "BADVALUE") {
			t.Errorf("%q", m)
		}
	}
}

func TestRefsOf(t *testing.T) {
	for _, tc := range []struct {
		name                         string
		prj, prjBy, asagao, asagaoBy string
		want                         Refs
	}{
		{"none", "", "", "", "", Refs{}},
		{"both", "p", "user", "desk:a", "agent", Refs{Prj: "p", PrjBy: actor.KindUser, Asagao: "desk:a", AsagaoBy: actor.KindAgent}},
		{"user cleared", "", "user", "", "user", Refs{PrjBy: actor.KindUser, AsagaoBy: actor.KindUser}},
		{"agent without a value is nobody's", "", "agent", "", "agent", Refs{}},
		{"65 good characters", strings.Repeat("a", 65), "agent", "", "", Refs{}},
		{"21 digits", "", "", strings.Repeat("1", 21), "agent", Refs{}},
		{"bad form, user's", "A", "user", "x", "user", Refs{PrjBy: actor.KindUser, AsagaoBy: actor.KindUser}},
		{"another writer", "p", "github", "12", "user:tui", Refs{}},
		{"value without a writer", "p", "", "12", "", Refs{}},
		{"control characters", "p\x1b[2J", "agent", "12\n", "agent", Refs{}},
	} {
		if got := RefsOf(tc.prj, tc.prjBy, tc.asagao, tc.asagaoBy); got != tc.want {
			t.Errorf("%s: %+v, want %+v", tc.name, got, tc.want)
		}
	}
}
