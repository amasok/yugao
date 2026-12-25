//go:build unix

package rex

import (
	"errors"
	"strings"
	"sync"
	"testing"

	"github.com/amasok/yugao/internal/testsupport/fakeherdr"
)

// puts counts the runs that put text.
func puts(f *fakeherdr.Fake) (n int) {
	for _, call := range f.Calls() {
		for _, a := range call.Args {
			if a == "block.event" || a == "input" {
				n++
			}
		}
	}
	return n
}

func ready(t *testing.T) (*Client, *fakeherdr.Fake) {
	t.Helper()
	c, f, _ := client(t)
	agentFront(f, "idle")
	f.Answer("api call", answer{Out: `{}`})
	f.Answer("block call -b "+block1+" input", answer{Out: `{}`})
	return c, f
}

// Whatever the looks right before the put tell that is not an agent free to take text, no
// command that puts is run, with Enter or without.
func TestAttackRexPutLooksRefuse(t *testing.T) {
	t.Parallel()
	process := "block call -b " + block1 + " process"
	status := "block call -b " + block1 + " program_status"
	for name, tc := range map[string]struct {
		command string
		a       answer
	}{
		"another server started":   {"whoami", whoami(address, host)},
		"another socket answered":  {"whoami", whoami("unix:///other.sock", instance)},
		"the server is far now":    {"whoami", whoami("ssh://devbox", instance)},
		"no server":                {"whoami", answer{Code: 4}},
		"the block is gone":        {process, answer{Code: 3}},
		"nothing in front":         {process, answer{Out: `{}`}},
		"a negative pid":           {process, answer{Out: `{"foreground":{"pid":-7,"name":"claude"}}`}},
		"a pid too large":          {process, answer{Out: `{"foreground":{"pid":1e40,"name":"claude"}}`}},
		"a pid of words":           {process, answer{Out: `{"foreground":{"pid":"7","name":"claude"}}`}},
		"the shell came back":      {process, front(proc(2, "zsh", `,"argv0":"-zsh"`))},
		"a shell with no ancestor": {process, answer{Out: `{"foreground":` + proc(9, "vim", "") + `}`}},
		"a list, not an object":    {process, answer{Out: `[{"foreground":{"pid":7,"name":"claude"}}]`}},
		"waits for an answer":      {status, records(record("idle", 7, "claude.exe"), record("blocked", 7, "claude.exe"))},
		"waits, owner not told":    {status, records(`{"state":"blocked"}`, record("idle", 7, "claude.exe"))},
		"status of a wrong shape":  {status, answer{Out: `{"records":{"state":"idle"}}`}},
		"status too large":         {status, answer{Out: `{"records":[]}`, Big: maxList}},
		"process too large":        {process, answer{Out: `{}`, Big: maxFront}},
		"status fails":             {status, answer{Code: 1, Err: "Error: boom"}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			for _, enter := range []bool{false, true} {
				c, f := ready(t)
				f.Answer(tc.command, tc.a)
				do := c.Paste
				if enter {
					do = c.Submit
				}
				err := do(ctx, server, block1, "hello")
				if err == nil || errors.Is(err, ErrUnsure) {
					t.Errorf("enter %v: %v", enter, err)
				}
				if n := puts(f); n != 0 {
					t.Errorf("enter %v: put %d times", enter, n)
				}
			}
		})
	}
}

// Enter is not pressed when the state told is not of this very program.
func TestAttackRexSubmitOwnerMismatch(t *testing.T) {
	t.Parallel()
	for name, rec := range map[string]string{
		"another pid":   record("idle", 8, "claude.exe"),
		"another name":  record("idle", 7, "claude"),
		"negative pid":  record("idle", -7, "claude.exe"),
		"no owner":      `{"state":"idle"}`,
		"null owner":    `{"state":"idle","owner":null}`,
		"unknown state": record("Idle", 7, "claude.exe"),
		"nothing":       "",
	} {
		c, f := ready(t)
		f.Answer("block call -b "+block1+" program_status", records(rec))
		if err := c.Submit(ctx, server, block1, "hello"); !errors.Is(err, ErrBlocked) {
			t.Errorf("%s: %v", name, err)
		}
		if n := puts(f); n != 0 {
			t.Errorf("%s: put %d times", name, n)
		}
	}
}

