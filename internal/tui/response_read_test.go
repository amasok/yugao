package tui

import (
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
)

// a on the response screen never accepts a proposal not all shown (#260): the first a brings
// it on the screen, the next accepts it; one rewritten since is to be read again.
func TestResponseReadFirst(t *testing.T) {
	t.Parallel()
	for _, w := range []int{80, 130} {
		for _, plan := range []bool{false, true} {
			// The kinds: the section, the proposal of v with n lines, and what a writes.
			sec, want := secReply, "accept user:tui th_prop"
			if plan {
				sec, want = secPlan, "accept-plan user:tui th_prop v2"
			}
			put := func(m *Model, v, n int) {
				m.ov.Threads[0].ReplyDraft, m.ov.Threads[0].Plan = respReply("waiting", longText(n), v), nil
				if plan {
					m.ov.Threads[0].ReplyDraft, m.ov.Threads[0].Plan = nil, respPlan("waiting", longText(n), v)
				}
			}
			for _, tc := range []struct {
				name     string
				lines, h int
				status   i18n.Text
				shown    []string
			}{
				{"it fits", 8, 16, tPropOpened, []string{"直す所01", "直す所08"}},
				{"longer than the screen", 60, 24, tRespReadEnd, []string{"直す所60"}},
			} {
				m, wr, rv := respPropModel(t, w, nil, nil, nil)
				put(m, 2, tc.lines)
				m.height, rv.sec, rv.off, rv.roff = tc.h, sec, 0, 0
				if plan && w >= respWide {
					// (the plan is at its side's top: only a part of it is off the screen)
					rv.roff = 3
				}
				screenOf(m)
				navPump(m, keyCmd(m, "a"))
				if got := wr.got(); got != "" || m.status != tc.status.In(m.lang) {
					t.Errorf("%d, plan %v, %s: the first a wrote %q (%q)", w, plan, tc.name, got, m.status)
				}
				out := screenOf(m)
				for _, s := range tc.shown {
					if !strings.Contains(out, s) {
						t.Errorf("%d, plan %v, %s: no %q on the screen:\n%s", w, plan, tc.name, s, out)
					}
				}
				// Rewritten since: read again.
				put(m, 2, tc.lines+1)
				rv.off, rv.roff = 0, 0
				if tc.lines > tc.h {
					navPump(m, keyCmd(m, "a"))
					if got := wr.got(); got != "" {
						t.Errorf("%d, plan %v, %s: a on the text rewritten wrote %q", w, plan, tc.name, got)
					}
				}
				put(m, 2, tc.lines)
				navPump(m, keyCmd(m, "a"))
				if got := wr.got(); got != want {
					t.Errorf("%d, plan %v, %s: the next a wrote %q, want %q", w, plan, tc.name, got, want)
				}
			}
		}
	}
}

// Only the end on the screen: a shows the beginning. From the fix's section on the right, the
// keys that scroll go to the proposal's side.
func TestResponseReadFirstFromTheEnd(t *testing.T) {
	t.Parallel()
	m, wr, rv := respPropModel(t, 130, respReply("waiting", longText(60), 1), nil, nil)
	m.height, rv.sec = 24, secReply
	press(m, "G")
	if out := screenOf(m); !strings.Contains(out, "直す所60") || strings.Contains(out, "直す所01") {
		t.Fatalf("not at the end:\n%s", out)
	}
	rv.sec = secFix
	navPump(m, keyCmd(m, "a"))
	out := screenOf(m)
	if got := wr.got(); got != "" || m.status != tRespReadHead.In(m.lang) || !strings.Contains(out, "直す所01") {
		t.Errorf("a wrote %q (%q):\n%s", got, m.status, out)
	}
	off := rv.off
	if press(m, "j"); rv.sec != secReply || rv.off != off+1 {
		t.Errorf("j after it: section %d, off %d (was %d)", rv.sec, rv.off, off)
	}
}

// The user's own draft is put in to send with one a, wherever the screen is.
func TestResponseOwnDraftAtOnce(t *testing.T) {
	t.Parallel()
	m, wr, rv := respPropModel(t, 80, respReply("", longText(60), 1), nil, nil)
	m.height, rv.off = 24, 0
	navPump(m, keyCmd(m, "a"))
	if got := wr.got(); !strings.HasPrefix(got, "pick user:tui th_prop true v1 - 直す所01") {
		t.Errorf("a wrote %q (%q)", got, m.status)
	}
}

// Another draft in the place of the one on show is not put in to send: it is told so and
// read again (#260).
func TestResponsePickMoved(t *testing.T) {
	t.Parallel()
	var fc *fakeChange
	m, w, _ := respPropModel(t, 130, respReply("", "私の文", 1), nil, func(_ *fakeQuery, c *fakeChange) { fc = c })
	w.moved = true
	fc.ov.Threads[0].ReplyDraft = respReply("waiting", "agent の案", 2)
	navPump(m, keyCmd(m, "a"))
	if out := screenOf(m); w.got() != "" || !strings.Contains(out, "案が書き直されました") || !strings.Contains(out, "agent の案") {
		t.Errorf("wrote %q:\n%s", w.got(), out)
	}
}

// The line of keys of an input whose saving accepts a proposal says so (e, and r over one
// waiting); the user's own draft is saved as a draft (#260).
func TestInputSaysItAccepts(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name  string
		reply *readmodel.ReplyDraft
		plan  *readmodel.Plan
		sec   int
		key   string
		want  i18n.Text
	}{
		{"e on the reply proposal", respReply("waiting", "案", 1), nil, secReply, "e", tInputKeyAccept},
		{"e on the plan", nil, respPlan("waiting", "案", 1), secPlan, "e", tInputKeyAccept},
		{"r over the proposal", respReply("waiting", "案", 1), nil, secReply, "r", tInputKeyAccept},
		{"e on the user's draft", respReply("", "私の文", 1), nil, secReply, "e", tInputKeySave},
		{"e on one accepted", respReply("accepted", "案", 1), nil, secReply, "e", tInputKeySave},
		{"r with none", nil, nil, secReply, "r", tInputKeySave},
	} {
		for _, l := range []i18n.Lang{i18n.Ja, i18n.En} {
			m, _, rv := respPropModel(t, 80, tc.reply, tc.plan, nil)
			m.lang, rv.sec = l, tc.sec
			press(m, tc.key)
			if m.input == nil {
				t.Fatalf("%s: no input (%q)", tc.name, m.status)
			}
			for _, preview := range []bool{false, true} {
				m.input.preview = preview
				if s := screenOf(m); !strings.Contains(s, tc.want.F(l, "ctrl+s")) || !strings.Contains(s, tInputKeyCancel.In(l)) {
					t.Errorf("%s (%v, preview %v): the line of keys:\n%s", tc.name, l, preview, s)
				}
			}
		}
	}
}
