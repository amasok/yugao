package readmodel

import (
	"testing"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
)

// Attacks on #42 (3): Mine is the viewer's login only, case folded, never with no viewer.
func TestAttackMineMatching(t *testing.T) {
	th := review.Thread{ID: "th_1", State: review.ThreadOpen, Origin: review.OriginGitHub}
	gh := func(login string) review.Comment {
		return review.Comment{ID: "cm", Author: review.GitHubActor(login), Origin: review.OriginGitHub,
			State: review.SentLocal, Body: "x", AgentVisible: true}
	}
	local := review.Comment{ID: "cm_l", Author: actor.UserTUI, Origin: review.OriginLocal, State: review.SentLocal, Body: "x", AgentVisible: true}
	for _, tc := range []struct {
		name, viewer string
		c            review.Comment
		want         bool
	}{
		{"same", "me", gh("me"), true},
		{"viewer upper", "ME", gh("me"), true},
		{"author upper", "me", gh("ME"), true},
		{"other", "me", gh("mee"), false},
		{"prefix", "me", gh("me-bot"), false},
		{"no viewer", "", gh("me"), false},
		{"no viewer ghost", "", gh("ghost"), false},
	} {
		got := FromThread(th, []review.Comment{tc.c}, actor.UserTUI, review.GHSide{Viewer: tc.viewer})
		if len(got.Comments) != 1 || got.Comments[0].GitHub == nil || got.Comments[0].GitHub.Mine != tc.want {
			t.Errorf("%s: %+v", tc.name, got.Comments)
		}
	}
	// A local comment has no GitHub part and never gets one.
	got := FromThread(th, []review.Comment{local}, actor.UserTUI, review.GHSide{Viewer: "tui"})
	if len(got.Comments) != 1 || got.Comments[0].GitHub != nil {
		t.Errorf("local = %+v", got.Comments)
	}
}
