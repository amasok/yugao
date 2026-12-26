package app

import (
	"context"
	"database/sql"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/store"
	"github.com/amasok/yugao/internal/termsafe"
)

// An agent's proposal of the stack (openspec/changes/archive/2026-12-26-stack-add-one design-agent.md 2 章), on
// the real store: feat/y on feat/x, neither with a pull request.

func (f *stackFix) proposeStack(id review.ChangeID, choice string, title *string) error {
	_, err := f.review.ProposeStack(context.Background(), pubAgent, "", string(id), ProposeStackInput{Choice: choice, Title: title})
	return err
}

// proposed is change id's proposal as the agents read it ("" for none), the same wherever
// it is read.
func (f *stackFix) proposed(t *testing.T, id review.ChangeID) string {
	t.Helper()
	ctx := context.Background()
	d, err := f.query.Detail(ctx, pubAgent, string(id))
	if err != nil {
		t.Fatal(err)
	}
	r, err := f.query.Describe(ctx, pubAgent, string(id))
	if err != nil {
		t.Fatal(err)
	}
	ov, err := f.query.Overview(ctx, pubUser, string(id))
	if err != nil {
		t.Fatal(err)
	}
	say := func(p *readmodel.ProposedStack) string {
		if p == nil {
			return ""
		}
		return p.Choice + " " + p.Base.String() + " " + p.By.String() + " " + p.At.String()
	}
	got := say(d.ProposedStack)
	if say(r.ProposedStack) != got || say(ov.StackAsk) != got {
		t.Errorf("read as %q, %q and %q", got, say(r.ProposedStack), say(ov.StackAsk))
	}
	if d.ProposedStack == nil {
		return ""
	}
	return d.ProposedStack.Choice + " on " + d.ProposedStack.Base.String()
}

// A group's item is bound to the proposal it was made with: another one, or none, is another
// content; the same one put again is not, and one taken away leaves the digest without any.
func TestStackProposalInGroupDigest(t *testing.T) {
	t.Parallel()
	f := newStackFix(t)
	digest := func() string {
		t.Helper()
		var d string
		if err := (testStore{f.st}).View(context.Background(), func(tx ReadTx) error {
			c, err := tx.Change(f.y.ID)
			if err != nil {
				return err
			}
			d, err = GroupDigest(context.Background(), tx, digestHead(strings.Repeat("b", 40)), c, readmodel.ScreenPublish)
			return err
		}); err != nil {
			t.Fatal(err)
		}
		return d
	}
	first := digest()
	seen := map[string]string{first: "none put"}
	for _, c := range []string{review.StackAdd, review.StackNew, review.StackNone} {
		var last string
		for range 2 {
			if err := f.proposeStack(f.y.ID, c, nil); err != nil {
				t.Fatal(err)
			}
			d := digest()
			if last != "" && d != last {
				t.Errorf("%s put again is another content", c)
			}
			last = d
		}
		if was, ok := seen[last]; ok {
			t.Errorf("%s has the digest of %s", c, was)
		}
		seen[last] = c
	}
	if err := f.proposeStack(f.y.ID, review.StackClear, nil); err != nil {
		t.Fatal(err)
	}
	if digest() != first {
		t.Error("taken away, the digest is not the one before")
	}
}

func TestProposeStack(t *testing.T) {
	t.Parallel()
	f := newStackFix(t)
	if got := f.proposed(t, f.y.ID); got != "" {
		t.Errorf("at first %q", got)
	}
	for _, c := range []string{review.StackAdd, review.StackNew, review.StackNone} {
		before := f.change(t, f.y.ID)
		if err := f.proposeStack(f.y.ID, c, nil); err != nil {
			t.Fatalf("%s: %v", c, err)
		}
		if got := f.proposed(t, f.y.ID); got != c+" on feat/x" {
			t.Errorf("%s: read as %q", c, got)
		}
		after := f.change(t, f.y.ID)
		if !after.UpdatedAt.After(before.UpdatedAt) {
			t.Errorf("%s: the change's time stays", c)
		}
		if after.UpdatedAt = before.UpdatedAt; !reflect.DeepEqual(after, before) {
			t.Errorf("%s: the change is %+v, was %+v", c, after, before)
		}
	}
	// None is said of a change on the trunk too; a stack is not.
	if err := f.proposeStack(f.c.ID, review.StackNone, nil); err != nil || f.proposed(t, f.c.ID) != "none on main" {
		t.Errorf("none on the trunk: %v, %q", err, f.proposed(t, f.c.ID))
	}
	for range 2 {
		if err := f.proposeStack(f.y.ID, review.StackClear, nil); err != nil || f.proposed(t, f.y.ID) != "" {
			t.Errorf("clear: %v, %q", err, f.proposed(t, f.y.ID))
		}
	}
	if err := f.proposeStack(f.y.ID, review.StackAdd, nil); err != nil {
		t.Fatal(err)
	}
	// The title alone leaves it.
	title := "べつの題"
	if _, err := f.review.UpdateDescription(context.Background(), pubAgent, "", string(f.y.ID), &title, nil); err != nil {
		t.Fatal(err)
	}
	if got := f.proposed(t, f.y.ID); got != "add on feat/x" {
		t.Errorf("after the title %q", got)
	}
	var in *InputError
	if _, err := f.review.UpdateDescription(context.Background(), pubAgent, "", string(f.y.ID), nil, nil); !errors.As(err, &in) {
		t.Errorf("nothing given: %v", err)
	}
}

