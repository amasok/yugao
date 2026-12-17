package tui

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/readmodel"
)

// A thread with very many large comments is capped on the tab (the rest told as "more");
// n at the end of the cap does not run off, and the screen stays within the terminal.
func TestAttackTabThreadCap(t *testing.T) {
	t.Parallel()
	th := atkThread(0, 3)
	body := strings.Repeat(strings.Repeat("y", 40)+"\n", 100)
	for i := 0; i < 100; i++ {
		th.Comments = append(th.Comments, ghComment(fmt.Sprintf("cm_big%d", i), "bob", body+"END", time.Now(), readmodel.CommentGitHub{}))
	}
	m, _, _ := comModel(t, 80, 24, th, atkThread(1, 2))
	m.raw = true
	v := viewOf[*commentsTab](m)
	_ = comScreen(m)
	for i := 0; i < 3000 && v.sel == th.ID; i++ {
		press(m, "n")
		if n := len(screenLines(m)); n > 24 {
			t.Fatalf("%d lines after %d n", n, i)
		}
	}
	if v.sel != atkThread(1, 2).ID {
		t.Errorf("n never left the capped thread: %s %d", v.sel, v.ccur)
	}
	// Back with p, then the thread screen still opens every comment.
	for i := 0; i < 200; i++ {
		press(m, "p")
		_ = comScreen(m)
	}
	m.openThread(th.ID)
	for i := 0; i < 150; i++ {
		press(m, "n")
		_ = screenOf(m)
	}
	if tv, ok := m.top().(*threadView); !ok || tv.sel != 100 {
		t.Errorf("thread screen did not reach the last comment: %T", m.top())
	}
}

// p onto the thread above shows the tail of its last comment when that is taller than the room.
func TestAttackPOntoLongLastComment(t *testing.T) {
	t.Parallel()
	a := atkThread(0, 2, 70)
	m, _, _ := comModel(t, 80, 24, a, atkThread(1, 2))
	m.raw = true
	_ = comScreen(m)
	press(m, "j")
	_ = comScreen(m)
	press(m, "p")
	s := comScreen(m)
	if !strings.Contains(s, mark(0, 1, 69)) {
		t.Errorf("tail of the last comment not in sight:\n%s", s)
	}
}
