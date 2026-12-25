package outbox

import (
	"bytes"
	"fmt"
	"reflect"
	"slices"
	"testing"
	"time"
)

// What a Verified holds is its own (#338): nothing that the caller of Verify, or whoever Op
// gave the operation to, writes through a payload changes what was checked. The pointers and
// slices are found by reflection in an operation with every field set, so a payload added to
// Op, or a slice or pointer to a payload, and forgotten in clone fails here.
func TestCloneSharesNothing(t *testing.T) {
	t.Parallel()
	o := filled(t, Op{}).(Op)
	c := &checker{sig: o.Signature}
	v, err := Verify(o, c)
	if err != nil {
		t.Fatal(err)
	}
	for name, pair := range map[string][2]Op{
		"clone and its operation":           {o, o.clone()},
		"the verified and Verify's caller":  {o, *v.op},
		"the verified and what Op gave":     {*v.op, v.Op()},
		"two operations Op gave one by one": {v.Op(), v.Op()},
	} {
		for _, path := range shared(t, pair[0], pair[1]) {
			t.Errorf("%s share %s: copy it in clone", name, path)
		}
		if !reflect.DeepEqual(pair[0], pair[1]) {
			t.Errorf("%s differ:\n%+v\n%+v", name, pair[0], pair[1])
		}
	}
	if got := v.Op(); !bytes.Equal(SignedMessage(got), SignedMessage(o)) {
		t.Error("the signed message of what Op gives is another one")
	}
}

// nil stays nil and empty stays empty: a payload's JSON is what it was.
func TestCloneKeepsNilAndEmpty(t *testing.T) {
	t.Parallel()
	for name, o := range map[string]Op{
		"no payload":     {ID: "op-1"},
		"nil in them":    {Respond: &RespondPayload{}, Merge: &MergePayload{}, Request: &RequestPayload{}, Review: &ReviewPayload{}},
		"nil in cleanup": {Merge: &MergePayload{Cleanup: &MergeCleanup{}}},
		"nil in a tree":  {Merge: &MergePayload{Cleanup: &MergeCleanup{Fix: &CleanupTree{}, Worktree: &CleanupTree{}}}},
		"empty": {Respond: &RespondPayload{Reviewers: []Reviewer{}, Teams: []TeamReviewer{}, FixCommits: []string{}},
			Request: &RequestPayload{Users: []Reviewer{}, Teams: []TeamReviewer{}}, Review: &ReviewPayload{Lines: []ReviewLine{}}},
	} {
		if got := o.clone(); !reflect.DeepEqual(got, o) {
			t.Errorf("%s: clone = %+v, want %+v", name, got, o)
		}
	}
}

// TestSharedFinds checks the check: a copy of the operation alone shares every payload, and
// one of its payloads too shares what is in them.
func TestSharedFinds(t *testing.T) {
	t.Parallel()
	o := filled(t, Op{}).(Op)
	var payloads []string
	typ := reflect.TypeFor[Op]()
	for i := range typ.NumField() {
		if f := typ.Field(i); f.Type.Kind() == reflect.Pointer || f.Type.Kind() == reflect.Slice {
			payloads = append(payloads, "Op."+f.Name)
		}
	}
	if got := shared(t, o, o); len(payloads) < 7 || !slices.Equal(got, payloads) {
		t.Errorf("a shallow copy shares %q, want %q", got, payloads)
	}
	half := o.clone()
	half.Respond.Teams = o.Respond.Teams
	half.Review.Line = o.Review.Line
	half.Merge.Cleanup.Fix.Ignored = o.Merge.Cleanup.Fix.Ignored
	want := []string{"Op.Respond.Teams", "Op.Merge.Cleanup.Fix.Ignored", "Op.Review.Line"}
	if got := shared(t, o, half); !slices.Equal(got, want) {
		t.Errorf("shared = %q, want %q", got, want)
	}
}

// shared are the paths of the pointers and slices that a and b, both with every field set,
// have the same of. What is under a shared one is not looked at.
func shared(t *testing.T, a, b Op) []string {
	t.Helper()
	var out []string
	var walk func(a, b reflect.Value, path string)
	walk = func(a, b reflect.Value, path string) {
		switch a.Kind() {
		case reflect.String, reflect.Bool, reflect.Int, reflect.Int64:
		case reflect.Pointer:
			switch {
			case a.IsNil() || b.IsNil():
				t.Errorf("%s: nil: it is not looked into", path)
			case a.Pointer() == b.Pointer():
				out = append(out, path)
			default:
				walk(a.Elem(), b.Elem(), path)
			}
		case reflect.Slice:
			switch {
			case a.Len() == 0 || a.Len() != b.Len():
				t.Errorf("%s: %d and %d long: it is not looked into", path, a.Len(), b.Len())
			case a.Pointer() == b.Pointer():
				out = append(out, path)
			default:
				for i := range a.Len() {
					walk(a.Index(i), b.Index(i), fmt.Sprintf("%s[%d]", path, i))
				}
			}
		case reflect.Struct:
			if a.Type() == reflect.TypeFor[time.Time]() {
				return // a value: its location is never written
			}
			for i := range a.NumField() {
				walk(a.Field(i), b.Field(i), path+"."+a.Type().Field(i).Name)
			}
		default:
			t.Errorf("%s: a field of kind %s: teach shared, and clone, to look into it", path, a.Kind())
		}
	}
	walk(reflect.ValueOf(a), reflect.ValueOf(b), "Op")
	return out
}
