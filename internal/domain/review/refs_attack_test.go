package review

import (
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/domain/actor"
)

// Attacks on change-refs (#216): an agent can never change what the user wrote or cleared.

// Every state a key can be in, and every input an agent can give: whatever the state, the
// agent's call either leaves the user's key as it is or is refused whole.
func TestAttackAgentNeverTouchesTheUsersKeys(t *testing.T) {
	prjs := []string{"", "p", "q"}
	asagaos := []string{"", "12", "desk:ab"}
	bys := []actor.Kind{"", actor.KindUser, actor.KindAgent}
	ins := []*string{nil, sp(""), sp("p"), sp("q"), sp("12"), sp("13"), sp("desk:ab"), sp("A"), sp("desk:")}
	for _, p := range prjs {
		for _, pb := range bys {
			for _, a := range asagaos {
				for _, ab := range bys {
					cur := Refs{Prj: p, PrjBy: pb, Asagao: a, AsagaoBy: ab}
					// RefsOf never gives these states (a value without a writer, an agent without a value).
					if cur != RefsOf(p, string(pb), a, string(ab)) {
						continue
					}
					for _, ip := range ins {
						for _, ia := range ins {
							in := RefsInput{Prj: ip, Asagao: ia}
							got, err := PlanRefs(cur, actor.KindAgent, in)
							if err != nil {
								if got != cur {
									t.Fatalf("refused but returned %+v for %+v / %v %v", got, cur, ip, ia)
								}
								continue
							}
							if cur.PrjBy == actor.KindUser && (got.Prj != cur.Prj || got.PrjBy != actor.KindUser) {
								t.Fatalf("prj of the user changed: %+v -> %+v (in %v)", cur, got, ip)
							}
							if cur.AsagaoBy == actor.KindUser && (got.Asagao != cur.Asagao || got.AsagaoBy != actor.KindUser) {
								t.Fatalf("asagao of the user changed: %+v -> %+v (in %v)", cur, got, ia)
							}
							// An untouched key is as it was.
							if ip == nil && (got.Prj != cur.Prj || got.PrjBy != cur.PrjBy) {
								t.Fatalf("untouched prj changed: %+v -> %+v", cur, got)
							}
							if ia == nil && (got.Asagao != cur.Asagao || got.AsagaoBy != cur.AsagaoBy) {
								t.Fatalf("untouched asagao changed: %+v -> %+v", cur, got)
							}
							// An agent never makes the user the writer, nor writes "agent" without a value.
							if got.PrjBy != cur.PrjBy && got.PrjBy == actor.KindUser || got.AsagaoBy != cur.AsagaoBy && got.AsagaoBy == actor.KindUser {
								t.Fatalf("agent became the user: %+v -> %+v", cur, got)
							}
							if got.Prj == "" && got.PrjBy == actor.KindAgent || got.Asagao == "" && got.AsagaoBy == actor.KindAgent {
								t.Fatalf("agent writer without a value: %+v", got)
							}
						}
					}
				}
			}
		}
	}
}

// The user's call always lands, whatever the state, and makes the user the writer.
func TestAttackUserAlwaysWins(t *testing.T) {
	for _, pb := range []actor.Kind{"", actor.KindUser, actor.KindAgent} {
		cur := Refs{Prj: "p", PrjBy: pb, Asagao: "12", AsagaoBy: pb}
		got, err := PlanRefs(cur, actor.KindUser, RefsInput{Prj: sp("q"), Asagao: sp("")})
		want := Refs{Prj: "q", PrjBy: actor.KindUser, AsagaoBy: actor.KindUser}
		if err != nil || got != want {
			t.Errorf("by %q: %+v, %v", pb, got, err)
		}
	}
}

// A value the form refuses is refused for the agent before anything about the user's key
// is looked at, and for the user too; an empty string is never "bad".
func TestAttackBadFormsAnywhere(t *testing.T) {
	bad := []string{"a\x00", "a\x00b", "\x00", " a", "a ", "ａ", "a‮b", "a\r", "A", "desk:\n", "٣", "①"}
	for _, by := range []actor.Kind{actor.KindUser, actor.KindAgent} {
		for _, s := range bad {
			if ValidPrj(s) {
				t.Errorf("ValidPrj(%q)", s)
			}
			if ValidAsagao(s) {
				t.Errorf("ValidAsagao(%q)", s)
			}
			if _, err := PlanRefs(Refs{}, by, RefsInput{Prj: sp(s)}); err == nil {
				t.Errorf("%s prj %q taken", by, s)
			}
			if _, err := PlanRefs(Refs{}, by, RefsInput{Asagao: sp(s)}); err == nil {
				t.Errorf("%s asagao %q taken", by, s)
			}
		}
	}
	if ValidPrj("") || ValidAsagao("") {
		t.Error("empty is a value")
	}
	// Digits only for a gid; desk: only lower case and digits; the longest are in.
	for _, s := range []string{"desk:" + strings.Repeat("0", 32), strings.Repeat("9", 20), "0"} {
		if !ValidAsagao(s) {
			t.Errorf("ValidAsagao(%q)", s)
		}
	}
	for _, s := range []string{"desk:desk:a", "desk::a", "desk:a:b", "DESK:a", "desk: a", "12:34"} {
		if ValidAsagao(s) {
			t.Errorf("ValidAsagao(%q)", s)
		}
	}
}

// RefsOf on rewritten values never gives the agent a user's mark, and never keeps a value
// with a writer it does not know.
func TestAttackRefsOfRewritten(t *testing.T) {
	for _, by := range []string{"", "User", "USER", " user", "user ", "user:tui", "agent:cli", "github", "unknown", "web", "user\x00"} {
		if got := RefsOf("p", by, "12", by); got != (Refs{}) {
			t.Errorf("writer %q: %+v", by, got)
		}
	}
	// A user's key with a bad value is the user's cleared key: the agent still may not put it.
	cur := RefsOf("A B", "user", "", "")
	if cur.PrjBy != actor.KindUser || cur.Prj != "" {
		t.Fatalf("%+v", cur)
	}
	if _, err := PlanRefs(cur, actor.KindAgent, RefsInput{Prj: sp("p")}); err == nil {
		t.Error("agent put a key the (rewritten) user cleared")
	}
}
