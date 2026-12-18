package review

import (
	"sort"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/i18n"
)

// The references outside a change (#216, openspec/changes/archive/2026-12-18-change-refs design.md 1・2 章):
// any keys, each with one value, that whoever puts them and whoever reads them (a hub)
// give meaning to. Only the form is checked, never what a value points at. Whoever wrote
// a key last is kept by kind: a key the user wrote (or cleared) is the user's, and an
// agent may not change it.

// The limits: the longest key and value, the most rows a change keeps (values and the
// keys the user cleared), the most edits one call gives.
const (
	MaxRefKeyLen   = 32
	MaxRefValueLen = 200
	MaxRefs        = 8
	MaxRefEdits    = 16
)

// Ref is one reference. Value "" is a key the user cleared (By is actor.KindUser): only
// the user may put it again.
type Ref struct {
	Key, Value string
	By         actor.Kind
}

// Refs are a change's references: in the order of their keys, at most MaxRefs, no key
// twice.
type Refs []Ref

// Get is the row of key.
func (r Refs) Get(key string) (Ref, bool) {
	for _, x := range r {
		if x.Key == key {
			return x, true
		}
	}
	return Ref{}, false
}

// Values are the rows with a value, by key; nil when there are none.
func (r Refs) Values() map[string]string {
	var out map[string]string
	for _, x := range r {
		if x.Value == "" {
			continue
		}
		if out == nil {
			out = make(map[string]string, len(r))
		}
		out[x.Key] = x.Value
	}
	return out
}

// RefOp is what an edit does to its key.
type RefOp string

const (
	// RefSet puts the value.
	RefSet RefOp = "set"
	// RefUnset takes the key away (the user's leaves the key cleared).
	RefUnset RefOp = "unset"
	// RefForget deletes the row, the user's clearing too (the user only).
	RefForget RefOp = "forget"
)

// RefEdit is one key of a call; Value is for RefSet only.
type RefEdit struct {
	Key   string
	Op    RefOp
	Value string
}

// RefsInput is one call's edits: 1 to MaxRefEdits, no key twice. Keys not in it are left
// as they are.
type RefsInput []RefEdit

var (
	// ErrBadRefKey is a key not of its form. It quotes neither the key nor the value.
	ErrBadRefKey = i18n.Errorf(tBadRefKey)
	// ErrBadRefValue is a value not of its form (or an edit that is no RefOp). It is
	// returned wrapped with the key's name (the key's form was checked), never the value.
	ErrBadRefValue = i18n.Errorf(tBadRefValue)
	// ErrRefUserSet is an agent changing or taking away a key the user put; ErrRefUserCleared
	// an agent putting a key the user cleared. They are returned wrapped with the key's name.
	ErrRefUserSet     = i18n.Errorf(tRefUserSet)
	ErrRefUserCleared = i18n.Errorf(tRefUserCleared)
	// ErrRefForget is an agent deleting a row (only the user may).
	ErrRefForget = i18n.Errorf(tRefForget)
	// ErrRefsChanged is the references changed between reading and writing them.
	ErrRefsChanged = i18n.Errorf(tRefsChanged)
	// ErrNoRefs is a call without edits.
	ErrNoRefs = i18n.Errorf(tNoRefs)
	// ErrTooManyRefs is a result of more than MaxRefs rows.
	ErrTooManyRefs = i18n.Errorf(tTooManyRefs, MaxRefs)
	// ErrTooManyRefEdits is a call of more than MaxRefEdits edits.
	ErrTooManyRefEdits = i18n.Errorf(tTooManyRefEdits, MaxRefEdits)
	// ErrDupRefKey is a call giving one key twice. It is returned wrapped with the key's name.
	ErrDupRefKey = i18n.Errorf(tDupRefKey)
)

// ValidRefKey reports whether s is a key: ^[a-z][a-z0-9_-]{0,31}$.
func ValidRefKey(s string) bool {
	if len(s) == 0 || len(s) > MaxRefKeyLen || s[0] < 'a' || s[0] > 'z' {
		return false
	}
	for i := 1; i < len(s); i++ {
		c := s[i]
		if !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '_' || c == '-') {
			return false
		}
	}
	return true
}

// ValidRefValue reports whether s is a value: ^[!-~]{1,200}$ (printable ASCII without a
// space).
func ValidRefValue(s string) bool {
	if len(s) == 0 || len(s) > MaxRefValueLen {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '!' || s[i] > '~' {
			return false
		}
	}
	return true
}

