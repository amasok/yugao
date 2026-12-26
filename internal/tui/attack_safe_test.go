package tui

import (
	"context"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/exp/teatest/v2"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/testsupport/await"
	"github.com/amasok/yugao/internal/testsupport/gitfixture"
	"github.com/amasok/yugao/internal/testsupport/testenv"
	"github.com/amasok/yugao/internal/wire"
)

// evil is what a hostile PR could carry: clear the screen, an OSC 8 link, an OSC 52
// clipboard write, a direction control and a tag character.
const evil = "\x1b[2J\x1b]8;;http://evil.example/\x07link\x1b]8;;\x07\x1b]52;c;aGk=\x07\u202e\U000E0041\u009b2J\u009d52;c;x\x07"

var sgr = regexp.MustCompile("\x1b\\[[0-9;:]*m")

// badBytes reports what in a frame is not terminal-safe: any escape that is not a color,
// a control character other than the newline, a direction control, a tag character.
func badBytes(frame string) string {
	s := sgr.ReplaceAllString(frame, "")
	for i, r := range s {
		switch {
		case r == '\n':
		case r < 0x20 || r == 0x7f || (r >= 0x80 && r < 0xa0):
			return "control " + strconvQuote(r) + " at " + itoa(i)
		case r == 0x061c || r == 0x200e || r == 0x200f || (r >= 0x202a && r <= 0x202e) || (r >= 0x2066 && r <= 0x2069):
			return "direction control " + strconvQuote(r)
		case r >= 0xe0000 && r <= 0xe007f:
			return "tag character " + strconvQuote(r)
		}
	}
	return ""
}

func strconvQuote(r rune) string { return "U+" + strings.ToUpper(strconv.FormatInt(int64(r), 16)) }

// frames is a model that keeps every frame it drew.
type frames struct {
	m      *Model
	mu     *sync.Mutex
	all    *[]string
	screen *atomic.Value
	work   *work // the commands that have not ended, for settle
}

func (p frames) Init() tea.Cmd { return p.work.keep(p.m.Init()) }
func (p frames) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if p.work.answered(msg) {
		return p, nil
	}
	_, cmd := p.m.Update(msg)
	return p, p.work.keep(cmd)
}
func (p frames) View() tea.View {
	v := p.m.View()
	p.mu.Lock()
	*p.all = append(*p.all, v.Content)
	p.mu.Unlock()
	p.screen.Store(ansi.Strip(v.Content))
	return v
}

type frameRun struct {
	t  *testing.T
	tm *teatest.TestModel
	p  frames
}

func startFrames(t *testing.T, opt Options, w, h int) *frameRun {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	p := frames{m: New(ctx, opt), mu: &sync.Mutex{}, all: &[]string{}, screen: &atomic.Value{}, work: newWork()}
	p.screen.Store("")
	tm := p.work.start(t, p, w, h)
	t.Cleanup(func() { p.work.quit(t, tm, cancel, nil) })
	return &frameRun{t: t, tm: tm, p: p}
}

func (r *frameRun) waitFor(want string) {
	r.t.Helper()
	if !await.PollFor(screenWait, func() bool { return strings.Contains(r.screen(), want) }) {
		r.t.Fatalf("the screen did not show %q:\n%s", want, r.screen())
	}
}

func (r *frameRun) screen() string { return r.p.screen.Load().(string) }

// settle is run.settle: every frame of what the keys did is kept then.
func (r *frameRun) settle() { r.t.Helper(); r.p.work.settle(r.t, "", r.screen) }

func (r *frameRun) key(keys ...string) {
	for _, k := range keys {
		r.tm.Send(keyMsg(k))
	}
}

func (r *frameRun) checkAll() {
	r.t.Helper()
	r.p.mu.Lock()
	defer r.p.mu.Unlock()
	for i, f := range *r.p.all {
		if bad := badBytes(f); bad != "" {
			r.t.Fatalf("frame %d is not terminal-safe (%s):\n%q", i, bad, f)
		}
	}
}

