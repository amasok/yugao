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
	"syscall"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
	"github.com/spf13/cobra"
)

// EventsOpener builds the events of where the command runs, opening nothing to write
// (#197, openspec/changes/external-tools design.md 3.1).
type EventsOpener func(ctx context.Context) (*app.Events, error)

// eventsPage is how many lines one reading of `yugao events` takes at once.
const eventsPage = 500

var (
	tEventsJSONL = i18n.New("今は --jsonl だけです", "only --jsonl for now")
	tEventsSince = i18n.New("--since: カーソルの形が違います", "--since: not the form of a cursor")
)

// EventsCommand is `yugao events --jsonl [--since <cursor>] [--follow]`: what happened in
// the stores (a thread handed, an approval waiting, sent, discarded or failed, a request
// to the agents), one JSON line each. It has no writer: it only reads the stores.
func EventsCommand(open EventsOpener) *cobra.Command {
	var jsonl, follow bool
	var since string
	cmd := &cobra.Command{
		Use:   "events --jsonl [--since <cursor>] [--follow]",
		Short: "Print what happened in the stores as JSON lines (read only)",
		Long: `Print what happened in the stores, one JSON line each: a thread handed to the agent
(thread_handed), a confirmation screen waiting for approval (approval_queued), sent
(approval_sent), discarded (approval_rejected) or not sent (approval_failed), and a
request to the agents (agent_request). Outside a repository it reads every registered
repository, inside one that repository (as approval list).

Without --since it prints the cursor of now (kind "cursor") and ends. With --since
<cursor> it prints what happened after it and ends, with a "cursor" line at the end when
the position moved without an event (a repository registered since). Keep the cursor of
the last line printed and pass it the next time: nothing is lost or printed twice.
--follow goes on printing as things happen (the stores are looked at every second) until
it is stopped (SIGINT, SIGTERM or the output closed: exit code 0).

A line: {"v":1, "cursor", "at", "kind", "repo", "change", "number", "approval",
"reason", "request", "request_kind", "count", "by", "summary"}; a field a kind does not
have is left out. "gap" tells events were lost (the store was made again, or old ones
deleted): read status again. No text of the stores is printed (no body, note, title,
error or path), only kinds and counts; the request's note is read with
yugao agent take. Lines about repositories not read go to standard error.

Only the stores are read, never made or migrated; nothing is written. Do not write the
output inside a repository (git add would take it).

The exit code is 2 without --jsonl or with a --since not of the form, 0 otherwise.`,
		Example: `  yugao events --jsonl
  yugao events --since "$(tail -n1 ~/.local/state/events.jsonl | jq -r .cursor)" --jsonl
  yugao events --follow --jsonl >> ~/.local/state/events.jsonl`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if !jsonl {
				return &ExitError{Code: ExitUsage, Err: i18n.Errorf(tEventsJSONL)}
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
			ev, err := open(ctx)
			if err != nil {
				return err
			}
			w := &eventsWriter{out: cmd.OutOrStdout(), errOut: cmd.ErrOrStderr()}
			if follow {
				err = followEvents(ctx, ev, since, w)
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
	}
	cmd.Flags().BoolVar(&jsonl, "jsonl", false, "print one JSON object a line (required)")
	cmd.Flags().StringVar(&since, "since", "", "print what happened after this cursor (a line's cursor)")
	cmd.Flags().BoolVar(&follow, "follow", false, "go on printing as things happen, until stopped")
	return cmd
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

// followEvents prints what happens after since until ctx is done.
func followEvents(ctx context.Context, ev *app.Events, since string, w *eventsWriter) error {
	f, err := ev.Follow(since, eventsPage)
	if err != nil {
		return err
	}
	defer f.Stop()
	given := since
	for first := true; ; first = false {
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
		if (first && since == "") || (len(p.Lines) == 0 && p.Cursor != given) {
			if err := w.line(readmodel.EventCursorLine(p.Cursor)); err != nil {
				return err
			}
		}
		given = p.Cursor
	}
}

// eventsWriter writes the lines, each in one write, and the notes to standard error.
type eventsWriter struct {
	out, errOut io.Writer
}

func (w *eventsWriter) line(l readmodel.EventLine) error {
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
	for _, n := range ns {
		fmt.Fprintln(w.errOut, oneLine(n))
	}
}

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
