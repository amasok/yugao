package review

import (
	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/i18n"
)

// The references outside a change (#216, openspec/changes/change-refs design.md 1・2 章):
// prj, the project it is for, and asagao, the task (an Asana gid or asagao's local
// desk:<id>). Only the form is checked, never whether they exist. Whoever wrote a key
// last is kept by kind: a key the user wrote (or cleared) is the user's, and an agent may
// not change it.

// RefKey names a reference.
type RefKey string

const (
	RefPrj    RefKey = "prj"
	RefAsagao RefKey = "asagao"
)

// Limits of the forms: the longest prj, the most digits of a gid, the most characters
// after desk:.
const (
	MaxPrjLen    = 64
	MaxGIDDigits = 20
	MaxDeskIDLen = 32
	deskPrefix   = "desk:"
)

// Refs are a change's references. "" is none; the writer's kind is "" (nobody touched
// it), actor.KindUser or actor.KindAgent. No value with actor.KindUser is a key the user
// cleared: only the user may put it again.
type Refs struct {
	Prj, Asagao     string
	PrjBy, AsagaoBy actor.Kind
}

// RefsInput is one call's references: nil leaves the key as it is, "" takes it away.
type RefsInput struct{ Prj, Asagao *string }

var (
	// ErrBadPrj and ErrBadAsagao are a value not of the key's form. They never quote it.
	ErrBadPrj    = i18n.Errorf(tBadPrj)
	ErrBadAsagao = i18n.Errorf(tBadAsagao)
	// ErrRefUserSet is an agent changing or taking away a key the user put; ErrRefUserCleared
	// an agent putting a key the user cleared. They are returned wrapped with the key's name.
	ErrRefUserSet     = i18n.Errorf(tRefUserSet)
	ErrRefUserCleared = i18n.Errorf(tRefUserCleared)
	// ErrRefsChanged is the references changed between reading and writing them.
	ErrRefsChanged = i18n.Errorf(tRefsChanged)
	// ErrNoRefs is a call that touches neither key.
	ErrNoRefs = i18n.Errorf(tNoRefs)
)

func isLowerDigit(c byte) bool { return c >= 'a' && c <= 'z' || c >= '0' && c <= '9' }

// ValidPrj reports whether s is a prj: 1 to 64 of [a-z0-9._-], beginning with [a-z0-9].
func ValidPrj(s string) bool {
	if len(s) == 0 || len(s) > MaxPrjLen || !isLowerDigit(s[0]) {
		return false
	}
	for i := 1; i < len(s); i++ {
		if c := s[i]; !isLowerDigit(c) && c != '.' && c != '_' && c != '-' {
			return false
		}
	}
	return true
}

// ValidAsagao reports whether s is an asagao: an Asana gid of 1 to 20 digits, or desk:
// and 1 to 32 of [a-z0-9].
func ValidAsagao(s string) bool {
	if len(s) > len(deskPrefix) && s[:len(deskPrefix)] == deskPrefix {
		id := s[len(deskPrefix):]
		if len(id) > MaxDeskIDLen {
			return false
		}
		for i := 0; i < len(id); i++ {
			if !isLowerDigit(id[i]) {
				return false
			}
		}
		return true
	}
	if len(s) == 0 || len(s) > MaxGIDDigits {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

// RefsOf reads the references as the store keeps them, checking them again (design.md 5
// 章: the store may be rewritten): a value not of its form is none, a writer that is
// neither the user nor an agent is nobody (and its value none), and an agent's key
// without a value is nobody's.
func RefsOf(prj, prjBy, asagao, asagaoBy string) Refs {
	var r Refs
	r.Prj, r.PrjBy = refOf(prj, prjBy, ValidPrj)
	r.Asagao, r.AsagaoBy = refOf(asagao, asagaoBy, ValidAsagao)
	return r
}

func refOf(v, by string, valid func(string) bool) (string, actor.Kind) {
	k := actor.Kind(by)
	if k != actor.KindUser && k != actor.KindAgent {
		return "", ""
	}
	if !valid(v) {
		v = ""
	}
	if v == "" && k == actor.KindAgent {
		return "", ""
	}
	return v, k
}

// PlanRefs is cur after the writer of kind by gave in (design.md 2.2). Every value given
// is checked first; one not of its form refuses the whole call. The user writes what it
// touched and becomes its writer (taking a key away keeps the user as its writer: the
// user cleared it). An agent may not change, take away nor put a key the user wrote or
// cleared (giving the same value is nothing); any other key it writes as an agent, and
// taking it away makes it nobody's. One refused key refuses the call: nothing is written.
// The result equal to cur is nothing to write.
func PlanRefs(cur Refs, by actor.Kind, in RefsInput) (Refs, error) {
	if in.Prj == nil && in.Asagao == nil {
		return cur, ErrNoRefs
	}
	if in.Prj != nil && *in.Prj != "" && !ValidPrj(*in.Prj) {
		return cur, ErrBadPrj
	}
	if in.Asagao != nil && *in.Asagao != "" && !ValidAsagao(*in.Asagao) {
		return cur, ErrBadAsagao
	}
	if by != actor.KindUser && by != actor.KindAgent {
		return cur, actor.ErrUnknownActor
	}
	next := cur
	var err error
	if next.Prj, next.PrjBy, err = planRef(RefPrj, cur.Prj, cur.PrjBy, by, in.Prj); err != nil {
		return cur, err
	}
	if next.Asagao, next.AsagaoBy, err = planRef(RefAsagao, cur.Asagao, cur.AsagaoBy, by, in.Asagao); err != nil {
		return cur, err
	}
	return next, nil
}

func planRef(key RefKey, v string, k actor.Kind, by actor.Kind, in *string) (string, actor.Kind, error) {
	if in == nil {
		return v, k, nil
	}
	if by == actor.KindUser {
		return *in, actor.KindUser, nil
	}
	if k == actor.KindUser {
		switch {
		case *in == v:
			return v, k, nil
		case v == "":
			return v, k, i18n.Errorf(tRefKey, ErrRefUserCleared, string(key))
		default:
			return v, k, i18n.Errorf(tRefKey, ErrRefUserSet, string(key))
		}
	}
	if *in == "" {
		return "", "", nil
	}
	return *in, actor.KindAgent, nil
}
