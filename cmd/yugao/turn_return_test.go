package main

import (
	"context"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/wire"
)

// review request after the turn came back by itself (#254): taken once, and as the round
// before's summary when the next one was handed over meanwhile, saying so.
func TestReviewRequestAfterTheTurnReturned(t *testing.T) {
	for l, late := range map[i18n.Lang]string{
		i18n.Ja: "前のラウンドのまとめとして受け取りました。新しく渡された指摘があります (yugao review wait で読めます)",
		i18n.En: "taken as the summary of the round before; there is new feedback for you (read it with yugao review wait)",
	} {
		t.Run(l.String(), func(t *testing.T) {
			cliInLang(t, l)
			th := langFlow(t)
			ok := func(args ...string) string {
				t.Helper()
				out, errOut, err := run(t, args...)
				if err != nil {
					t.Fatalf("%v: %v\n%s%s", args, err, out, errOut)
				}
				return out
			}
			var shown struct{ Change struct{ Turn string } }
			ok("thread", "reply", th, "--body", "Fixed")
			cliJSON(t, "", &shown, "review", "show")
			if shown.Change.Turn != "user" {
				t.Fatalf("turn %s after the last answer", shown.Change.Turn)
			}
			if out := ok("review", "request", "--message", "One"); strings.Contains(out, late) {
				t.Errorf("the first request: %s", out)
			}
			if _, _, err := run(t, "review", "request"); err == nil {
				t.Error("a second request was taken")
			}

			// The next round answered, one more handed over, then the request for it.
			user, err := wire.Open(context.Background(), ".")
			if err != nil {
				t.Fatal(err)
			}
			defer user.Close()
			hand := func(body string) string {
				t.Helper()
				nx, err := user.Review.AddComment(context.Background(), actor.UserTUI, app.CommentInput{Body: body, Path: "a.go", Line: 3})
				if err != nil {
					t.Fatal(err)
				}
				if _, err := user.Review.HandOff(context.Background(), actor.UserTUI, ""); err != nil {
					t.Fatal(err)
				}
				return string(nx.ID)
			}
			ok("thread", "reply", hand("Two"), "--body", "Done")
			hand("Three")
			if out := ok("review", "request", "--message", "Two is done"); !strings.Contains(out, late) {
				t.Errorf("the late request said:\n%s", out)
			}
			cliJSON(t, "", &shown, "review", "show")
			if shown.Change.Turn != "agent" {
				t.Errorf("turn %s after the late request", shown.Change.Turn)
			}
		})
	}
}
