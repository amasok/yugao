package tui

import (
	"fmt"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
)

// fitKeys on hostile input: whatever the width, the items, the language, the line is no
// wider than max(w,20)-2, has at most six items, no empty one, nothing before or after it.
func TestFitKeysAttackInvariants(t *testing.T) {
	t.Parallel()
	inputs := []string{
		"",
		" ",
		"   ",
		"　",
		"\t",
		"a 1  \t  b 2",
		"a 1          b 2",
		"あ いう  え おか  き く  け こ  さ し  す せ  そ た",
		strings.Repeat("x", 500),
		strings.Repeat("あ", 500),
		"\x1b[1mc\x1b[m コメント  \x1b[31mV\x1b[m 範囲",
		"\x1b[1m" + strings.Repeat("x", 40) + "\x1b[m  b 2",
		"a 1  🙂 emoji  ｱｲｳ 半角  b 2",
		"a​ 1  b́ 2",
		"a 1\n  b 2",
	}
	for _, in := range inputs {
		for _, w := range []int{-100, -1, 0, 1, 5, 19, 20, 21, 22, 30, 80, 1000} {
			for _, all := range []bool{true, false} {
				for _, l := range []i18n.Lang{i18n.Ja, i18n.En} {
					got := fitKeys(in, w, all, l)
					label := fmt.Sprintf("in=%q w=%d all=%v l=%v -> %q", in, w, all, l, got)
					if cellWidth(got) > max(w, 20)-2 {
						t.Errorf("%s: %d cells over %d", label, cellWidth(got), max(w, 20)-2)
					}
					if strings.ContainsAny(got, "\n") {
						t.Errorf("%s: more than one line", label)
					}
					plain := ansi.Strip(got)
					if plain != strings.TrimSpace(plain) {
						t.Errorf("%s: space at an end", label)
					}
					if n := len(hintItems(got)); n > hintMax {
						t.Errorf("%s: %d items", label, n)
					}
					if all && got != "" && cellWidth(tKeysAll.In(l)) <= max(w, 20)-2 && !strings.HasSuffix(got, tKeysAll.In(l)) {
						t.Errorf("%s: ? all keys is not last", label)
					}
					if !all && strings.Contains(got, tKeysAll.In(l)) {
						t.Errorf("%s: ? all keys without all", label)
					}
				}
			}
		}
	}
}

// Items dropped from the right keep the left ones whole: no item is cut in half while a
// whole one is kept, and a longer width never gives fewer items.
func TestFitKeysAttackMonotonic(t *testing.T) {
	t.Parallel()
	keys := "c コメント  V 範囲  }/{ スレッド  n/N ファイル  R 前回から  C 全体"
	prev := -1
	for w := 0; w < 120; w++ {
		got := fitKeys(keys, w, true, i18n.Ja)
		n := len(hintItems(got))
		if n < prev {
			t.Errorf("w=%d: %d items after %d at a smaller width: %q", w, n, prev, got)
		}
		prev = n
		for _, it := range hintItems(got) {
			if it != tKeysAll.In(i18n.Ja) && !strings.Contains(keys, it) {
				t.Errorf("w=%d: item %q is not whole: %q", w, it, got)
			}
		}
	}
}

// A fullwidth item that is exactly the room fits, one cell more drops it.
func TestFitKeysAttackWideEdge(t *testing.T) {
	t.Parallel()
	room := 40 - 2
	exact := "k " + strings.Repeat("あ", (room-2)/2) // room cells
	if cellWidth(exact) != room {
		t.Fatalf("setup: %d", cellWidth(exact))
	}
	if got := fitKeys(exact, 40, false, i18n.Ja); got != exact {
		t.Errorf("exact fit dropped: %q", got)
	}
	if got := fitKeys(exact+"あ", 40, false, i18n.Ja); got != "" {
		t.Errorf("one cell over kept: %q", got)
	}
	// Not all: even the first item too wide leaves an empty line, not a cut item.
	if got := fitKeys("k "+strings.Repeat("x", 100), 40, false, i18n.En); got != "" {
		t.Errorf("a wide first item: %q", got)
	}
}

