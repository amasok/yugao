//go:build unix

package herdr

import (
	"errors"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/amasok/yugao/internal/termsafe"
	"github.com/amasok/yugao/internal/testsupport/fakeherdr"
)

// A server's answer is another program's word: a socket not of its form is not used.
func TestAttackServerSocketRefused(t *testing.T) {
	t.Parallel()
	c, f, _ := client(t)
	for name, sock := range map[string]string{
		"relative": "herdr.sock", "empty": "", "a control character": `/run/a\u001b[2J`,
		"long": "/" + strings.Repeat("a", maxSocket),
	} {
		f.Answer("status server", fakeherdr.Answer{Out: `{"running":true,"socket":"` + sock + `"}`})
		if got, err := c.Server(ctx); !errors.Is(err, ErrAnswer) || got != "" {
			t.Errorf("%s: %q, %v", name, got, err)
		}
	}
}

// Huge and odd texts of a screen are cut or dropped, never given back as ids.
func TestAttackScreenTexts(t *testing.T) {
	t.Parallel()
	c, f, _ := client(t)
	big := strings.Repeat("あ", maxLabel)
	f.Answer("agent get", ok(`{"agent":`+screen("w1:p1", `,"agent":"claude","label":"`+big+`","name":"`+big+
		`","terminal_title_stripped":"`+big+`","cwd":"relative","foreground_cwd":"/`+strings.Repeat("d", maxFolder)+`"`)+`}`))
	s, err := c.Agent(ctx, socket, "w1:p1")
	if err != nil {
		t.Fatal(err)
	}
	for _, x := range []string{s.Label, s.Name, s.Title} {
		if len(x) > maxLabel || !utf8.ValidString(x) {
			t.Errorf("%d bytes, valid %v", len(x), utf8.ValidString(x))
		}
	}
	if s.Cwd != "" || s.ForegroundCwd != "" {
		t.Errorf("folders %q, %d bytes", s.Cwd, len(s.ForegroundCwd))
	}
	f.Answer("agent get", ok(`{"agent":`+screen("w1:p1", `,"agent":"`+strings.Repeat("a", maxID+1)+`"`)+`}`))
	if _, err := c.Agent(ctx, socket, "w1:p1"); !errors.Is(err, ErrAnswer) {
		t.Errorf("a long agent: %v", err)
	}
}

// Numbers of a process that make no sense are "not known", which is never an agent's.
func TestAttackFrontNumbers(t *testing.T) {
	t.Parallel()
	c, f, _ := client(t)
	for _, body := range []string{
		`{"foreground_process_group_id":-1,"shell_pid":7}`, `{"foreground_process_group_id":7,"shell_pid":-7}`, `{}`,
	} {
		f.Answer("pane process-info", ok(`{"process_info":`+body+`}`))
		if fr, err := c.Front(ctx, socket, "w1:p1"); err != nil || fr != (Front{}) {
			t.Errorf("%s: %+v, %v", body, fr, err)
		}
	}
	f.Answer("pane process-info", ok(`{"process_info":{"foreground_process_group_id":1e400,"shell_pid":7}}`))
	if _, err := c.Front(ctx, socket, "w1:p1"); !errors.Is(err, ErrAnswer) {
		t.Errorf("too large a number: %v", err)
	}
}

// herdr's own words are clipped and cleaned, and a command that puts text and then ends in
// an odd way is never taken as surely not done.
func TestAttackPutOddEndings(t *testing.T) {
	t.Parallel()
	c, f, _ := client(t)
	long := strings.Repeat("x", 10000)
	f.Answer("pane send-text", fakeherdr.Answer{Code: 1,
		Err: `{"error":{"code":"odd","message":"a\u001b]0;t\u0007\nb\u202e` + long + `"}}`})
	var fl *Failure
	err := c.Paste(ctx, socket, "w1:p1", "x")
	if !errors.As(err, &fl) {
		t.Fatalf("%v", err)
	}
	if m := fl.Message.String(); utf8.RuneCountInString(m) > maxMessage+1 || termsafe.String(m) != m || strings.ContainsAny(m, "\x1b\x07\u202e") {
		t.Errorf("%d characters: %q", utf8.RuneCountInString(m), m[:min(len(m), 40)])
	}
	for name, a := range map[string]fakeherdr.Answer{
		"an error on a success":   {Out: `{"error":{"code":"agent_blocked"}}`},
		"a huge standard error":   {Code: 1, Err: `{"error":{"code":"agent_blocked","message":"` + strings.Repeat("y", maxSmall) + `"}}`},
		"broken standard error":   {Code: 1, Err: `{"error":{"code":"agent_blo`},
		"an error without a code": {Code: 1, Err: `{"error":{"message":"m"}}`},
	} {
		f.Answer("pane send-text", a)
		if err := c.Paste(ctx, socket, "w1:p1", "x"); !errors.Is(err, ErrUnsure) {
			t.Errorf("%s: %v, want ErrUnsure", name, err)
		}
	}
}
