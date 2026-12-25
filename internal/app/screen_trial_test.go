package app

import (
	"context"
	crand "crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"math/rand/v2"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
)

// What screen_fields_test.go is made with: approving a screen on a store that takes nothing
// (trialStore), and changing a screen's fields one at a time (fieldTrials).

// errTrial is what an approval that went through ends with on a trialStore.
var errTrial = errors.New("the approval went through, and was rolled back")

// trialStore is a store whose every write is rolled back: an approval runs as it does,
// in its transaction, and what it put is kept in ops and drafts. So one store takes any
// number of trials.
type trialStore struct {
	Store
	change review.ChangeID
	// moved is how the store reads since the screen was made, as if something else wrote it;
	// with late, only since the approval's own reading, in its transaction.
	moved       movedRows
	late        bool
	ops, drafts string // JSON of what is there after the approval
	fingerprint string // of what was approved
}

func (s *trialStore) View(ctx context.Context, fn func(ReadTx) error) error {
	if s.late {
		return s.Store.View(ctx, fn)
	}
	err := s.Store.Update(ctx, func(tx Tx) error {
		if err := fn(movedTx{tx, s.moved}); err != nil {
			return err
		}
		return errTrial // (nothing was written)
	})
	if errors.Is(err, errTrial) {
		return nil
	}
	return err
}

func (s *trialStore) Update(ctx context.Context, fn func(Tx) error) error {
	return s.Store.Update(ctx, func(tx Tx) error {
		before, err := tx.OpsOfChange(s.change)
		if err != nil {
			return err
		}
		if err := fn(movedTx{tx, s.moved}); err != nil {
			return err
		}
		ops, err := tx.OpsOfChange(s.change)
		if err != nil {
			return err
		}
		drafts, err := tx.RepliesOfChange(s.change)
		if err != nil {
			return err
		}
		s.fingerprint, s.ops, s.drafts = readmodel.ApprovalFingerprint(ops[len(before):]), asJSON(ops), asJSON(drafts)
		// link_pr puts no operation: what it signs is the link, and it keeps the fingerprint.
		link, ok, err := tx.LinkProposal(s.change)
		if err != nil {
			return err
		}
		if ok && link.Approved() {
			c, err := tx.Change(s.change)
			if err != nil {
				return err
			}
			s.fingerprint, s.ops = link.Fingerprint, asJSON([]any{link, c.PRLinkSig, c.PRNumber, c.PRNodeID})
		}
		return errTrial
	})
}

// movedRows changes the rows read (each nil: as they are).
type movedRows struct {
	change   func(c *review.Change) // its link signed again, as of the row changed
	unsigned bool                   // the link's signature is not of the row
	meta     func(m *review.RepoMeta)
	thread   func(th *review.Thread)
	reply    func(r *review.GHReply)
	edit     func(e *review.PREdit)
	link     func(p *review.LinkProposal)
	noReply  string // the draft with this id is gone
	noEdit   bool   // the rewrite proposed is gone
	snap     func(s *review.PRSnapshot)
	op       *outbox.Op           // one more operation of the change
	newLink  *review.LinkProposal // a link proposed
}

// movedTx reads the rows as movedRows has them.
type movedTx struct {
	Tx
	moved movedRows
}

func (tx movedTx) Change(id review.ChangeID) (review.Change, error) {
	c, err := tx.Tx.Change(id)
	if err != nil || (tx.moved.change == nil && !tx.moved.unsigned) {
		return c, err
	}
	if tx.moved.change != nil {
		tx.moved.change(&c)
	}
	m, _, err := tx.RepoMeta()
	c.PRLinkSig = mac(testLinkKey, review.LinkOf(c, m).Message())
	if tx.moved.unsigned {
		c.PRLinkSig = mac(testApprovalKey, review.LinkOf(c, m).Message())
	}
	return c, err
}

func (tx movedTx) RepoMeta() (review.RepoMeta, bool, error) {
	m, ok, err := tx.Tx.RepoMeta()
	if tx.moved.meta != nil {
		tx.moved.meta(&m)
	}
	return m, ok, err
}

func (tx movedTx) Thread(id review.ThreadID) (review.Thread, error) {
	th, err := tx.Tx.Thread(id)
	if err == nil && tx.moved.thread != nil {
		tx.moved.thread(&th)
	}
	return th, err
}

func (tx movedTx) Reply(id string) (review.GHReply, bool, error) {
	r, ok, err := tx.Tx.Reply(id)
	if tx.moved.reply != nil {
		tx.moved.reply(&r)
	}
	return r, ok && id != tx.moved.noReply, err
}

