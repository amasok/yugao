package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
	"github.com/spf13/cobra"
)

// EventsOpener builds the events of where the command runs, opening nothing to write
// (#197, openspec/changes/archive/2026-12-17-external-tools design.md 3.1).
type EventsOpener func(ctx context.Context) (*app.Events, error)

// eventsPage is how many lines one reading of `yugao events` takes at once.
const eventsPage = 500

// ReviewsOpener builds the watch of GitHub's news of where the command runs, read every
// interval (design-reviews.md): the reading of `status --reviews`.
type ReviewsOpener func(ctx context.Context, interval time.Duration) (*app.ReviewsWatch, error)

var (
	tEventsJSONL    = i18n.New("今は --jsonl だけです", "only --jsonl for now")
	tEventsSince    = i18n.New("--since: カーソルの形が違います", "--since: not the form of a cursor")
	tEventsReviews  = i18n.New("--reviews は --follow と一緒に使います", "--reviews is used with --follow")
	tEventsInterval = i18n.New("--interval は --reviews と一緒に、2m から 60m で渡します", "--interval is given with --reviews, from 2m to 60m")
	tEventsNoGitHub = i18n.New("--reviews: GitHub を読めません", "--reviews: GitHub cannot be read")
)

// EventsCommand is EventsCommandWithReviews without GitHub's news.
func EventsCommand(open EventsOpener) *cobra.Command { return EventsCommandWithReviews(open, nil) }

// EventsCommandWithReviews is `yugao events --jsonl [--since <cursor>] [--follow
// [--reviews [--interval <d>]]]`: what happened in the stores (a thread handed, an approval
// waiting, sent, discarded or failed, a request to the agents), one JSON line each, and
// with --reviews GitHub's news (reviews). It has no writer: it only reads the stores (and
// with --reviews writes the gap's file of status --reviews).
func EventsCommandWithReviews(open EventsOpener, reviews ReviewsOpener) *cobra.Command {
	var jsonl, follow, withReviews bool
	var since string
	var interval time.Duration
	cmd := hEvents.set(&cobra.Command{
		Use: "events --jsonl [--since <cursor>] [--follow [--reviews [--interval 5m]]]",
		Example: `  yugao events --jsonl
  yugao events --since "$(tail -n1 ~/.local/state/events.jsonl | jq -r .cursor)" --jsonl
  yugao events --follow --jsonl >> ~/.local/state/events.jsonl
  yugao events --follow --reviews --interval 10m --jsonl`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if !jsonl {
				return &ExitError{Code: ExitUsage, Err: i18n.Errorf(tEventsJSONL)}
			}
			if withReviews && !follow {
				return &ExitError{Code: ExitUsage, Err: i18n.Errorf(tEventsReviews)}
			}
			if cmd.Flags().Changed("interval") && (!withReviews || interval < app.ReviewsIntervalMin || interval > app.ReviewsIntervalMax) {
				return &ExitError{Code: ExitUsage, Err: i18n.Errorf(tEventsInterval)}
			}
			if withReviews && reviews == nil {
				return i18n.Errorf(tEventsNoGitHub)
			}
			if since != "" {
				if _, err := readmodel.ParseCursor(since); err != nil {
					return &ExitError{Code: ExitUsage, Err: i18n.Errorf(tEventsSince)}
				}
			}
			ctx, stop := signal.NotifyContext(cmd.Context(), os.Interrupt, syscall.SIGTERM)
			defer stop()
			// A closed output is EPIPE on the write, not a signal that ends the process.
			pipe := make(chan os.Signal, 1)
			signal.Notify(pipe, syscall.SIGPIPE)
			defer signal.Stop(pipe)
			var watch *app.ReviewsWatch
			if withReviews {
				var err error
				if watch, err = reviews(ctx, interval); err != nil {
					return err
				}
			}
			ev, err := open(ctx)
			if err != nil {
				return err
			}
			w := &eventsWriter{out: cmd.OutOrStdout(), errOut: cmd.ErrOrStderr()}
			if follow {
				err = followWithReviews(ctx, ev, since, w, watch)
			} else {
				err = readEvents(ctx, ev, since, w)
			}
			switch {
			case err == nil, errors.Is(err, syscall.EPIPE), ctx.Err() != nil:
				return nil
			}
			var ie *app.InputError
			if errors.As(err, &ie) {
				return &ExitError{Code: ExitUsage, Err: flagError(err)}
			}
			return err
		},
	})
	cmd.Flags().BoolVar(&jsonl, "jsonl", false, hl(hfEventsJSONL))
	cmd.Flags().StringVar(&since, "since", "", hl(hfEventsSince))
	cmd.Flags().BoolVar(&follow, "follow", false, hl(hfEventsFollow))
	cmd.Flags().BoolVar(&withReviews, "reviews", false, hl(hfEventsReviews))
	cmd.Flags().DurationVar(&interval, "interval", app.ReviewsIntervalDefault, hl(hfEventsInterval))
	return cmd
}

