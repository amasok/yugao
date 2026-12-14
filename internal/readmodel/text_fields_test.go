package readmodel

import (
	"reflect"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/termsafe"
)

// The text from outside that the TUI draws is a termsafe.Text in the readmodel types of
// #155 段 b (docs/design/termsafe-text.md): the TUI draws it as it is, never through
// termsafe again. The codes, ids and the app's own words stay strings.
func TestTextFieldsOfStageB(t *testing.T) {
	text := reflect.TypeOf(termsafe.Text(""))
	texts := reflect.TypeOf([]termsafe.Text(nil))
	str := reflect.TypeOf("")
	for _, c := range []struct {
		v     any
		texts []string // termsafe.Text or []termsafe.Text
		strs  []string // stay string
	}{
		{CrossRow{}, []string{"Head", "Base", "Title"}, []string{"Key", "Repo", "ChangeID", "Turn", "State", "Mark"}},
		{MinePR{}, []string{"Title", "Head", "Base", "Worktree"}, []string{"Key", "Repo"}},
		{OtherPR{}, []string{"Title", "Author", "Teams", "ViewerTeams"}, []string{"Key", "Repo", "Ask"}},
		{PlannedRow{}, []string{"Branch", "Worktree", "Head"}, []string{"Key", "Repo"}},
		{PublishCommit{}, []string{"Subject"}, []string{"OID"}},
		{PublishPreview{}, []string{"Repo", "Viewer", "Remote", "PushURL", "Base", "BaseRef", "Head", "Title", "Body", "BodyWithTask"},
			[]string{"ChangeID", "RepoID", "ViewerID", "BaseOID", "HeadOID", "TaskLink", "TaskNote"}},
		{PublishReviewer{}, []string{"Name", "Why"}, []string{"ID", "Source"}},
		{PushRun{}, []string{"Name", "Value", "Origin"}, []string{"Kind", "Scope"}},
		{PublishOp{}, []string{"Message", "Warning", "PRURL", "Reviewers"}, []string{"ID", "Approval", "Kind", "State"}},
		{SendResult{}, []string{"PRURL"}, []string{"Stopped"}},
		{FFCommit{}, []string{"Headline", "Author"}, []string{"OID"}},
		{FFPreview{}, []string{"Repo", "Branch", "URL", "Worktree"}, []string{"ChangeID", "LocalOID", "RemoteOID"}},
	} {
		ty := reflect.TypeOf(c.v)
		for _, name := range c.texts {
			f, ok := ty.FieldByName(name)
			if !ok {
				t.Errorf("%s has no field %s", ty.Name(), name)
				continue
			}
			if f.Type != text && f.Type != texts {
				t.Errorf("%s.%s is %s, want termsafe.Text", ty.Name(), name, f.Type)
			}
		}
		for _, name := range c.strs {
			f, ok := ty.FieldByName(name)
			if !ok {
				t.Errorf("%s has no field %s", ty.Name(), name)
				continue
			}
			if f.Type != str {
				t.Errorf("%s.%s is %s, want string", ty.Name(), name, f.Type)
			}
		}
	}
}

// The Texts made of what came from outside hold nothing termsafe drops, and show a
// direction control as ⟨U+202E⟩ (they are made with VisibleText, not TextOf, which would
// drop it unseen). A line break stays in the readmodel (the JSON is as before): the TUI
// and the CLI fold it when they draw a field on one line (oneLine), which
// TestAttackCLIStatusMissingBareMoreReposAndTermSafe (cli) and TestOneLineFieldsFoldBreaks
// (tui) check on what they draw.
func TestStageBTextsAreSafe(t *testing.T) {
	evil := "a\x1b]0;x\x07‮b\nc"
	safe := func(name string, s termsafe.Text) {
		t.Helper()
		if !termsafe.Safe(string(s)) || strings.ContainsAny(string(s), "\x1b\x07‮") {
			t.Errorf("%s = %q: not through termsafe", name, s)
		}
		if !strings.Contains(string(s), "⟨U+202E⟩") {
			t.Errorf("%s = %q: the direction control is not shown (not VisibleText)", name, s)
		}
	}
	p := OtherPROf("r", review.OtherPR{Number: 1, Title: evil, Author: evil, Teams: []string{evil}, ViewerTeams: []string{evil}, TeamsKnown: true})
	safe("OtherPR.Title", p.Title)
	safe("OtherPR.Author", p.Author)
	if len(p.Teams) != 1 || len(p.ViewerTeams) != 1 {
		t.Fatalf("teams %q, viewer's %q", p.Teams, p.ViewerTeams)
	}
	for _, x := range append(p.Teams, p.ViewerTeams...) {
		safe("OtherPR.Teams", x)
	}
	m := MinePROf("r", review.MinePR{Number: 1, Title: evil, Head: evil, Base: evil})
	safe("MinePR.Title", m.Title)
	safe("MinePR.Head", m.Head)
	safe("MinePR.Base", m.Base)
	c := CrossRowOf("r", review.CrossChange{ID: "c", Head: evil, Base: evil, Title: evil})
	safe("CrossRow.Head", c.Head)
	safe("CrossRow.Title", c.Title)
	sp := StatusPlannedOf([]PlannedRepo{{Name: "r", Rows: []PlannedRow{{Branch: termsafe.Text(evil), Worktree: termsafe.Text(evil)}}}})
	if len(sp.Rows) != 1 {
		t.Fatalf("rows %d", len(sp.Rows))
	}
	safe("PlannedRow.Branch", sp.Rows[0].Branch)
	safe("PlannedRow.Head", sp.Rows[0].Head)
	safe("PlannedRow.Worktree", sp.Rows[0].Worktree)
	runs, _ := FromPushRuns([]outbox.PushRun{{Kind: outbox.RunConfig, Name: "core." + evil, Value: evil, Scope: "local", Origin: evil}}, "", "", "")
	safe("PushRun.Name", runs[0].Name)
	safe("PushRun.Value", runs[0].Value)
	safe("PushRun.Origin", runs[0].Origin)
}
