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
	m, _, _, _ := groupModel(t, "")
	p := &anyPrep{}
	m.opt.Publish, m.opt.Sync = p, anyLink{p: p}
	words := map[string]string{}
	for _, kind := range kinds {
		pv, err := m.prepareItem(context.Background(), kind, "chg_a")
		if kind == readmodel.ScreenArtifact {
			// The one kind not opened by the change's id: an artifact's confirmation is of one
			// proposal, by its name, and the screen that opens it comes with the artifacts'
			// screen (openspec/changes/pr-artifacts tasks.md 4.3, 5). Until then it is refused,
			// and its line is made of a preview all the same.
			if !errors.Is(err, app.ErrArtifactByName) || pv != nil {
				t.Fatalf("%s: made %#v, %v", kind, pv, err)
			}
			pv = readmodel.ArtifactPreview{ChangeID: "chg_a", Name: "report"}
		} else if err != nil || pv == nil || pv.ScreenKind() != kind {
			t.Fatalf("%s: made %#v, %v", kind, pv, err)
		}
		if pv.ScreenKind() != kind {
			t.Fatalf("%s: the screen is of %s", kind, pv.ScreenKind())
		}
		for _, l := range []i18n.Lang{i18n.Ja, i18n.En} {
			if got := groupGist(l, 3, pv); !strings.HasPrefix(got, "[3] ") || len(got) == len("[3] ") {
				t.Errorf("%s: the line is %q", kind, got)
			}
			w := groupKindWord(l, kind)
			if other := words[w]; w == "" || w == "?" || other != "" {
				t.Errorf("%s: the word is %q (also of %q)", kind, w, other)
			}
			words[w] = kind
		}
	}
	if w := groupKindWord(i18n.En, "ff_pr"); w != "?" {
		t.Errorf("the word of no kind is %q", w)
	}
	if got := groupGist(i18n.En, 3, nil); got != "[3]" {
		t.Errorf("the line of no screen is %q", got)
	}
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
	// artifact_pr has no confirmation screen yet (it comes with the artifacts' screen,
	// openspec/changes/pr-artifacts tasks.md 5): the table refuses to open it.
	if row := confirmKinds[readmodel.ScreenArtifact]; row.flow != nil {
		t.Fatal("artifact_pr has a flow: give it its screen in confirmScreens and drop this")
	}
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
		if !lane(m) || !m.approvalOpen(false) || m.approvingOnTop() {
			t.Errorf("%s: lane %v, open %v, approving %v", kind, lane(m), m.approvalOpen(false), m.approvingOnTop())
		}
		if v.base().busy = true; !m.approvingOnTop() {
			t.Errorf("%s: its approval running is not seen", kind)
		}
		// (a link's is waited for as a write: linkView; as is align_base's)
		if got, want := m.sendingNow(), kind != readmodel.ScreenLink && kind != readmodel.ScreenAlignBase; got != want {
			t.Errorf("%s: approving counts as sending: %v, want %v", kind, got, want)
		}
		c, ok := v.chosen()
		if kind == readmodel.ScreenAlignBase {
			// In no group: nothing of it is given to one.
			if ok || c.screen != nil {
				t.Errorf("%s: gives the group %#v, %v", kind, c, ok)
			}
			continue
		}
		if !ok || c.screen == nil || c.screen.ScreenKind() != kind || c.screen.ScreenChange() != "chg_x" {
			t.Errorf("%s: gives the group %#v, %v", kind, c, ok)
		}
	}
	ff := &ffView{busy: true}
	if m := on(ff); lane(m) || !m.approvalOpen(false) || !m.approvingOnTop() {
		t.Errorf("fast-forward: lane %v, open %v, approving %v", lane(m), m.approvalOpen(false), m.approvingOnTop())
	}
	if m := on(&groupView{}); lane(m) || m.approvalOpen(false) || !m.approvalOpen(true) {
		t.Errorf("group: lane %v, open %v, with groups %v", lane(m), m.approvalOpen(false), m.approvalOpen(true))
	}
}

// What a group is given by a screen that did not open is nothing, and by one read again (or
// that could not be) never the values it shows.
func TestConfirmChosen(t *testing.T) {
	t.Parallel()
	for name, v := range map[string]confirmScreen{
		"edit":  &editView{blocked: &app.EditBlockedError{}},
		"link":  &linkView{reasons: []string{"x"}},
		"empty": &sendAllView{},
	} {
		if c, ok := v.chosen(); ok || c.screen != nil {
			t.Errorf("%s: did not open, gives %#v, %v", name, c, ok)
		}
	}
	for name, b := range map[string]confirmBase{"stale": {stale: true}, "read": {reads: 1}, "failed": {unread: true}} {
		pub, ed := &pubView{confirmBase: b, draft: true}, &editView{confirmBase: b}
		if c, ok := pub.chosen(); !ok || c.screen != nil || c.again.keep == nil || !c.again.keep.draft {
			t.Errorf("publish, %s: gives %#v, %v", name, c, ok)
		}
		if c, ok := ed.chosen(); !ok || c.screen != nil || c.again.keep != nil {
			t.Errorf("edit, %s: gives %#v, %v", name, c, ok)
		}
	}
}

// A kind's prepare that fails gives nil, whatever its Prepare* gave with the error.
func TestConfirmKindFails(t *testing.T) {
	t.Parallel()
	failed := errors.New("cannot be made")
	k := kindOf(tGroupKindMerge, func(context.Context, *Model, string, bool) (readmodel.MergePreview, error) {
		return readmodel.MergePreview{ChangeID: "chg_x"}, failed
	}, func(i18n.Lang, readmodel.MergePreview) string { return "merge" })
	if pv, err := k.prepare(context.Background(), nil, "chg_x", false); pv != nil || !errors.Is(err, failed) {
		t.Errorf("made %#v, %v", pv, err)
	}
	if got := k.gist(i18n.En, readmodel.EditPreview{}); got != "" {
		t.Errorf("the line of another kind's screen is %q", got)
	}
}
