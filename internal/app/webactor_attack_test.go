package app

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"strings"
	"testing"
)

// Every public method of the use cases that takes a writer (by actor.Actor) is either one
// of the confirmation screens' allowed few, or is named in TestWebIsRefusedAllButPreparing:
// a method added later without a refusal for user:web fails here, not in production.
func TestWebEveryWriterMethodIsAccountedFor(t *testing.T) {
	t.Parallel()
	allowed := map[string]bool{
		"Prepare": true, "PrepareRespond": true, "PrepareMerge": true, "PrepareReview": true, "PrepareEdit": true, "ReadForSend": true,
		// The browser's own (openspec/changes/archive/2026-12-07-web-approval design.md 4 章): binding a
		// screen, and approving with the passkey's proof (user:web only).
		"ApprovalDigests": true, "ApproveVerified": true,
		// A group approved with the passkey's proof (#213 design-approve.md 2.3).
		"ApproveVerifiedGroup": true,
		// The browser's list: the screens made by Prepare* (design.md 4.1).
		"WebScreens": true, "WebScreenAgain": true, "WebScreenPicked": true,
		// The screen link_pr, read for the browser's approval (openspec/changes/archive/2026-12-15-link-own-pr
		// design.md 5.1).
		"PrepareLink": true,
		// The screen align_base, read for the browser's approval (#367, openspec/changes/archive/2026-12-25-stacked-prs
		// design-base.md 4 章). Its approval by the TUI's way is refused (TestAlignBaseWriters).
		"PrepareAlignBase": true,
		// The browser's sync right after its link_pr approval (design.md 5.4): user:web only,
		// of a change linked by an approved proposal only.
		"SyncLinked": true,
		// The browser's sync of what a stack's merge approved there left above it: user:web
		// only, of pull requests on a branch of one merged only.
		"SyncAbove": true,
		// An agent's group's items excluded and restored, and the group discarded (#213
		// design.md 3 章): the browser's too, as they only narrow what is approved
		// (Groups.Discard shares its name with Publish.Discard, which is listed).
		"Exclude": true, "Restore": true,
		// The cleanup after a merge (#258 stage 5): it does only what an approval signed, and
		// the page's approval is one (Prepare shares its name with the publishing's).
		"Run": true,
		// What it left, tried again: the same approval's, and a person's only
		// (TestRetryCleanupRefuses).
		"PrepareRetry": true, "RetryCleanup": true,
		// A reading of what the writer itself said with its own mark: the browser says nothing.
		"SaidWithMark": true,
	}
	src, err := os.ReadFile("webactor_test.go")
	if err != nil {
		t.Fatal(err)
	}
	listed := string(src)
	files, err := parser.ParseDir(token.NewFileSet(), ".", func(fi os.FileInfo) bool { return !strings.HasSuffix(fi.Name(), "_test.go") }, 0)
	if err != nil {
		t.Fatal(err)
	}
	found := 0
	for _, pkg := range files {
		for _, f := range pkg.Files {
			for _, d := range f.Decls {
				fn, ok := d.(*ast.FuncDecl)
				if !ok || fn.Recv == nil || !fn.Name.IsExported() {
					continue
				}
				takesBy := false
				for _, p := range fn.Type.Params.List {
					sel, ok := p.Type.(*ast.SelectorExpr)
					if !ok || sel.Sel.Name != "Actor" {
						continue
					}
					for _, n := range p.Names {
						if n.Name == "by" {
							takesBy = true
						}
					}
				}
				if !takesBy {
					continue
				}
				found++
				if allowed[fn.Name.Name] {
					continue
				}
				if !strings.Contains(listed, `"`+fn.Name.Name+`":`) {
					t.Errorf("%s takes a writer but TestWebIsRefusedAllButPreparing does not call it", fn.Name.Name)
				}
			}
		}
	}
	if found < 40 {
		t.Errorf("only %d methods found: the scan is broken", found)
	}
}