// Where ? does not open the key list, the line has no "? all keys" (K7): the screens that
// take every key (grabbing), in both languages, in every width.
func TestKeyHintsAttackGrabbingViews(t *testing.T) {
	t.Parallel()
	for _, l := range []i18n.Lang{i18n.Ja, i18n.En} {
		for _, v := range []view{&refsView{}, &askView{}, &listView{filtering: true}} {
			m := hintDiff(l, 80, 24, []readmodel.DiffFile{sampleFile()}, nil)
			m.pushView(v)
			if m.helpReachable() {
				t.Errorf("%T %v: ? reachable", v, l)
			}
			line := ansi.Strip(m.keyLines(m.top().keys(m))[0])
			if strings.Contains(line, tKeysAll.In(l)) || strings.Contains(line, "? ") {
				t.Errorf("%T %v: %q", v, l, line)
			}
		}
	}
}

// ? is not on the line while an input is open, a y/N is asked, a picker or the key list is
// on, in the diff and in the thread screen; and it comes back when they close.
func TestKeyHintsAttackModalStates(t *testing.T) {
	t.Parallel()
	all := tKeysAll.In(i18n.Ja)
	m := hintDiff(i18n.Ja, 80, 24, []readmodel.DiffFile{sampleFile()}, nil)
	onLine(t, m, "three")
	last := func() string {
		ls := strings.Split(ansi.Strip(m.render()), "\n")
		return ls[len(ls)-1]
	}
	if !strings.Contains(last(), all) {
		t.Fatalf("no ? on the diff: %q", last())
	}
	press(m, "c")
	if m.input == nil {
		t.Fatal("c did not open the input")
	}
	if strings.Contains(ansi.Strip(m.render()), all) {
		t.Error("? すべて while typing a comment")
	}
	press(m, "esc")
	if m.input != nil {
		t.Skip("esc keeps the input open")
	}
	if !strings.Contains(last(), all) {
		t.Errorf("? did not come back: %q", last())
	}
	press(m, "?")
	if !m.help {
		t.Fatal("? did not open the list")
	}
	if strings.Contains(ansi.Strip(m.render()), all) {
		t.Error("? すべて on the key list")
	}
}

// K5: c is not on the line where it is refused. Another person's closed or merged pull
// request, and a closed own change.
func TestKeyHintsAttackNoCommentWhereRefused(t *testing.T) {
	t.Parallel()
	for _, role := range []string{string(review.RoleTheirs), ""} {
		for _, state := range []string{"closed", "merged", "abandoned", ""} {
			m := hintDiff(i18n.Ja, 100, 30, []readmodel.DiffFile{sampleFile()}, func(m *Model) {
				m.ov.State, m.ov.Role = state, role
			})
			onLine(t, m, "three")
			keys := hintKeys(m.keyLines(m.top().keys(m))[0])
			press(m, "c")
			opened := m.input != nil
			hinted := false
			for _, k := range keys {
				hinted = hinted || k == "c"
			}
			if hinted && !opened {
				t.Errorf("role=%q state=%q: c is on the line but refused: %q (%s)", role, state, keys, m.status)
			}
		}
	}
}

// K5: the keys that come with a range (V then c) are not on the line where c is refused:
// V starts a range on a closed pull request, and c, which the range's line shows, is
// refused there.
func TestKeyHintsAttackRangeOnClosed(t *testing.T) {
	t.Parallel()
	m := hintDiff(i18n.Ja, 100, 30, []readmodel.DiffFile{sampleFile()}, func(m *Model) {
		m.ov.State, m.ov.Role = "closed", string(review.RoleTheirs)
	})
	onLine(t, m, "three")
	press(m, "V")
	if m.dview.anchor < 0 {
		t.Skip("V does not start a range on a closed change")
	}
	keys := hintKeys(m.keyLines(m.top().keys(m))[0])
	press(m, "c")
	for _, k := range keys {
		if k == "c" && m.input == nil {
			t.Errorf("range on a closed change: c is on the line %q but refused (%s)", keys, m.status)
		}
	}
}