func (tx movedTx) PREdit(id review.ChangeID) (review.PREdit, bool, error) {
	e, ok, err := tx.Tx.PREdit(id)
	if tx.moved.edit != nil {
		tx.moved.edit(&e)
	}
	return e, ok && !tx.moved.noEdit, err
}

func (tx movedTx) LinkProposal(id review.ChangeID) (review.LinkProposal, bool, error) {
	p, ok, err := tx.Tx.LinkProposal(id)
	if tx.moved.link != nil {
		tx.moved.link(&p)
	}
	if tx.moved.newLink != nil {
		return *tx.moved.newLink, true, err
	}
	return p, ok, err
}

func (tx movedTx) PRSnapshot(id review.ChangeID) (review.PRSnapshot, bool, error) {
	s, ok, err := tx.Tx.PRSnapshot(id)
	if tx.moved.snap != nil {
		tx.moved.snap(&s)
	}
	return s, ok, err
}

func (tx movedTx) OpsOfChange(id review.ChangeID) ([]outbox.Op, error) {
	ops, err := tx.Tx.OpsOfChange(id)
	if tx.moved.op != nil {
		o := *tx.moved.op
		o.ChangeID = string(id)
		ops = append(ops, o)
	}
	return ops, err
}

func asJSON(v any) string {
	b, err := json.MarshalIndent(v, "", " ")
	if err != nil {
		panic(err)
	}
	return string(b)
}

// trial is the outcome of approving a screen: why it is refused, or the three things an
// approval gives (design.md 2.3 (a)).
type trial struct {
	err         error
	fingerprint string
	ops         string // as signed, with the viewer
	drafts      string // with the choices of the screen written to them
}

// approving is a way to approve screens of type P, on a trialStore.
type approving[P readmodel.Screen] struct {
	d       *deps // of the use case that approves
	st      *trialStore
	approve func(ctx context.Context, pv P) error
	// digest is what the browser's challenge is bound to, which goes through or is refused
	// as the approval is (nil: not compared, link_pr's reads the store only).
	digest func(ctx context.Context, pv P) (ChallengeItem, error)
}

// tryOn is an approving of change id's screens on f's store: the time stands still, and
// the ids are the same every time, so that the operations of two trials differ only by
// what the screens differ by.
func tryOn[P readmodel.Screen](f *pubFix, p *Publish, id string, approve func(p *Publish, ctx context.Context, pv P) error) approving[P] {
	f.clock.tick = 0
	st := &trialStore{Store: testStore{f.st}, change: review.ChangeID(id)}
	p.store = st
	return approving[P]{d: &p.deps, st: st, approve: func(ctx context.Context, pv P) error { return approve(p, ctx, pv) },
		digest: func(ctx context.Context, pv P) (ChallengeItem, error) { return p.ApprovalDigests(ctx, pubUser, pv) }}
}

// end gives the store and the time back, for what is to be written.
func (a approving[P]) end(f *pubFix) {
	f.clock.tick = time.Millisecond
	a.d.store, a.d.rand = a.st.Store, crand.Reader
}

func (a approving[P]) try(t *testing.T, pv P) trial {
	t.Helper()
	ctx := context.Background()
	a.st.ops, a.st.drafts, a.st.fingerprint = "", "", ""
	a.d.rand = rand.NewChaCha8([32]byte{1})
	err := a.approve(ctx, pv)
	if err == nil {
		t.Fatal("the approval was not rolled back")
	}
	out := trial{fingerprint: a.st.fingerprint, ops: a.st.ops, drafts: a.st.drafts}
	if !errors.Is(err, errTrial) {
		out = trial{err: err}
	} else if out.fingerprint == "" {
		t.Error("the approval has no fingerprint")
	}
	if a.digest == nil || a.st.late {
		return out
	}
	a.d.rand = rand.NewChaCha8([32]byte{1})
	item, digestErr := a.digest(ctx, pv)
	switch {
	case out.err != nil:
		if digestErr == nil || digestErr.Error() != err.Error() {
			t.Errorf("the approval is refused with %v, ApprovalDigests gives %v", err, digestErr)
		}
	case digestErr != nil || item.Fingerprint != out.fingerprint:
		t.Errorf("the approval's fingerprint is %q, ApprovalDigests gives %q, %v", out.fingerprint, item.Fingerprint, digestErr)
	}
	return out
}

