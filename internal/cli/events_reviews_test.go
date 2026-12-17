package cli

import (
	"bytes"
	"context"
	"errors"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/app"
)

// --reviews without --follow and an --interval out of its range are refused (exit code
// 2) before anything is opened.
func TestEventsReviewsFlagsRefused(t *testing.T) {
	for name, args := range map[string][]string{
		"reviews without follow":  {"--jsonl", "--reviews"},
		"interval too short":      {"--jsonl", "--follow", "--reviews", "--interval", "1m"},
		"interval too long":       {"--jsonl", "--follow", "--reviews", "--interval", "61m"},
		"interval without review": {"--jsonl", "--follow", "--interval", "10m"},
	} {
		t.Run(name, func(t *testing.T) {
			opened := false
			cmd := EventsCommandWithReviews(func(context.Context) (*app.Events, error) {
				opened = true
				return nil, errors.New("opened")
			}, func(context.Context, time.Duration) (*app.ReviewsWatch, error) {
				opened = true
				return nil, errors.New("opened")
			})
			cmd.SetArgs(args)
			cmd.SetOut(&bytes.Buffer{})
			cmd.SetErr(&bytes.Buffer{})
			err := cmd.Execute()
			var ee *ExitError
			if !errors.As(err, &ee) || ee.Code != ExitUsage {
				t.Fatalf("err = %v", err)
			}
			if opened {
				t.Error("opened before refusing")
			}
		})
	}
}

// The interval given reaches the watch's opener; 5 minutes when not given.
func TestEventsReviewsInterval(t *testing.T) {
	for args, want := range map[string]time.Duration{"": 5 * time.Minute, "10m": 10 * time.Minute} {
		var got time.Duration
		cmd := EventsCommandWithReviews(func(context.Context) (*app.Events, error) {
			return nil, errors.New("stop")
		}, func(_ context.Context, d time.Duration) (*app.ReviewsWatch, error) {
			got = d
			return nil, errors.New("stop")
		})
		a := []string{"--jsonl", "--follow", "--reviews"}
		if args != "" {
			a = append(a, "--interval", args)
		}
		cmd.SetArgs(a)
		cmd.SetOut(&bytes.Buffer{})
		cmd.SetErr(&bytes.Buffer{})
		_ = cmd.Execute()
		if got != want {
			t.Errorf("--interval %q: %v, want %v", args, got, want)
		}
	}
}
