package tui

import (
	"context"
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"maps"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
)

// readmodelScreens are the kinds (the constants Screen*) and the types of the screens (the
// receivers of isScreen) readmodel's source has.
func readmodelScreens(t *testing.T) (kinds, types []string) {
	t.Helper()
	files, err := filepath.Glob("../readmodel/*.go")
	if err != nil || len(files) == 0 {
		t.Fatalf("no source of readmodel: %v", err)
	}
	for _, name := range files {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(token.NewFileSet(), name, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, d := range f.Decls {
			switch d := d.(type) {
			case *ast.FuncDecl:
				if d.Name.Name == "isScreen" && d.Recv != nil {
					types = append(types, d.Recv.List[0].Type.(*ast.Ident).Name)
				}
			case *ast.GenDecl:
				if d.Tok != token.CONST {
					continue
				}
				for _, s := range d.Specs {
					vs := s.(*ast.ValueSpec)
					for i, n := range vs.Names {
						if !strings.HasPrefix(n.Name, "Screen") {
							continue
						}
						if i >= len(vs.Values) {
							t.Fatalf("%s has no value of its own", n.Name)
						}
						lit, ok := vs.Values[i].(*ast.BasicLit)
						if !ok || lit.Kind != token.STRING {
							t.Fatalf("%s is no string written out", n.Name)
						}
						v, err := strconv.Unquote(lit.Value)
						if err != nil {
							t.Fatal(err)
						}
						kinds = append(kinds, v)
					}
				}
			}
		}
	}
	slices.Sort(kinds)
	return kinds, types
}

// Every kind of screen readmodel has is in the table, with its word, its screen and its
// line: one added there and forgotten here is found.
func TestConfirmKindsOfEveryScreen(t *testing.T) {
	t.Parallel()
	kinds, types := readmodelScreens(t)
	if got := slices.Sorted(maps.Keys(confirmKinds)); !slices.Equal(got, kinds) {
		t.Fatalf("the table has %q, readmodel %q", got, kinds)
	}
	if len(types) != len(kinds) {
		t.Errorf("%d types of screens (%q) for %d kinds", len(types), types, len(kinds))
	}
	m := &Model{}
	p := &anyPrep{}
	m.opt.Publish, m.opt.Sync = p, anyLink{p: p}
	words := map[string]string{}
	for _, kind := range kinds {
		pv, err := confirmKinds[kind].prepare(context.Background(), m, "chg_a", false)
		if kind == readmodel.ScreenArtifact {
			// The one kind not opened by the change's id: a row of what to send. This entry
			// refuses it.
			if !errors.Is(err, app.ErrArtifactByName) || pv != nil {
				t.Fatalf("%s: made %#v, %v", kind, pv, err)
			}
		} else if err != nil || pv == nil || pv.ScreenKind() != kind {
			t.Fatalf("%s: made %#v, %v", kind, pv, err)
		}
		for _, l := range []i18n.Lang{i18n.Ja, i18n.En} {
			w := kindWord(l, kind)
			if other := words[w]; w == "" || w == "?" || other != "" {
				t.Errorf("%s: the word is %q (also of %q)", kind, w, other)
			}
			words[w] = kind
		}
	}
	if w := kindWord(i18n.En, "ff_pr"); w != "?" {
		t.Errorf("the word of no kind is %q", w)
	}
}

// anyLink is anyPrep's link_pr.
type anyLink struct {
	noAutoLink
	p *anyPrep
}

func (s anyLink) PrepareLink(_ context.Context, _ actor.Actor, id string) (readmodel.LinkPreview, error) {
	return readmodel.LinkPreview{ChangeID: id}, s.p.err
}

// confirmScreens is a screen of every kind of chg_x, by the kind.
func confirmScreens() map[string]confirmScreen {
	pub, ed, ms, lv := &pubView{}, &editView{}, &mergeView{}, &linkView{}
	pub.pv.ChangeID, ed.pv.ChangeID, ms.pv.ChangeID, lv.pv.ChangeID = "chg_x", "chg_x", "chg_x", "chg_x"
	return map[string]confirmScreen{
		readmodel.ScreenAlignBase: &alignView{pv: readmodel.AlignBasePreview{ChangeID: "chg_x"}},
		readmodel.ScreenPublish:   pub,
		readmodel.ScreenEdit:      ed,
		readmodel.ScreenMerge:     ms,
		readmodel.ScreenLink:      lv,
		readmodel.ScreenReview:    &sendAllView{rev: &readmodel.ReviewPreview{ChangeID: "chg_x"}},
		readmodel.ScreenRespond:   &sendAllView{resp: &readmodel.RespondPreview{ChangeID: "chg_x"}},
	}
}

// Every kind has its screen, and every one is taken for a confirmation screen where the
// kinds are not told apart: the lane in its title, the wait of what comes from outside, and
// the keys that move once it approves. The fast-forward's is all but the first.
func TestConfirmScreensShare(t *testing.T) {
	t.Parallel()
	kinds, _ := readmodelScreens(t)
	// (An artifact is a row of what to send: it has no screen of its own, #419.)
	kinds = slices.DeleteFunc(kinds, func(k string) bool { return k == readmodel.ScreenArtifact })
	screens := confirmScreens()
	if got := slices.Sorted(maps.Keys(screens)); !slices.Equal(got, kinds) {
		t.Fatalf("screens of %q, readmodel has %q", got, kinds)
	}
	on := func(v view) *Model {
		m := &Model{ov: &readmodel.Overview{}, stack: []view{&overviewView{}, v}}
		m.ov.Lane = "prj-a"
		return m
	}
	lane := func(m *Model) bool { return strings.Contains(m.laneTitle(m.top(), "T"), "prj-a") }
	for kind, v := range screens {
		if change, k := v.screenOf(); change != "chg_x" || k != kind {
			t.Errorf("%s: is %s of %s", kind, k, change)
		}
		m := on(v)
		if !lane(m) || !m.approvalOpen() || m.approvingOnTop() {
			t.Errorf("%s: lane %v, open %v, approving %v", kind, lane(m), m.approvalOpen(), m.approvingOnTop())
		}
		if v.base().busy = true; !m.approvingOnTop() {
			t.Errorf("%s: its approval running is not seen", kind)
		}
		// (a link's is waited for as a write: linkView; as is align_base's)
		if got, want := m.sendingNow(), kind != readmodel.ScreenLink && kind != readmodel.ScreenAlignBase; got != want {
			t.Errorf("%s: approving counts as sending: %v, want %v", kind, got, want)
		}
	}
	ff := &ffView{busy: true}
	if m := on(ff); lane(m) || !m.approvalOpen() || !m.approvingOnTop() {
		t.Errorf("fast-forward: lane %v, open %v, approving %v", lane(m), m.approvalOpen(), m.approvingOnTop())
	}
	// What to send is one too, but says the lane only of one pull request.
	one := newSendView("chg_x")
	if m := on(one); !lane(m) || !m.approvalOpen() {
		t.Errorf("what to send: lane %v, open %v", lane(m), m.approvalOpen())
	}
	one.parts = append(one.parts, &sendPart{change: "chg_y"})
	if m := on(one); lane(m) || !m.approvalOpen() {
		t.Errorf("what to send to two: lane %v, open %v", lane(m), m.approvalOpen())
	}
}

// A kind's prepare that fails gives nil, whatever its Prepare* gave with the error.
func TestConfirmKindFails(t *testing.T) {
	t.Parallel()
	failed := errors.New("cannot be made")
	k := kindOf(tKindMerge, func(context.Context, *Model, string, bool) (readmodel.MergePreview, error) {
		return readmodel.MergePreview{ChangeID: "chg_x"}, failed
	})
	if pv, err := k.prepare(context.Background(), nil, "chg_x", false); pv != nil || !errors.Is(err, failed) {
		t.Errorf("made %#v, %v", pv, err)
	}
}
