package app

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// What is under a layer is followed to the trunk, past the layer it branches off and past
// where a long stack is cut for the screen (M2); a ring ends.
func TestDownFrom(t *testing.T) {
	t.Parallel()
	id := func(n int) string { return fmt.Sprintf("chg_%026d", n) }
	entry := func(n int, head, base string) readmodel.StackEntry {
		return readmodel.StackEntry{Mine: true, Node: review.StackNode{ChangeID: id(n), Head: head, Base: base}}
	}
	line := func(n int) []readmodel.StackEntry { // 1 is into main
		out := []readmodel.StackEntry{entry(1, "b1", "main")}
		for i := 2; i <= n; i++ {
			out = append(out, entry(i, fmt.Sprint("b", i), fmt.Sprint("b", i-1)))
		}
		return out
	}
	down := func(from int) (ids []string) {
		for i := from; i > 0; i-- {
			ids = append(ids, id(i))
		}
		return ids
	}
	for name, tc := range map[string]struct {
		entries []readmodel.StackEntry
		from    string
		want    []string
		trunk   string
	}{
		"a line":                {line(3), id(3), down(3), "main"},
		"from the middle":       {line(3), id(2), down(2), "main"},
		"in none":               {line(1), id(1), nil, ""},
		"a branch off":          {append(line(3), entry(4, "z2", "b2")), id(4), append([]string{id(4)}, down(2)...), "main"},
		"a branch off a branch": {append(line(3), entry(4, "z2", "b2"), entry(5, "z3", "z2"), entry(6, "z4", "z2")), id(6), append([]string{id(6), id(4)}, down(2)...), "main"},
		"one over the cut":      {line(review.MaxStackLayers + 1), id(review.MaxStackLayers + 1), down(review.MaxStackLayers + 1), "main"},
		"some over the cut":     {line(review.MaxStackLayers + 3), id(review.MaxStackLayers + 3), down(review.MaxStackLayers + 3), "main"},
		"cut twice":             {line(2*review.MaxStackLayers + 2), id(2*review.MaxStackLayers + 2), down(2*review.MaxStackLayers + 2), "main"},
	} {
		layers, trunk := downFrom(tc.entries, tc.from)
		var got []string
		for _, l := range layers {
			got = append(got, l.ChangeID)
		}
		if !slices.Equal(got, tc.want) || trunk.String() != tc.trunk {
			t.Errorf("%s: %q on %q\nwant %q", name, got, trunk, tc.want)
		}
	}
	ring := []readmodel.StackEntry{entry(1, "a", "c"), entry(2, "b", "a"), entry(3, "c", "b")}
	for n := 1; n <= 3; n++ {
		if layers, _ := downFrom(ring, id(n)); len(layers) > 4 {
			t.Errorf("a ring from %d: %d layers", n, len(layers))
		}
	}
}

// Only what stopped with a stack of GitHub's keeps the choice.
func TestKeepsStack(t *testing.T) {
	t.Parallel()
	op := func(stack bool) outbox.Op {
		return outbox.Op{PublishStack: &outbox.PublishStackPayload{Stack: stack, Layers: []outbox.PublishLayer{{ChangeID: "chg_a"}, {ChangeID: "chg_b"}}}}
	}
	for name, tc := range map[string]struct {
		stuck []outbox.Op
		id    review.ChangeID
		want  bool
	}{
		"stacked":         {[]outbox.Op{op(true)}, "chg_b", true},
		"not stacked":     {[]outbox.Op{op(false)}, "chg_b", false},
		"another change":  {[]outbox.Op{op(true)}, "chg_c", false},
		"a publish_pr":    {[]outbox.Op{{Kind: outbox.KindPush}}, "chg_b", false},
		"nothing stopped": {nil, "chg_b", false},
	} {
		if got := keepsStack(opsState{stuck: tc.stuck}, tc.id); got != tc.want {
			t.Errorf("%s: %v", name, got)
		}
	}
}

