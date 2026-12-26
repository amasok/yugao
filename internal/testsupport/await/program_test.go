package await

import (
	"fmt"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

// errorTB records an Errorf.
type errorTB struct {
	testing.TB
	said string
}

func (e *errorTB) Helper()                           {}
func (e *errorTB) Errorf(format string, args ...any) { e.said = fmt.Sprintf(format, args...) }

func leftBehind(hold <-chan struct{}) { <-hold }

// A goroutine begun by one the program began, whose own beginner is gone, is waited for, and
// named when it does not end; another program's is not.
func TestProgramWaitGone(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		hold, begun := make(chan struct{}), make(chan struct{})
		p := StartProgram(func() {
			go func() { go leftBehind(hold); close(begun) }()
		})
		<-begun
		synctest.Wait()
		other := StartProgram(func() {})
		other.WaitGone(t, 0)
		tb := &errorTB{}
		p.WaitGone(tb, time.Second)
		if !strings.Contains(tb.said, "await.leftBehind") || strings.Contains(tb.said, "tRunner") {
			t.Errorf("said %q", tb.said)
		}
		start := time.Now()
		time.AfterFunc(time.Second, func() { close(hold) })
		p.WaitGone(t, time.Minute)
		if d := time.Since(start); d < time.Second {
			t.Errorf("came back after %v", d)
		}
	})
}

func TestWorks(t *testing.T) {
	t.Parallel()
	const (
		tea     = "charm.land/bubbletea/v2."
		yugao   = "github.com/amasok/yugao/internal/"
		at      = "\n\t/x.go:1 +0x1\n"
		command = "created by " + tea + "(*Program).handleCommands.func1 in goroutine 9" + at
		inBatch = "created by " + tea + "(*Program).execBatchMsg in goroutine 9" + at
		wait    = "goroutine 7 [sync.WaitGroup.Wait]:\nsync.runtime_SemacquireWaitGroup(0x1)" + at + "sync.(*WaitGroup).Wait(0x1)" + at
	)
	for name, tc := range map[string]struct {
		trace string
		want  bool
	}{
		"ours":                    {"goroutine 7 [select]:\n" + yugao + "app.(*Cross).peek.func2()" + at + "created by " + yugao + "app.(*Cross).peek in goroutine 8" + at, true},
		"a command not begun":     {"goroutine 7 [runnable]:\n" + command, true},
		"a timer":                 {"goroutine 7 [chan receive]:\n" + tea + "Tick.func1()" + at + tea + "(*Program).handleCommands.func1.1()" + at + command, false},
		"a timer inlined, in one": {"goroutine 7 [chan receive]:\n" + yugao + "tui.(*Model).tick.Tick.func2()" + at + yugao + "tui.(*CrossModel).wrap.func1()" + at + inBatch, false},
		"a batch waiting":         {wait + tea + "(*Program).execBatchMsg(0x1)" + at + tea + "(*Program).execBatchMsg.func1()" + at + inBatch, false},
		"a command waiting":       {wait + yugao + "app.(*Cross).Rows(0x1)" + at + tea + "(*Program).execBatchMsg.func1()" + at + inBatch, true},
		"another module's":        {"goroutine 7 [chan receive]:\ndatabase/sql.(*DB).connectionOpener(0x1)" + at + "created by database/sql.OpenDB in goroutine 8" + at, false},
	} {
		if got := works(tc.trace); got != tc.want {
			t.Errorf("%s: %v\n%s", name, got, tc.trace)
		}
	}
}