// What is refused writes nothing: neither the proposal, nor the title given with it.
func TestProposeStackRefused(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		choice string
		set    func(t *testing.T, f *stackFix) (id review.ChangeID) // (nil: feat/y)
		title  string                                               // ("": the new title)
		want   error
	}{
		"a number":          {choice: "#364", want: review.ErrStackChoice},
		"empty":             {want: review.ErrStackChoice},
		"a long one":        {choice: strings.Repeat("add", 1<<20), want: review.ErrStackChoice},
		"a title too long":  {choice: review.StackNone, title: strings.Repeat("あ", 257), want: errAny},
		"add on the trunk":  {choice: review.StackAdd, set: func(_ *testing.T, f *stackFix) review.ChangeID { return f.c.ID }, want: review.ErrStackNoUnder},
		"new on the trunk":  {choice: review.StackNew, set: func(_ *testing.T, f *stackFix) review.ChangeID { return f.c.ID }, want: review.ErrStackNoUnder},
		"the below, closed": {choice: review.StackAdd, set: onY(func(t *testing.T, f *stackFix) { t.Helper(); f.closeOne(t, f.c.ID) }), want: review.ErrStackNoUnder},
		"closed":            {choice: review.StackNone, set: onY(func(t *testing.T, f *stackFix) { t.Helper(); f.closeOne(t, f.y.ID) }), want: review.ErrChangeClosed},
		"a pull request": {choice: review.StackAdd, set: onY(func(t *testing.T, f *stackFix) {
			t.Helper()
			f.link(t, f.y.ID)
		}), want: review.ErrStackPublished},
		"taken away with a pull request": {choice: review.StackClear, set: onY(func(t *testing.T, f *stackFix) {
			t.Helper()
			f.link(t, f.y.ID)
		}), want: review.ErrStackPublished},
		"theirs":      {choice: review.StackAdd, set: onY(func(t *testing.T, f *stackFix) { t.Helper(); f.theirs(t, f.y.ID) }), want: review.ErrTheirs},
		"over theirs": {choice: review.StackAdd, set: onY(func(t *testing.T, f *stackFix) { t.Helper(); f.theirs(t, f.c.ID) }), want: review.ErrStackNoUnder},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newStackFix(t)
			id := f.y.ID
			if tc.set != nil {
				id = tc.set(t, f)
			}
			title := "一緒に書く題"
			if tc.title != "" {
				title = tc.title
			}
			for _, with := range []*string{nil, &title} {
				if with == nil && tc.title != "" {
					continue
				}
				before := f.change(t, id)
				err := f.proposeStack(id, tc.choice, with)
				if err == nil || tc.want != errAny && !errors.Is(err, tc.want) {
					t.Errorf("err = %v, want %v", err, tc.want)
				}
				if err != nil && len(err.Error()) > 1000 {
					t.Errorf("the refusal has the value: %d bytes", len(err.Error()))
				}
				if got := f.change(t, id); !reflect.DeepEqual(got, before) {
					t.Errorf("written: %+v, was %+v", got, before)
				}
				if n := f.rows(t, "stack_proposals"); n != 0 {
					t.Errorf("%d proposals", n)
				}
			}
		})
	}
}

var errAny = errors.New("any")

// onY is set, and then feat/y's change.
func onY(set func(t *testing.T, f *stackFix)) func(*testing.T, *stackFix) review.ChangeID {
	return func(t *testing.T, f *stackFix) review.ChangeID {
		t.Helper()
		set(t, f)
		return f.y.ID
	}
}

func (f *stackFix) closeOne(t *testing.T, id review.ChangeID) {
	t.Helper()
	if err := f.review.Close(context.Background(), pubUser, string(id)); err != nil {
		t.Fatal(err)
	}
}

func (f *stackFix) link(t *testing.T, id review.ChangeID) {
	t.Helper()
	if err := f.st.Update(context.Background(), func(tx *store.Tx) error {
		return tx.SetPublished(review.PRCreated{ChangeID: id, Number: 7, NodeID: "PR_7", URL: "https://github.com/octo/hello/pull/7"}, f.clock.Now())
	}); err != nil {
		t.Fatal(err)
	}
}

