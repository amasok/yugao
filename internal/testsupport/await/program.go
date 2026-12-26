package await

import (
	"context"
	"fmt"
	"regexp"
	"runtime/pprof"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// Program is a Bubble Tea program run by a test, known by a label that every goroutine it
// begins has, and every one those begin: also the ones left behind by what began them (a
// reading given up on), which nothing tells of. They may still write into the test's
// temporary folders, so the test must not end before them (#127).
type Program struct{ label string }

const programLabel = "yugao-test-program"

var programs atomic.Int64

// StartProgram runs start, which begins the program.
func StartProgram(start func()) *Program {
	id := fmt.Sprintf("p%dq", programs.Add(1)) // (no id is the beginning of another)
	pprof.Do(context.Background(), pprof.Labels(programLabel, id), func(context.Context) { start() })
	return &Program{label: id}
}

// WaitGone waits until nothing the program began is left, for limit at most, and then fails
// with the traces of what is. Call it once the program has ended and its context is canceled.
// The timers (tea.Tick) are not waited for: they do nothing once the program has ended.
func (p *Program) WaitGone(tb testing.TB, limit time.Duration) {
	tb.Helper()
	var left []string
	if !PollFor(limit, func() bool { left = p.left(); return len(left) == 0 }) {
		tb.Errorf("what the program began has not ended %v after it:\n\n%s", limit, strings.Join(left, "\n\n"))
	}
}

// left are the traces of the program's goroutines that run this module's code or a command,
// one not begun yet too.
func (p *Program) left() []string {
	var out []string
	for g := range strings.SplitSeq(traces(), "\n\n") {
		head, _, _ := strings.Cut(g, "\n")
		if strings.Contains(head, programLabel) && strings.Contains(head, p.label) && works(g) {
			out = append(out, g)
		}
	}
	return out
}

var (
	// ours is a function of this module, or a goroutine Bubble Tea began for a command (which
	// has no function of ours before the command runs).
	ours = regexp.MustCompile(`(?m)^(created by )?github\.com/amasok/yugao/|^created by charm\.land/bubbletea/`)
	// timer is the function of tea.Tick and tea.Every, inlined into their caller or not.
	timer = regexp.MustCompile(`(?m)^\S+\.(Tick|Every)\.func\d+\(`)
	// batch is Bubble Tea waiting for the commands of a batch: they have goroutines of their own.
	batch = regexp.MustCompile(`^goroutine .*\n((sync|internal/\S+)\..*\n\t.*\n)+charm\.land/bubbletea/v2\.\(\*Program\)\.execBatchMsg\(`)
)

func works(g string) bool {
	return ours.MatchString(g) && !timer.MatchString(g) && !batch.MatchString(g)
}