// followWithReviews is followEvents and, when watch is not nil, GitHub's news alongside,
// started after the first lines of the stores. Either ending ends both.
func followWithReviews(ctx context.Context, ev *app.Events, since string, w *eventsWriter, watch *app.ReviewsWatch) error {
	if watch == nil {
		return followEvents(ctx, ev, since, w, nil)
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	done := make(chan error, 1)
	started := false
	start := func() {
		if started {
			return
		}
		started = true
		go func() {
			err := watch.Run(ctx, w.line, w.note)
			cancel()
			done <- err
		}()
	}
	err := followEvents(ctx, ev, since, w, start)
	cancel()
	if started {
		if werr := <-done; werr != nil {
			return werr
		}
	}
	return err
}

// readEvents prints what happened after since and ends.
func readEvents(ctx context.Context, ev *app.Events, since string, w *eventsWriter) error {
	cur, last := since, ""
	for first := true; ; first = false {
		p, err := ev.Read(ctx, cur, eventsPage)
		if err != nil {
			return err
		}
		if first {
			w.notes(p.Notes)
		}
		for _, l := range p.Lines {
			if err := w.line(l); err != nil {
				return err
			}
			last = l.Cursor
		}
		// A page that does not move on ends it too: a store that says more but gives
		// nothing new would otherwise be read for ever.
		moved := p.Cursor != cur
		cur = p.Cursor
		if since == "" || !p.More || !moved {
			break
		}
	}
	if since == "" || (cur != since && cur != last) {
		return w.line(readmodel.EventCursorLine(cur))
	}
	return nil
}

// followEvents prints what happens after since until ctx is done; first (when not nil) is
// called once the first lines are printed.
func followEvents(ctx context.Context, ev *app.Events, since string, w *eventsWriter, first func()) error {
	f, err := ev.Follow(since, eventsPage)
	if err != nil {
		return err
	}
	defer f.Stop()
	given := since
	for isFirst := true; ; isFirst = false {
		p, err := f.Next(ctx)
		if err != nil {
			return err
		}
		w.notes(p.Notes)
		for _, l := range p.Lines {
			if err := w.line(l); err != nil {
				return err
			}
			given = l.Cursor
		}
		if (isFirst && since == "") || (len(p.Lines) == 0 && p.Cursor != given) {
			if err := w.line(readmodel.EventCursorLine(p.Cursor)); err != nil {
				return err
			}
		}
		given = p.Cursor
		if isFirst && first != nil {
			first()
		}
	}
}

// eventsWriter writes the lines, each in one write, and the notes to standard error; the
// stores' follow and GitHub's watch write through it at once.
type eventsWriter struct {
	mu          sync.Mutex
	out, errOut io.Writer
}

func (w *eventsWriter) line(l readmodel.EventLine) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	b, err := EventLineJSON(l)
	if err != nil {
		return err
	}
	if _, err := w.out.Write(b); err != nil {
		return err
	}
	if f, ok := w.out.(interface{ Flush() error }); ok {
		return f.Flush()
	}
	return nil
}

func (w *eventsWriter) notes(ns []termsafe.Text) {
	w.mu.Lock()
	defer w.mu.Unlock()
	for _, n := range ns {
		fmt.Fprintln(w.errOut, oneLine(n))
	}
}

func (w *eventsWriter) note(n termsafe.Text) { w.notes([]termsafe.Text{n}) }

// EventLineJSON is l as one line of terminal-safe JSON, ending in a newline.
func EventLineJSON(l readmodel.EventLine) ([]byte, error) {
	b, err := json.Marshal(l)
	if err != nil {
		return nil, err
	}
	safe, ok := termsafe.JSON(b, "")
	if !ok {
		return nil, errors.New("JSON")
	}
	var c bytes.Buffer
	if err := json.Compact(&c, safe); err != nil {
		return nil, err
	}
	c.WriteByte('\n')
	return c.Bytes(), nil
}