// raw is the store's file, opened past the store.
func (f *stackFix) raw(t *testing.T) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite", "file:"+f.st.Path()+"?_pragma=busy_timeout(5000)")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return db
}

func (f *stackFix) theirs(t *testing.T, id review.ChangeID) {
	t.Helper()
	if _, err := f.raw(t).Exec(`UPDATE changes SET role = 'theirs' WHERE id = ?`, id); err != nil {
		t.Fatal(err)
	}
}

func (f *stackFix) rows(t *testing.T, table string) (n int) {
	t.Helper()
	if err := f.raw(t).QueryRow(`SELECT count(*) FROM ` + table).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// While a thread about the title or the body is not resolved the texts stay the user's
// question's: the proposal of the stack alone is taken, and with a text neither is.
func TestProposeStackWhileTalked(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newStackFix(t)
	ov, err := f.query.Overview(ctx, pubUser, string(f.y.ID))
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := f.review.StartThread(ctx, pubUser, CommentInput{Change: string(f.y.ID), Body: "この題は?", About: review.PartTitle, Base: ov.TextBase}); err != nil {
		t.Fatal(err)
	}
	title := "べつの題"
	before := f.change(t, f.y.ID)
	if err := f.proposeStack(f.y.ID, review.StackNew, &title); !errors.Is(err, ErrDescribeTalked) {
		t.Errorf("with a title: %v", err)
	}
	if got := f.change(t, f.y.ID); !reflect.DeepEqual(got, before) || f.proposed(t, f.y.ID) != "" {
		t.Errorf("written: %+v, %q", got, f.proposed(t, f.y.ID))
	}
	if _, err := f.review.UpdateDescription(ctx, pubAgent, "", string(f.y.ID), &title, nil); !errors.Is(err, ErrDescribeTalked) {
		t.Errorf("the title alone: %v", err)
	}
	if err := f.proposeStack(f.y.ID, review.StackNew, nil); err != nil || f.proposed(t, f.y.ID) != "new on feat/x" {
		t.Errorf("the stack alone: %v, %q", err, f.proposed(t, f.y.ID))
	}
	if err := f.proposeStack(f.y.ID, review.StackClear, nil); err != nil || f.proposed(t, f.y.ID) != "" {
		t.Errorf("cleared: %v", err)
	}
}

// Whether a proposal fits is of what the screen read (design-agent.md 3 章, the table).
func TestStackAskOn(t *testing.T) {
	t.Parallel()
	can := func(addTo, with int) readmodel.PublishStack {
		st := readmodel.PublishStack{CanStack: true, AddTo: addTo}
		for i := range with {
			st.With = append(st.With, readmodel.PublishWith{Number: 360 + i})
		}
		return st
	}
	cannot := readmodel.PublishStack{Why: "足せないわけ"}
	for name, tc := range map[string]struct {
		ask  stackAsk
		st   readmodel.PublishStack
		why  string
		used bool
	}{
		"there is none":          {st: can(9, 1)},
		"add on the top":         {ask: stackAsk{choice: "add"}, st: can(9, 1), used: true},
		"add on none":            {ask: stackAsk{choice: "add"}, st: can(0, 1), why: "#360 は stack に入っていません"},
		"add over one in none":   {ask: stackAsk{choice: "add"}, st: can(9, 2), why: "#361 は stack に入っていません"},
		"add, but it cannot be":  {ask: stackAsk{choice: "add"}, st: cannot, why: "足せないわけ"},
		"new on none":            {ask: stackAsk{choice: "new"}, st: can(0, 1), used: true},
		"new over two in none":   {ask: stackAsk{choice: "new"}, st: can(0, 2), used: true},
		"new on the top":         {ask: stackAsk{choice: "new"}, st: can(9, 1), why: "#360 はもう stack に入っています"},
		"new over one in none":   {ask: stackAsk{choice: "new"}, st: can(9, 2), why: "#360 はもう stack に入っています"},
		"new, but it cannot be":  {ask: stackAsk{choice: "new"}, st: cannot, why: "足せないわけ"},
		"none":                   {ask: stackAsk{choice: "none"}, st: can(9, 1), used: true},
		"none, and it cannot be": {ask: stackAsk{choice: "none"}, st: cannot, used: true},
		"none, at another place": {ask: stackAsk{choice: "none", moved: "動いた"}, st: can(9, 1), why: "動いた"},
		"add, at another place":  {ask: stackAsk{choice: "add", moved: "動いた"}, st: can(9, 1), why: "動いた"},
		"moved before it cannot": {ask: stackAsk{choice: "new", moved: "動いた"}, st: cannot, why: "動いた"},
	} {
		got := tc.ask.on(tc.st)
		if got.Used() != tc.used || got.Why != termsafe.TextOf(tc.why) || got.Choice != tc.ask.choice || got.Kept {
			t.Errorf("%s: %+v", name, got)
		}
	}
}