// However the command that puts ends, it is run once, and only an end that says nothing was
// put is told as that.
func TestAttackRexPutRunsOnce(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		a    answer
		want error // nil: a success
	}{
		"ok":               {answer{Out: `{}`}, nil},
		"gone":             {answer{Code: 3, Err: "Error: not found"}, ErrGone},
		"no server":        {answer{Code: 4}, ErrUnsure}, // (it answered just before: the text may have come)
		"an old rex":       {answer{Code: 1, Err: `Error: the block has no method "input"`}, ErrOld},
		"fails in words":   {answer{Code: 1, Err: "Error: boom"}, ErrUnsure},
		"fails silently":   {answer{Code: 2}, ErrUnsure},
		"says nothing":     {answer{}, ErrUnsure},
		"null":             {answer{Out: `null`}, ErrUnsure},
		"a list":           {answer{Out: `[]`}, ErrUnsure},
		"half an object":   {answer{Out: `{"a":`}, ErrUnsure},
		"too much":         {answer{Out: `{}`, Big: maxSmall}, ErrUnsure},
		"too much stderr":  {answer{Code: 1, Err: strings.Repeat("e", maxSmall+1)}, ErrUnsure},
		"gone, with words": {answer{Code: 3, Err: strings.Repeat("e", 100)}, ErrGone},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			for _, enter := range []bool{false, true} {
				c, f := ready(t)
				f.Answer("api call", tc.a)
				f.Answer("block call -b "+block1+" input", tc.a)
				do := c.Paste
				if enter {
					do = c.Submit
				}
				if err := do(ctx, server, block1, "hello"); !errors.Is(err, tc.want) {
					t.Errorf("enter %v: %v, want %v", enter, err, tc.want)
				}
				if n := puts(f); n != 1 {
					t.Errorf("enter %v: put %d times", enter, n)
				}
			}
		})
	}
}

// A text that would be more than one line of words, or an id that is not whole, runs nothing.
func TestAttackRexBadTextAndID(t *testing.T) {
	t.Parallel()
	c, f := ready(t)
	for _, text := range []string{"", "-b", "a\nb", "a\rb", "a\tb", "a\x00b", "a\x1b[201~b", "a\x7fb", "a\u009bb", "a\u202eb"} {
		for _, do := range []error{c.Paste(ctx, server, block1, text), c.Submit(ctx, server, block1, text)} {
			if !errors.Is(do, ErrBadText) {
				t.Errorf("%q: %v", text, do)
			}
		}
	}
	for _, id := range []string{"", "block:", "-b", block1 + " ", block1 + "0", "BLOCK" + block1[5:], strings.ToUpper(block1), session1,
		"block:01a2af7a", "block:../../../../../../../../../../../.."} {
		if err := c.Paste(ctx, server, id, "x"); !errors.Is(err, ErrBadID) {
			t.Errorf("%q: %v", id, err)
		}
		if _, err := c.Program(ctx, server, id); !errors.Is(err, ErrBadID) {
			t.Errorf("Program %q: %v", id, err)
		}
		if _, err := c.Title(ctx, server, id); !errors.Is(err, ErrBadID) {
			t.Errorf("Title %q: %v", id, err)
		}
	}
	if n := len(f.Calls()); n != 0 {
		t.Errorf("rex was run %d times", n)
	}
}

// rex's own words are shown without what would write on the terminal, and not at length.
func TestAttackRexHostileWords(t *testing.T) {
	t.Parallel()
	c, f, _ := client(t)
	f.Answer("ls", answer{Code: 1, Err: "Error: \x1b]0;owned\x07\x1b[2J\u202e\r\n" + strings.Repeat("あ", 5000)})
	_, _, err := c.Sessions(ctx, server)
	var fail *Failure
	if !errors.As(err, &fail) {
		t.Fatalf("%v", err)
	}
	m := err.Error()
	if strings.ContainsAny(m, "\x1b\x07\r\n\u202e") || len([]rune(m)) > maxMessage+20 {
		t.Errorf("%d characters: %q", len([]rune(m)), m)
	}
}

// One client is used by several at once (-race): each call puts once.
func TestAttackRexClientAtOnce(t *testing.T) {
	t.Parallel()
	c, f := ready(t)
	var wg sync.WaitGroup
	for range 6 {
		wg.Go(func() {
			if err := c.Paste(ctx, server, block1, "hello"); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if n := puts(f); n != 6 {
		t.Errorf("put %d times", n)
	}
}