// Whether the row of the stack is in at first (openspec/changes/archive/2026-12-26-stack-add-one design.md 2.3).
func TestStackFirst(t *testing.T) {
	t.Parallel()
	stopped := func(stack bool) outbox.Op {
		return outbox.Op{ApprovalKind: outbox.ApprovalPublishStack, PublishStack: &outbox.PublishStackPayload{Stack: stack, Layers: []outbox.PublishLayer{{ChangeID: "chg_a"}}}}
	}
	plain := outbox.Op{ApprovalKind: outbox.ApprovalPublish, Kind: outbox.KindCreatePR}
	with := func(n int) []readmodel.PublishWith { return make([]readmodel.PublishWith, n) }
	advice := func(choice, why string) readmodel.StackAdvice {
		return readmodel.StackAdvice{Choice: choice, Why: termsafe.TextOf(why)}
	}
	for name, tc := range map[string]struct {
		st    readmodel.PublishStack
		stuck []outbox.Op
		want  bool
	}{
		// An agent's proposal that fits is asked before the table, after the user's choice.
		"a new one, proposed":               {st: readmodel.PublishStack{With: with(1), Advice: advice("new", "")}, want: true},
		"a new one, proposed but moved":     {st: readmodel.PublishStack{With: with(1), Advice: advice("new", "moved")}},
		"on the top, proposed none":         {st: readmodel.PublishStack{AddTo: 9, With: with(1), Advice: advice("none", "")}},
		"on the top, none that is moved":    {st: readmodel.PublishStack{AddTo: 9, With: with(1), Advice: advice("none", "moved")}, want: true},
		"proposed new, stopped without":     {st: readmodel.PublishStack{With: with(1), Advice: advice("new", "")}, stuck: []outbox.Op{stopped(false)}},
		"proposed new, stopped as one":      {st: readmodel.PublishStack{With: with(1), Advice: advice("new", "")}, stuck: []outbox.Op{plain}},
		"proposed none, stopped in a stack": {st: readmodel.PublishStack{AddTo: 9, With: with(1), Advice: advice("none", "")}, stuck: []outbox.Op{stopped(true)}, want: true},

		"on the top":                      {st: readmodel.PublishStack{AddTo: 9, With: with(1)}, want: true},
		"on one further down":             {st: readmodel.PublishStack{AddTo: 9, With: with(2)}},
		"a new one":                       {st: readmodel.PublishStack{With: with(1)}},
		"a new one, stopped with it":      {st: readmodel.PublishStack{With: with(1)}, stuck: []outbox.Op{stopped(true)}, want: true},
		"on the top, stopped without":     {st: readmodel.PublishStack{AddTo: 9, With: with(1)}, stuck: []outbox.Op{stopped(false)}},
		"on the top, stopped as one":      {st: readmodel.PublishStack{AddTo: 9, With: with(1)}, stuck: []outbox.Op{plain}},
		"the last that stopped is asked":  {st: readmodel.PublishStack{With: with(1)}, stuck: []outbox.Op{plain, stopped(true)}, want: true},
		"one stopped of another's layers": {st: readmodel.PublishStack{AddTo: 9, With: with(1)}, stuck: []outbox.Op{{PublishStack: &outbox.PublishStackPayload{}}}, want: true},
	} {
		got, chosen := stackFirst(tc.st, "chg_a", tc.stuck)
		if got != tc.want {
			t.Errorf("%s: %v", name, got)
		}
		if want := len(tc.stuck) > 0 && !strings.HasPrefix(name, "one stopped"); chosen != want {
			t.Errorf("%s: the user's choice = %v", name, chosen)
		}
	}
}

// Only what stopped with its stack alone left is out of an answer's way: one on its way, or
// tried again by itself, is still waited for (design.md 5.3).
func TestForRespond(t *testing.T) {
	t.Parallel()
	op := func(state outbox.State, made int, stack bool) outbox.Op {
		return outbox.Op{ID: "op_a", ApprovalID: "ap_a", ApprovalKind: outbox.ApprovalPublishStack, State: state, Result: outbox.Result{Made: made},
			PublishStack: &outbox.PublishStackPayload{Stack: stack, Layers: make([]outbox.PublishLayer, 2)}}
	}
	for name, tc := range map[string]struct {
		o   outbox.Op
		out bool
	}{
		"failed":                {op(outbox.Failed, 2, true), true},
		"held":                  {op(outbox.Held, 2, true), true},
		"to be sent":            {op(outbox.Pending, 2, true), false},
		"being sent":            {op(outbox.Sending, 2, true), false},
		"a layer not made":      {op(outbox.Failed, 1, true), false},
		"not asked for a stack": {op(outbox.Failed, 2, false), false},
	} {
		s := opsStateOf([]outbox.Op{tc.o})
		got := s.forRespond()
		if (len(got.all) == 0) != tc.out || got.blocking != s.blocking {
			t.Errorf("%s: %+v", name, got)
		}
	}
}

// saysOfItself is an error of a call, whose own words are not for a log.
type saysOfItself struct{}

func (saysOfItself) Error() string    { return "secret words" }
func (saysOfItself) LogCause() string { return "HTTP 502\nx" }

// A log keeps which error it was, and none of the words of GitHub or the system.
func TestCauseForLog(t *testing.T) {
	t.Parallel()
	for want, err := range map[string]error{
		i18n.Message(i18n.Ja, outbox.ErrOffline): fmt.Errorf("%w: secret words", outbox.ErrOffline),
		"HTTP 502":                               fmt.Errorf("secret words: %w", saysOfItself{}),
		"*errors.errorString":                    errors.New("secret words"),
		"context deadline exceeded":              fmt.Errorf("secret words: %w", context.DeadlineExceeded),
	} {
		if got := causeForLog(i18n.Ja, err).String(); !strings.HasPrefix(got, want) || strings.Contains(got, "secret") {
			t.Errorf("%q, want %q", got, want)
		}
	}
}