// K5: another person's open pull request (or one's own published one) in a range (since
// the last review): the line shows c, and c is refused with "the comment on the whole".
func TestKeyHintsAttackCommentInRangeOnPublished(t *testing.T) {
	t.Parallel()
	for _, mod := range []func(m *Model){
		func(m *Model) { m.ov.State, m.ov.Role = "open", string(review.RoleTheirs) },
		func(m *Model) { m.ov.State, m.ov.Role = "published", "" },
	} {
		m := hintDiff(i18n.Ja, 100, 30, []readmodel.DiffFile{sampleFile()}, func(m *Model) {
			mod(m)
			m.ov.ReviewedOID = fakeHeadOID
			m.dview.rng.mode, m.dview.rng.diff = app.RangeSinceReview, m.diff
		})
		onLine(t, m, "three")
		keys := hintKeys(m.keyLines(m.top().keys(m))[0])
		press(m, "c")
		for _, k := range keys {
			if k == "c" && m.input == nil {
				t.Errorf("%s/%s in a range: c is on the line %q but refused (%s)", m.ov.Role, m.ov.State, keys, m.status)
			}
		}
	}
}

// K5: with no proposal waiting, a/e/x are not on the agent tab's line nor the pane's.
func TestKeyHintsAttackNoProposalKeys(t *testing.T) {
	t.Parallel()
	for _, mk := range []func(t *testing.T, l i18n.Lang, w, h int) *Model{
		func(t *testing.T, l i18n.Lang, w, h int) *Model {
			m := hintDiff(l, w, h, []readmodel.DiffFile{sampleFile()}, func(m *Model) {
				m.convPane = true
				m.conv = convState{key: "k", change: m.changeID}
			})
			onLine(t, m, "three")
			return m
		},
		func(t *testing.T, l i18n.Lang, w, h int) *Model {
			m := hintDiff(l, w, h, []readmodel.DiffFile{sampleFile()}, func(m *Model) {
				m.conv = convState{key: "k", change: m.changeID}
			})
			m.stack[len(m.stack)-1] = m.newTabs(tabAgent)
			return m
		},
	} {
		for _, w := range []int{20, 40, 80, 200} {
			m := mk(t, i18n.En, w, 24)
			for _, k := range hintKeys(m.keyLines(m.top().keys(m))[0]) {
				if k == "a" || k == "e" || k == "x" {
					t.Errorf("w=%d: %q on the line with no proposal", w, k)
				}
			}
		}
	}
}

// Every case of the table, in English at 80 columns and in a narrow 20 and 40 columns, is
// one line of the frame's last row, no wider than the screen, and the frame is no taller
// than the screen.
func TestKeyHintsAttackNarrowAndEnglish(t *testing.T) {
	t.Parallel()
	for _, tc := range hintCases() {
		for _, w := range []int{20, 24, 40, 60, 80} {
			for _, l := range []i18n.Lang{i18n.Ja, i18n.En} {
				m := tc.make(t, l, w, 24)
				lines := m.keyLines(m.top().keys(m))
				if len(lines) != 1 {
					t.Fatalf("%s w=%d: %d lines", tc.name, w, len(lines))
				}
				line := ansi.Strip(lines[0])
				if cellWidth(line)-1 > max(w, 20)-2 {
					t.Errorf("%s w=%d %v: %d cells: %q", tc.name, w, l, cellWidth(line)-1, line)
				}
				frame := strings.Split(ansi.Strip(m.render()), "\n")
				if len(frame) > 24 {
					t.Errorf("%s w=%d %v: %d lines in a screen of 24", tc.name, w, l, len(frame))
				}
				for _, f := range frame {
					if cellWidth(f) > max(w, 20) {
						t.Errorf("%s w=%d %v: a line of %d cells: %q", tc.name, w, l, cellWidth(f), f)
						break
					}
				}
			}
		}
	}
}
