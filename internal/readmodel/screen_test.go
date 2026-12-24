package readmodel

import (
	"testing"

	"github.com/amasok/yugao/internal/termsafe"
)

// Each of the six screens says its own kind, change and repository.
func TestScreens(t *testing.T) {
	t.Parallel()
	const change, repo = "chg_1", "octo/hello"
	for kind, s := range map[string]Screen{
		"publish_pr": PublishPreview{ChangeID: change, Repo: termsafe.TextOf(repo)},
		"respond_pr": RespondPreview{ChangeID: change, Repo: repo},
		"merge_pr":   MergePreview{ChangeID: change, Repo: repo},
		"review_pr":  ReviewPreview{ChangeID: change, Repo: repo},
		"edit_pr":    EditPreview{ChangeID: change, Repo: repo},
		"link_pr":    LinkPreview{ChangeID: change, Repo: repo},
	} {
		if s.ScreenKind() != kind || s.ScreenChange() != change || s.ScreenRepo() != repo {
			t.Errorf("%T is %q of %q in %q, want %q", s, s.ScreenKind(), s.ScreenChange(), s.ScreenRepo(), kind)
		}
	}
}

// What is approved by another way is no screen.
func TestFastForwardIsNoScreen(t *testing.T) {
	t.Parallel()
	for _, v := range []any{FFPreview{}, &FFPreview{}} {
		if _, ok := v.(Screen); ok {
			t.Errorf("%T is a screen", v)
		}
	}
}