// validRef reports whether x is a row the store may keep: a key and a value of their
// forms by the user or an agent, or a key without a value by the user.
func validRef(x Ref) bool {
	if !ValidRefKey(x.Key) {
		return false
	}
	switch x.By {
	case actor.KindUser:
		return x.Value == "" || ValidRefValue(x.Value)
	case actor.KindAgent:
		return ValidRefValue(x.Value)
	}
	return false
}

// RefsOf checks the rows read from the store again (design.md 5 章: the store may be
// rewritten): a row not of its form, by a writer that is neither the user nor an agent,
// or an agent's without a value is dropped, and so is the second row of a key. The rest
// are put in the order of their keys and cut at MaxRefs. It is nil when none is left.
func RefsOf(rows []Ref) Refs {
	var out Refs
	seen := make(map[string]bool, len(rows))
	for _, x := range rows {
		if !validRef(x) || seen[x.Key] {
			continue
		}
		seen[x.Key] = true
		out = append(out, x)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Key < out[j].Key })
	if len(out) > MaxRefs {
		out = out[:MaxRefs]
	}
	return out
}

// CheckRefsInput checks in by itself (design.md 2.1・2.2 の 1): 1 to MaxRefEdits edits,
// every key and value of its form, every op known, no key twice. A key's error quotes
// nothing; the others name the key (of its form), never the value.
func CheckRefsInput(in RefsInput) error {
	switch {
	case len(in) == 0:
		return ErrNoRefs
	case len(in) > MaxRefEdits:
		return ErrTooManyRefEdits
	}
	for _, e := range in {
		if !ValidRefKey(e.Key) {
			return ErrBadRefKey
		}
	}
	seen := make(map[string]bool, len(in))
	for _, e := range in {
		if seen[e.Key] {
			return i18n.Errorf(tRefKey, ErrDupRefKey, e.Key)
		}
		seen[e.Key] = true
		switch e.Op {
		case RefSet:
			if !ValidRefValue(e.Value) {
				return i18n.Errorf(tRefKey, ErrBadRefValue, e.Key)
			}
		case RefUnset, RefForget:
		default:
			return i18n.Errorf(tRefKey, ErrBadRefValue, e.Key)
		}
	}
	return nil
}

// PlanRefs is cur after the writer of kind by gave in (design.md 2.2). The input is
// checked first (CheckRefsInput); one error refuses the whole call. The user writes what
// it touched and becomes its writer: RefUnset leaves the key cleared (a row without a
// value, made even where there was none), RefForget deletes the row. An agent may not
// change, take away nor put a key the user wrote or cleared (giving what is there is
// nothing), may not RefForget, and writes any other key as an agent; taking it away
// deletes the row. More than MaxRefs rows in the result refuses the call. The result is
// in the order of the keys; equal to cur (Equal) is nothing to write.
func PlanRefs(cur Refs, by actor.Kind, in RefsInput) (Refs, error) {
	if err := CheckRefsInput(in); err != nil {
		return cur, err
	}
	if by != actor.KindUser && by != actor.KindAgent {
		return cur, actor.ErrUnknownActor
	}
	rows := make(map[string]Ref, len(cur)+len(in))
	for _, x := range cur {
		rows[x.Key] = x
	}
	for _, e := range in {
		x, had := rows[e.Key]
		if by == actor.KindUser {
			switch e.Op {
			case RefSet:
				rows[e.Key] = Ref{Key: e.Key, Value: e.Value, By: actor.KindUser}
			case RefUnset:
				rows[e.Key] = Ref{Key: e.Key, By: actor.KindUser}
			case RefForget:
				delete(rows, e.Key)
			}
			continue
		}
		if e.Op == RefForget {
			return cur, ErrRefForget
		}
		want := ""
		if e.Op == RefSet {
			want = e.Value
		}
		if had && x.By == actor.KindUser {
			switch {
			case want == x.Value:
				continue
			case x.Value == "":
				return cur, i18n.Errorf(tRefKey, ErrRefUserCleared, e.Key)
			default:
				return cur, i18n.Errorf(tRefKey, ErrRefUserSet, e.Key)
			}
		}
		if want == "" {
			delete(rows, e.Key)
		} else {
			rows[e.Key] = Ref{Key: e.Key, Value: want, By: actor.KindAgent}
		}
	}
	if len(rows) > MaxRefs {
		return cur, ErrTooManyRefs
	}
	var next Refs
	for _, x := range rows {
		next = append(next, x)
	}
	sort.Slice(next, func(i, j int) bool { return next[i].Key < next[j].Key })
	return next, nil
}

// Equal reports whether r and o are the same rows in the same order.
func (r Refs) Equal(o Refs) bool {
	if len(r) != len(o) {
		return false
	}
	for i := range r {
		if r[i] != o[i] {
			return false
		}
	}
	return true
}
