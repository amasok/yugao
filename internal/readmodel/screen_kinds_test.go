package readmodel

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/domain/review"
)

// The kinds the outputs may say are those of the screens (openspec/changes/archive/2026-12-25-approval-flow
// design.md 2.2). The app's tables are checked against the same list in internal/app
// (approval_kinds_test.go).
func TestScreenKindsAreEveryKind(t *testing.T) {
	t.Parallel()
	if !slices.Equal(screenKinds, review.GroupKinds) {
		t.Errorf("version 2's kinds are %v, a group's %v", screenKinds, review.GroupKinds)
	}
	// Version 1 never gets another kind.
	if want := []string{"publish_pr", "respond_pr", "merge_pr", "review_pr"}; !slices.Equal(approvalKinds, want) {
		t.Errorf("version 1's kinds are %v, want %v", approvalKinds, want)
	}
	var kinds, types []string
	for _, s := range []Screen{PublishPreview{}, RespondPreview{}, MergePreview{}, ReviewPreview{}, EditPreview{}, LinkPreview{}} {
		kinds = append(kinds, s.ScreenKind())
		types = append(types, reflect.TypeOf(s).Name())
	}
	if !slices.Equal(kinds, screenKinds) {
		t.Errorf("the screens are of %v, the list is %v", kinds, screenKinds)
	}
	// artifact_pr waits in no group either (#387): a screen of version 3 only, which a
	// version before it never gets.
	kinds, types = append(kinds, ArtifactPreview{}.ScreenKind()), append(types, "ArtifactPreview")
	if !slices.Equal(kinds, listedKinds) || slices.Contains(review.GroupKinds, ScreenArtifact) {
		t.Errorf("version 3's kinds are %v, the list is %v", kinds, listedKinds)
	}
	if !slices.Equal(kindsAt(3), listedKinds) || !slices.Equal(kindsAt(2), screenKinds) || !slices.Equal(kindsAt(1), approvalKinds) ||
		slices.Contains(kindsAt(2), ScreenArtifact) || slices.Contains(opsAt(2), "put_artifact") || slices.Contains(opsAt(1), "put_artifact") ||
		!slices.Contains(opsAt(3), "put_artifact") {
		t.Errorf("the versions' kinds are %v, %v, %v", kindsAt(1), kindsAt(2), kindsAt(3))
	}
	// align_base waits in no group (#367): a screen, of no version of approval show.
	kinds, types = append(kinds, AlignBasePreview{}.ScreenKind()), append(types, "AlignBasePreview")
	if !slices.Equal(kinds, everyScreenKind) || slices.Contains(review.GroupKinds, ScreenAlignBase) {
		t.Errorf("every screen is of %v, the list is %v", kinds, everyScreenKind)
	}
	// A new type of screen is added to the list above, and so to every table.
	slices.Sort(types)
	if got := screenTypes(t); !slices.Equal(got, types) {
		t.Errorf("the types of screens are %v, want %v", got, types)
	}
}

// screenTypes are the types of this package that have isScreen.
func screenTypes(t *testing.T) []string {
	t.Helper()
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, name := range files {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(token.NewFileSet(), name, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, d := range f.Decls {
			fn, ok := d.(*ast.FuncDecl)
			if !ok || fn.Recv == nil || fn.Name.Name != "isScreen" {
				continue
			}
			id, ok := fn.Recv.List[0].Type.(*ast.Ident)
			if !ok {
				t.Fatalf("%s: isScreen of a pointer", name)
			}
			out = append(out, id.Name)
		}
	}
	slices.Sort(out)
	return out
}
