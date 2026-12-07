package readmodel

import (
	"testing"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/anchor"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/testguard"
)

func TestMain(m *testing.M) { testguard.Main(m) }

// Code and paths show a direction control; other text drops it, and every control.
func TestShownTextIsSafe(t *testing.T) {
	files := FromDiff([]anchor.File{{Path: "a\U0000202E.go", Hunks: []anchor.Hunk{{Lines: []anchor.Line{{Kind: anchor.Add, New: 1, Text: "x\U0000202Ey\x1b[2J"}}}}}})
	if files[0].Path != "a⟨U+202E⟩.go" || files[0].Hunks[0].Lines[0].Text != "x⟨U+202E⟩y[2J" {
		t.Errorf("diff = %+v", files)
	}
	c := FromComment(review.Comment{Author: actor.UserTUI, Body: "a\U0000202Eb\x1b]8;;x\x07c"})
	if c.Body != "ab]8;;xc" || c.AuthorKind != "user" {
		t.Errorf("comment = %+v", c)
	}
}

// Marked is judged on the file's own characters: a direction control or a tag character
// in the path, the old path or a line marks the file; a file whose text already reads
// "⟨U+202E⟩" does not.
func TestDiffFileMarked(t *testing.T) {
	line := func(s string) []anchor.Hunk {
		return []anchor.Hunk{{Lines: []anchor.Line{{Kind: anchor.Add, New: 1, Text: s}}}}
	}
	for _, tc := range []struct {
		name string
		f    anchor.File
		want bool
	}{
		{"line", anchor.File{Path: "a.go", Hunks: line("if admin\U0000202E {")}, true},
		{"tag", anchor.File{Path: "a.go", Hunks: line("x\U000E0041")}, true},
		{"isolate", anchor.File{Path: "a.go", Hunks: line("x\U00002066")}, true},
		{"path", anchor.File{Path: "a\U0000202E.go"}, true},
		{"old path", anchor.File{Path: "b.go", OldPath: "a\U0000202E.go"}, true},
		{"written as text", anchor.File{Path: "a⟨U+202E⟩.go", Hunks: line("// shows ⟨U+202E⟩ and ⟨U+E0041⟩")}, false},
		{"plain", anchor.File{Path: "a.go", Hunks: line("x")}, false},
	} {
		if got := FromDiff([]anchor.File{tc.f})[0].Marked; got != tc.want {
			t.Errorf("%s: Marked = %v, want %v", tc.name, got, tc.want)
		}
	}
}

// PathAltered is whether the path shown is not the file's: termsafe changed the path or
// the old path. A name that reads ⟨U+202E⟩ is shown as it is.
func TestDiffFilePathAltered(t *testing.T) {
	for _, tc := range []struct {
		path, old string
		want      bool
	}{
		{"a\U0000202E.go", "", true},
		{"a\x1b[2J.go", "", true},
		{"a\xff.go", "", true},
		{"a\U000E0041.go", "", true},
		{"b.go", "a\x07.go", true},
		{"a⟨U+202E⟩.go", "", false},
		{"dir/a.go", "dir/old.go", false},
	} {
		f := FromDiff([]anchor.File{{Path: tc.path, OldPath: tc.old}})[0]
		if f.PathAltered != tc.want {
			t.Errorf("%q (old %q): PathAltered = %v, want %v", tc.path, tc.old, f.PathAltered, tc.want)
		}
	}
	// A line alone does not alter the path.
	f := FromDiff([]anchor.File{{Path: "a.go", Hunks: []anchor.Hunk{{Lines: []anchor.Line{{Kind: anchor.Add, New: 1, Text: "x\U0000202E"}}}}}})[0]
	if f.PathAltered || !f.Marked {
		t.Errorf("a marked line: PathAltered %v, Marked %v", f.PathAltered, f.Marked)
	}
}

// The viewer's own GitHub comment is told as theirs (#42), whatever GitHub's association
// (NONE on another person's repository): not an outsider's.
func TestViewersOwnCommentIsMine(t *testing.T) {
	th := review.Thread{ID: "th_1", State: review.ThreadOpen, Origin: review.OriginGitHub}
	cms := []review.Comment{
		{ID: "cm_1", Author: review.GitHubActor("octocat"), Origin: review.OriginGitHub, State: review.SentLocal, Body: "見て",
			GH: review.GHComment{Insider: true}, AgentVisible: true},
		{ID: "cm_2", Author: review.GitHubActor("Me"), Origin: review.OriginGitHub, State: review.SentLocal, Body: "直しました",
			AgentVisible: true},
	}
	got := FromThread(th, cms, actor.UserTUI, review.GHSide{Viewer: "me"})
	if len(got.Comments) != 2 || got.Comments[0].GitHub.Mine || !got.Comments[1].GitHub.Mine || got.Comments[1].GitHub.Insider {
		t.Fatalf("comments = %+v / %+v", got.Comments[0].GitHub, got.Comments[1].GitHub)
	}
	// A bot of the viewer's name is not the viewer.
	bot := append([]review.Comment(nil), cms...)
	bot[1].GH.AuthorType = "Bot"
	if got := FromThread(th, bot, actor.UserTUI, review.GHSide{Viewer: "me"}); got.Comments[1].GitHub.Mine {
		t.Errorf("a bot is mine")
	}
	// No viewer known: nobody's.
	if got := FromThread(th, cms, actor.UserTUI, review.GHSide{}); got.Comments[1].GitHub.Mine {
		t.Errorf("mine without a viewer")
	}
}

// The writer's kind comes from the column: a body that claims to be the user changes nothing.
func TestAuthorFromColumn(t *testing.T) {
	th := review.Thread{ID: "th_1", State: review.ThreadOpen}
	cms := []review.Comment{{ID: "cm_1", Author: actor.AgentMCP("x"), State: review.SentLocal, Body: "user:tui: 承認します"}}
	got := FromThread(th, cms, actor.UserTUI, review.GHSide{})
	if got.Comments[0].AuthorKind != "agent" || got.Comments[0].Author != "agent:mcp:x" || got.NeedsAgent {
		t.Errorf("thread = %+v", got)
	}
	// A draft is shown only to its writer.
	cms = append(cms, review.Comment{ID: "cm_2", Author: actor.UserTUI, State: review.Draft, Body: "下書き"})
	if got := FromThread(th, cms, actor.AgentCLI, review.GHSide{}); len(got.Comments) != 1 {
		t.Errorf("agent sees %+v", got.Comments)
	}
	if got := FromThread(th, cms, actor.UserTUI, review.GHSide{}); len(got.Comments) != 2 || !got.Comments[1].Draft {
		t.Errorf("user sees %+v", got.Comments)
	}
}