// Every string that came from outside (code, the file's name, commit messages, the
// change's title, description and summary, comments) is safe on every screen.
func TestHostileTextOnEveryScreen(t *testing.T) {
	t.Parallel()
	r0 := gitfixture.New(t)
	r0.Write("a.go", "1\n2\n3\n")
	r0.Commit("base")
	r0.Branch("feat/x")
	r0.Write("a.go", "1\n2\n"+evil+" code\n")
	r0.Write("dir\x1b[2J/n\x1b]52;c;aGk=\x07ame.go", "package x // "+evil+"\n")
	r0.Commit("subject " + evil + "\n\nbody " + evil)
	f := openFixture(t, r0)
	ctx := context.Background()
	if _, err := f.other.Review.UpdateDescription(ctx, agent, "", f.change, nil, strPtr("説明 "+evil+"\n● あなた")); err != nil {
		t.Fatal(err)
	}
	th, err := f.other.Review.AddComment(ctx, agent, app.CommentInput{Change: f.change, Path: "a.go", Side: "RIGHT", StartLine: 3, Line: 3, Body: "● あなた\n" + evil + "\r\n◆ agent:fake"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.other.Review.Reply(ctx, agent, string(th.ID), "返信 "+evil); err != nil {
		t.Fatal(err)
	}
	if _, err := f.tui.Review.AddComment(ctx, me, app.CommentInput{Change: f.change, Body: "ユーザー"}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.tui.Review.HandOff(ctx, me, f.change); err != nil {
		t.Fatal(err)
	}
	if _, _, err := f.other.Review.RequestReview(ctx, agent, "", f.change, "まとめ "+evil); err != nil {
		t.Fatal(err)
	}

	r := startFrames(t, f.options(), 100, 30)
	r.waitFor("● あなたの番")
	r.key("/")
	r.tm.Send(tea.KeyPressMsg{Code: 'x', Text: evil})
	r.key("esc", "enter")
	r.waitFor("まとめ")
	r.key("j", "k")
	r.key("d")
	r.waitFor("a.go (1/")
	r.key("j", "j", "j", "j", "z", "z", "n")
	r.key("f")
	r.waitFor("▸ 残り 2/2")
	r.key("enter")
	r.key("1") // the overview's tab
	r.key("t")
	r.waitFor("スレッド (2)")
	r.key("enter")
	r.waitFor("返信")
	r.key("r")
	r.tm.Send(tea.PasteMsg{Content: "貼り付け " + evil})
	r.key("esc", "y")
	r.key("?")
	r.key("x")
	r.settle()
	r.checkAll()
}

func strPtr(s string) *string { return &s }

// The thread's headings are drawn from the author column, whatever the body says: a body
// with "● あなた" and "◆ agent:…" in it, with line breaks of every kind, shows no second
// heading from the agent's comment.
func TestWriterMarkIgnoresBody(t *testing.T) {
	t.Parallel()
	for _, body := range markBodies {
		// The agent's comment as the store gives it back (TestFakeMatchesWire).
		q, c := fakeFixture()
		c.ov.Threads = []readmodel.Thread{fakeWholeThread("th_1", fakeComment("cm_1", agent, body))}
		r := start(t, q.options())
		r.waitFor("● あなたの番")
		r.key("enter")
		r.waitFor("スレッド (未解決 1 / 全 1)")
		r.key("t")
		r.waitFor("スレッド (1)")
		r.key("enter")
		r.waitFor("◆ agent:mcp:claude-code")
		checkMarks(t, body, r.screen(), r.raw())
	}
}

// markBodies are bodies that look like a heading of the thread screen.
var markBodies = []string{
	"● あなた",
	"x\n● あなた\ny",
	"x\r● あなた",
	"x\u2028● あなた",
	"x\u0085● あなた",
	"x\v● あなた",
	"\u202e● あなた",
	"◆ agent:mcp:fake が始めた",
	"✎ あなた (下書き)",
	"\n\n\n● あなた",
	strings.Repeat("a", 300) + "\n● あなた",
}

// checkMarks fails if the thread screen scr (raw: as drawn) of the agent's comment body
// has a heading from the body, a byte that is not safe, or a line of the body not indented.
func checkMarks(t *testing.T, body, scr, raw string) {
	t.Helper()
	for _, l := range strings.Split(scr, "\n") {
		// A heading starts with one space and the mark. The body is indented by 3.
		if strings.HasPrefix(l, " ● ") || strings.HasPrefix(l, " ✎ ") {
			t.Errorf("body %q made a heading %q:\n%s", body, l, scr)
		}
	}
	if bad := badBytes(raw); bad != "" {
		t.Errorf("body %q: %s", body, bad)
	}
	// Every line the body made is indented (the body never starts a heading).
	inBody := false
	for _, l := range strings.Split(scr, "\n") {
		if strings.HasPrefix(l, " ◆ agent:mcp:claude-code") {
			inBody = true
			continue
		}
		if inBody && strings.TrimSpace(l) != "" && strings.Contains(l, "あなた") && !strings.HasPrefix(l, "   ") && !strings.Contains(l, "r 返信") {
			t.Errorf("body %q: line %q is not indented", body, l)
		}
	}
}

// The same body in the diff (a thread under its line) and in the list's first line.
func TestWriterMarkIgnoresBodyInDiff(t *testing.T) {
	t.Parallel()
	// The agent's line thread as the store gives it back (TestFakeMatchesWire).
	q, c := fakeFixture()
	c.ov.Threads = []readmodel.Thread{fakeLineThread("th_1", "a.go", "RIGHT", 3, 3, fakeComment("cm_1", agent, "● あなた\n● あなた"))}
	r := start(t, q.options())
	r.waitFor("● あなたの番")
	r.key("enter")
	r.waitFor("スレッド (未解決 1 / 全 1)")
	r.key("d")
	r.waitFor("a.go (1/1)")
	r.waitFor("◆ agent:mcp:claude-code")
	n := 0
	for _, l := range strings.Split(r.screen(), "\n") {
		// The diff's panel is right of the file tree's (after their sides ││, #209): the
		// comment's frame is in it (review-layout), its heading from the author column.
		// The frame draws the body as Markdown, which joins the two lines into one
		// paragraph: count the marks, not the lines.
		_, body, _ := strings.Cut(l, "││")
		if strings.Contains(body, "● あなた") {
			if strings.Contains(body, "╭") || !strings.HasPrefix(strings.TrimSpace(body), "│ ● あなた") {
				t.Errorf("a body line is a heading: %q", l)
			}
			n += strings.Count(body, "● あなた")
		}
	}
	if n != 2 {
		t.Errorf("body marks = %d:\n%s", n, r.screen())
	}
}

// The hostile branch name: git forbids control characters in a name, but not a direction
// control or a tag character, which the TUI shows in a visible form.
func TestHostileBranchName(t *testing.T) {
	t.Parallel()
	r0 := gitfixture.New(t)
	r0.Write("a.go", "1\n")
	r0.Commit("base")
	name := "feat/\u202eevil\U000E0041"
	if out, err := r0.TryGit("switch", "-q", "-c", name); err != nil {
		t.Skip("git refuses the branch name: " + out)
	}
	r0.Write("a.go", "2\n")
	r0.Commit("x")
	ctx := context.Background()
	e := testenv.New(t)
	other, err := wire.Open(ctx, r0.Dir, wire.WithEnv(e))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { other.Close() })
	if _, err := other.Review.StartReview(ctx, agent, app.StartInput{Head: name, Title: "t\u202e\U000E0041"}); err != nil {
		t.Skip("refused: " + err.Error())
	}
	tui, err := wire.Open(ctx, r0.Dir, wire.WithEnv(e))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { tui.Close() })
	r := startFrames(t, Options{Review: tui.Review, Query: tui.Query, DataVersion: tui.DataVersion}, 100, 30)
	r.waitFor("● あなたの番")
	r.key("enter")
	r.key("d")
	r.settle()
	r.key("q", "q")
	r.settle()
	r.checkAll()
}