// refuses fails unless the screen pv, which goes through, is refused with want when the
// store's rows are moved, each case alone.
func (a approving[P]) refuses(t *testing.T, pv P, cases []movedCase) {
	t.Helper()
	if was := a.try(t, pv); was.err != nil {
		t.Fatalf("the screen itself is refused: %v", was.err)
	}
	for _, tc := range cases {
		a.st.moved = tc.rows
		if got := a.try(t, pv); got.err == nil || (tc.want != nil && !errors.Is(got.err, tc.want)) {
			t.Errorf("%s: %s, want refused (%v)", tc.name, handlingOf(trial{}, got), tc.want)
		}
	}
	a.st.moved = movedRows{}
}

// refusesNow fails unless the screen pv is refused with want.
func (a approving[P]) refusesNow(t *testing.T, pv P, want error) {
	t.Helper()
	if got := a.try(t, pv); !errors.Is(got.err, want) {
		t.Errorf("%s, want refused (%v)", handlingOf(trial{}, got), want)
	}
}

// takes fails unless the screen now goes through as pv does, the very same approved.
func (a approving[P]) takes(t *testing.T, name string, pv, now P) {
	t.Helper()
	if got := handlingOf(a.try(t, pv), a.try(t, now)); got.how != "told" {
		t.Errorf("%s: %s, want as the screen itself", name, got)
	}
}

// movedCase is a store that moved, and what the approval is refused with (nil: any).
type movedCase struct {
	name string
	rows movedRows
	want error
}

// handling is what becomes of an approval when one field of its screen is changed
// (openspec/changes/archive/2026-12-25-approval-flow design.md 2.3 (a)).
type handling struct {
	how string
	err error  // of a field that is refused
	why string // of a field that is told only
}

var (
	// checked: refused, the screen is not what would be approved.
	checked = refusedWith(ErrChanged)
	// sent: it goes through, with another fingerprint.
	sent = handling{how: "sent"}
	// kept: it goes through with the same fingerprint; what is signed, or the choice
	// written to the drafts, is another.
	kept = handling{how: "kept"}
)

// refusedWith: refused with err.
func refusedWith(err error) handling { return handling{how: "refused", err: err} }

// refusedAny: refused, with an error that is not one of the package's to name.
var refusedAny = refusedWith(nil)

// rows are the rows of names (fields' paths with spaces between), all handled as h.
func rows(h handling, names string) handlings {
	out := handlings{}
	for _, n := range strings.Fields(names) {
		out[n] = h
	}
	return out
}

// rowsOf is parts in one: a field has one row.
func rowsOf(parts ...handlings) handlings {
	out := handlings{}
	for _, p := range parts {
		for k, h := range p {
			if _, ok := out[k]; ok {
				panic("two rows of " + k)
			}
			out[k] = h
		}
	}
	return out
}

// told: it goes through and nothing of what is approved is another; why it need not be.
func told(why string) handling { return handling{how: "told", why: why} }

func (h handling) String() string {
	switch h.how {
	case "refused":
		return fmt.Sprintf("refused (%v)", h.err)
	case "told":
		return "told"
	}
	return h.how
}

// handlingOf is what became of a trial against the one of the screen as it was.
func handlingOf(was, now trial) handling {
	switch {
	case now.err != nil:
		return refusedWith(now.err)
	case now.fingerprint != was.fingerprint:
		return sent
	case now.ops != was.ops || now.drafts != was.drafts:
		return kept
	}
	return handling{how: "told"}
}

func (h handling) is(got handling) bool {
	return h.how == got.how && (h.how != "refused" || h.err == nil || errors.Is(got.err, h.err))
}

// handlings are what becomes of a screen's fields, by the field's path from the screen
// (an embedded struct's fields are the outer's):
//
//	Head            the field changed to another value; "Head=" to the empty one (when it
//	                has no row, the row of Head is for both)
//	Lines[]-        one of the slice left out; "Lines[]+" one more
//	Fix+, Fix-      a pointer that was nil set (to the zero value), and one that was not, nil
//	Lines[1].Body   the field of the second one (before the row of Lines[].Body)
//	Method:REBASE   what the test itself changes (fieldTrials.also)
type handlings map[string]handling

// fieldTrials changes each field of a screen that goes through, one at a time, and
// compares what becomes of its approval with the rows.
type fieldTrials[P readmodel.Screen] struct {
	rows handlings
	used map[string]bool // the rows read
	seen map[string]bool // the fields changed, without the slices' indexes
}

