package cli

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/app"
)

// `events --since` takes a cursor with the GitHub part (list_events's cursor, #215) and
// leaves it out of what it prints.

func runEventsSince(t *testing.T, since string) (string, error, bool) {
	t.Helper()
	store := &memStore{}
	store.add()
	store.add()
	ev := app.NewEvents(memStoreSet{store}, sysClock{})
	opened := false
	cmd := EventsCommandWithReviews(func(context.Context) (*app.Events, error) { opened = true; return ev, nil },
		func(context.Context, time.Duration) (*app.ReviewsWatch, error) { return nil, errors.New("no watch") })
	out := &bytes.Buffer{}
	cmd.SetOut(out)
	cmd.SetErr(&bytes.Buffer{})
	cmd.SetArgs([]string{"--jsonl", "--since", since})
	err := cmd.Execute()
	return out.String(), err, opened
}

func TestAttackEventsSinceWithGitHubPart(t *testing.T) {
	const gh = "9c0d1e2f3a4b"
	for name, since := range map[string]string{
		"only gh":        "e1_gh." + gh,
		"store and gh":   "e1_a1b2c3d4.0123456789ab.1_gh." + gh,
		"store, no gh":   "e1_",
		"another store":  "e1_a1b2c3d4.3f9a0c1b2d4e.1_gh." + gh,
		"unknown epoch":  "e1_a1b2c3d4.0123456789ab.0_gh." + gh,
		"seq 0 and gh":   "e1_a1b2c3d4.0123456789ab.0_gh." + gh,
		"wrong store ok": "e1_ffffffff.ffffffffffff.9_gh." + gh,
	} {
		out, err, _ := runEventsSince(t, since)
		var ee *ExitError
		if errors.As(err, &ee) && ee.Code == ExitUsage {
			t.Errorf("%s: refused as a shape error: %v", name, err)
		}
		if strings.Contains(out, "gh.") || strings.Contains(out, gh) {
			t.Errorf("%s: the GitHub part is out: %s", name, out)
		}
	}
}

func TestAttackEventsSinceBadGitHubPart(t *testing.T) {
	const gh = "9c0d1e2f3a4b"
	for name, since := range map[string]string{
		"11":     "e1_gh." + gh[:11],
		"13":     "e1_gh." + gh + "0",
		"two":    "e1_gh." + gh + "_gh." + gh,
		"upper":  "e1_gh." + strings.ToUpper(gh),
		"middle": "e1_gh." + gh + "_a1b2c3d4.0123456789ab.1",
		"empty":  "e1__gh." + gh,
		"ctl":    "e1_gh." + gh + "\n",
	} {
		_, err, opened := runEventsSince(t, since)
		var ee *ExitError
		if !errors.As(err, &ee) || ee.Code != ExitUsage {
			t.Errorf("%s: err = %v", name, err)
		}
		if opened {
			t.Errorf("%s: opened the store before refusing", name)
		}
	}
}
