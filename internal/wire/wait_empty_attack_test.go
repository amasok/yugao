package wire

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/cli"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/spf13/cobra"
)

// #42 (13): wait answers "threads": [], never null, with timeout, published and closed, in
// the use case and in `yugao review wait --json`.

// cliWait runs `yugao review wait --json --timeout 1` on the services' repository and returns
// its output and error.
func cliWait(t *testing.T, s *Services, args ...string) (string, error) {
	t.Helper()
	root := &cobra.Command{Use: "yugao", SilenceUsage: true, SilenceErrors: true}
	root.AddCommand(cli.Commands(func(_ context.Context) (*cli.Services, error) {
		return &cli.Services{Review: s.Review, Query: s.Query, Close: func() error { return nil }}, nil
	})...)
	var b bytes.Buffer
	root.SetOut(&b)
	root.SetErr(&bytes.Buffer{})
	root.SetArgs(append([]string{"review", "wait", "--json", "--timeout", "1"}, args...))
	err := root.Execute()
	return b.String(), err
}

// wantEmptyThreads checks the JSON has threads as an empty array (not null, not absent) and
// the status.
func wantEmptyThreads(t *testing.T, raw, status string) {
	t.Helper()
	var m map[string]json.RawMessage
	if err := json.Unmarshal([]byte(raw), &m); err != nil {
		t.Fatalf("%s: %v", raw, err)
	}
	th, ok := m["threads"]
	if !ok || strings.TrimSpace(string(th)) != "[]" {
		t.Errorf("%s: threads = %q (present %v)\n%s", status, th, ok, raw)
	}
	var st string
	_ = json.Unmarshal(m["status"], &st)
	if st != status {
		t.Errorf("status = %q, want %q\n%s", st, status, raw)
	}
}

func TestAttackWaitTimeoutEmptyThreads(t *testing.T) {
	t.Parallel()
	f := newPubFixture(t)
	res, err := f.s.Query.Wait(ctx, agent, f.change, 1e9, app.WaitOptions{})
	if err != nil || res.Status != readmodel.WaitTimeout || res.Threads == nil || len(res.Threads) != 0 {
		t.Fatalf("wait = %+v, %v", res, err)
	}
	raw, err := cliWait(t, f.s, f.change)
	var ee *cli.ExitError
	if !errors.As(err, &ee) || ee.Code != cli.ExitTimeout {
		t.Errorf("exit = %v", err)
	}
	wantEmptyThreads(t, raw, "timeout")
}

func TestAttackWaitPublishedEmptyThreads(t *testing.T) {
	t.Parallel()
	f := newPubFixture(t)
	p := f.prepare(t)
	if _, err := f.s.Publish.Approve(ctx, user, approveInput(p)); err != nil {
		t.Fatal(err)
	}
	f.send(t)
	res, err := f.s.Query.Wait(ctx, agent, f.change, 1e9, app.WaitOptions{})
	if err != nil || res.Status != readmodel.WaitPublished || res.Threads == nil || len(res.Threads) != 0 {
		t.Fatalf("wait = %+v, %v", res, err)
	}
	raw, err := cliWait(t, f.s, f.change)
	if err != nil {
		t.Errorf("exit = %v", err)
	}
	wantEmptyThreads(t, raw, "published")
}

func TestAttackWaitClosedEmptyThreads(t *testing.T) {
	t.Parallel()
	f := newPubFixture(t)
	if err := f.s.Review.Close(ctx, user, f.change); err != nil {
		t.Fatal(err)
	}
	res, err := f.s.Query.Wait(ctx, agent, f.change, 1e9, app.WaitOptions{})
	if err != nil || res.Status != readmodel.WaitClosed || res.Threads == nil || len(res.Threads) != 0 {
		t.Fatalf("wait = %+v, %v", res, err)
	}
	raw, err := cliWait(t, f.s, f.change)
	if err != nil {
		t.Errorf("exit = %v", err)
	}
	wantEmptyThreads(t, raw, "closed")
}