func newFieldTrials[P readmodel.Screen](rows handlings) *fieldTrials[P] {
	return &fieldTrials[P]{rows: rows, used: map[string]bool{}, seen: map[string]bool{}}
}

// on tries the screen pv: but are the rows that are not as those of the others for this
// screen, and also what is changed besides the fields one by one.
func (ft *fieldTrials[P]) on(t *testing.T, name string, a approving[P], pv P, but handlings, also map[string]func(pv *P)) {
	t.Helper()
	was := a.try(t, pv)
	if was.err != nil {
		t.Fatalf("%s: the screen itself is refused: %v", name, was.err)
	}
	usedBut := map[string]bool{}
	check := func(key, generic string, now P) {
		t.Helper()
		got := handlingOf(was, a.try(t, now))
		keys := []string{key, generic}
		if k, ok := strings.CutSuffix(key, "="); ok {
			keys = append(keys, k, strings.TrimSuffix(generic, "="))
		}
		for _, k := range keys {
			want, ok := but[k]
			if ok {
				usedBut[k] = true
			} else if want, ok = ft.rows[k]; ok {
				ft.used[k] = true
			}
			if !ok {
				continue
			}
			if want.how == "told" && want.why == "" {
				t.Errorf("%s: %s is told only, without why", name, k)
			}
			if !want.is(got) {
				t.Errorf("%s: %s is %s, want %s (the row %s)", name, key, got, want, k)
			}
			return
		}
		t.Errorf("%s: %s has no row: it is %s", name, key, got)
	}
	for _, c := range changesOf(reflect.TypeOf(pv), reflect.ValueOf(pv), "", nil) {
		now := cloneOf(reflect.ValueOf(&pv).Elem())
		c.do(now)
		generic := indexRE.ReplaceAllString(c.key, "[]")
		ft.seen[strings.TrimRight(generic, "=")] = true
		check(c.key, generic, now.Interface().(P))
	}
	names := make([]string, 0, len(also))
	for k := range also {
		names = append(names, k)
	}
	slices.Sort(names)
	for _, k := range names {
		now := cloneOf(reflect.ValueOf(&pv).Elem()).Interface().(P)
		also[k](&now)
		check(k, k, now)
	}
	for k := range but {
		if !usedBut[k] {
			t.Errorf("%s: the row %s is of no field changed", name, k)
		}
	}
}

// done fails for a field of the screen that no trial changed (one inside a slice or a
// pointer that was empty on every screen), and for a row of no field. The fields under
// elsewhere ("" none) are another test's.
func (ft *fieldTrials[P]) done(t *testing.T, elsewhere string) {
	t.Helper()
	for _, k := range fieldsOf(reflect.TypeFor[P](), "") {
		if !ft.seen[k] && (elsewhere == "" || !strings.HasPrefix(k, elsewhere+".")) {
			t.Errorf("%s was never changed: no screen tried has one", k)
		}
	}
	for k := range ft.rows {
		if !ft.used[k] {
			t.Errorf("the row %s is of no field changed", k)
		}
	}
}

// doneIn fails for a field under path that no trial changed: the test is of those.
func (ft *fieldTrials[P]) doneIn(t *testing.T, path string) {
	t.Helper()
	for _, k := range fieldsOf(reflect.TypeFor[P](), "") {
		if strings.HasPrefix(k, path+".") && !ft.seen[k] {
			t.Errorf("%s was never changed: no screen tried has one", k)
		}
	}
}

var indexRE = regexp.MustCompile(`\[\d+\]`)

// change is one change to a screen: do makes it on a clone.
type change struct {
	key string
	do  func(root reflect.Value)
}

// isStruct reports whether t is a struct whose fields are looked into.
func isStruct(t reflect.Type) bool {
	return t.Kind() == reflect.Struct && t != reflect.TypeFor[time.Time]()
}

// changesOf are the changes to v, at path, which at reaches from the root.
func changesOf(t reflect.Type, v reflect.Value, path string, at []func(reflect.Value) reflect.Value) []change {
	set := func(key string, f func(v reflect.Value)) change {
		return change{key, func(root reflect.Value) {
			for _, step := range at {
				root = step(root)
			}
			f(root)
		}}
	}
	step := func(f func(reflect.Value) reflect.Value) []func(reflect.Value) reflect.Value {
		return append(slices.Clone(at), f)
	}
	switch {
	case t == reflect.TypeFor[time.Time]():
		return []change{set(path, func(v reflect.Value) {
			v.Set(reflect.ValueOf(v.Interface().(time.Time).Add(time.Minute)))
		})}
	case t.Kind() == reflect.Struct:
		var out []change
		for i := range t.NumField() {
			out = append(out, changesOf(t.Field(i).Type, v.Field(i), fieldPath(path, t.Field(i)),
				step(func(v reflect.Value) reflect.Value { return v.Field(i) }))...)
		}
		return out
	case t.Kind() == reflect.String:
		out := []change{set(path, func(v reflect.Value) { v.SetString(v.String() + "other") })}
		if v.String() != "" {
			out = append(out, set(path+"=", func(v reflect.Value) { v.SetString("") }))
		}
		return out
	case t.Kind() == reflect.Bool:
		return []change{set(path, func(v reflect.Value) { v.SetBool(!v.Bool()) })}
	case t.Kind() == reflect.Int, t.Kind() == reflect.Int64:
		return []change{set(path, func(v reflect.Value) { v.SetInt(v.Int() + 1) })}
	case t.Kind() == reflect.Pointer:
		if v.IsNil() {
			return []change{set(path+"+", func(v reflect.Value) { v.Set(reflect.New(t.Elem())) })}
		}
		return append([]change{set(path+"-", func(v reflect.Value) { v.SetZero() })},
			changesOf(t.Elem(), v.Elem(), path, step(reflect.Value.Elem))...)
	case t.Kind() == reflect.Slice:
		out := []change{set(path+"[]+", func(v reflect.Value) {
			more := reflect.New(t.Elem()).Elem()
			if v.Len() > 0 { // the last one twice
				more.Set(cloneOf(v.Index(v.Len() - 1)))
			}
			v.Set(reflect.Append(v, more))
		})}
		for i := range v.Len() {
			one := fmt.Sprintf("%s[%d]", path, i)
			out = append(out, set(one+"-", func(v reflect.Value) {
				v.Set(reflect.AppendSlice(v.Slice(0, i), v.Slice(i+1, v.Len())))
			}))
			out = append(out, changesOf(t.Elem(), v.Index(i), one, step(func(v reflect.Value) reflect.Value { return v.Index(i) }))...)
		}
		return out
	}
	panic(fmt.Sprintf("%s is a %s: say how it is changed", path, t))
}

// fieldsOf are the paths of the fields of t, those in its slices and pointers too, as
// changesOf writes them (without "+", "-" and "=": those of a slice of values are its own).
// A type within itself (a layer's screen in the screen of several) is not looked into again;
// in are the types path is in.
func fieldsOf(t reflect.Type, path string, in ...reflect.Type) []string {
	switch {
	case t.Kind() == reflect.Pointer:
		return fieldsOf(t.Elem(), path, in...)
	case t.Kind() == reflect.Slice:
		return fieldsOf(t.Elem(), path+"[]", in...)
	case !isStruct(t):
		return []string{path}
	case slices.Contains(in, t):
		return nil
	}
	var out []string
	in = append(slices.Clone(in), t)
	for i := range t.NumField() {
		out = append(out, fieldsOf(t.Field(i).Type, fieldPath(path, t.Field(i)), in...)...)
	}
	return out
}

func fieldPath(path string, f reflect.StructField) string {
	switch {
	case !f.IsExported():
		panic(path + ": " + f.Name + " cannot be changed from here")
	case f.Anonymous:
		return path
	case path == "":
		return f.Name
	}
	return path + "." + f.Name
}

// cloneOf is a copy of v that shares nothing with it.
func cloneOf(v reflect.Value) reflect.Value {
	out := reflect.New(v.Type()).Elem()
	out.Set(v)
	switch {
	case isStruct(v.Type()):
		for i := range v.NumField() {
			out.Field(i).Set(cloneOf(v.Field(i)))
		}
	case v.Kind() == reflect.Pointer && !v.IsNil():
		out.Set(reflect.New(v.Type().Elem()))
		out.Elem().Set(cloneOf(v.Elem()))
	case v.Kind() == reflect.Slice && !v.IsNil():
		out.Set(reflect.MakeSlice(v.Type(), v.Len(), v.Len()))
		for i := range v.Len() {
			out.Index(i).Set(cloneOf(v.Index(i)))
		}
	}
	return out
}

// approver is an Approve* of the user in the TUI, its answer dropped.
func approver[P, R any](fn func(p *Publish, ctx context.Context, by actor.Actor, pv P) (R, error)) func(p *Publish, ctx context.Context, pv P) error {
	return func(p *Publish, ctx context.Context, pv P) error {
		_, err := fn(p, ctx, pubUser, pv)
		return err
	}
}
