package tui

import (
	"testing"

	"github.com/amasok/yugao/internal/readmodel"
)

// The user's putting the stack out, or in, on the screen of several layers stays through the
// screen being read again any number of times, however the agent's proposal changes between.
func TestAttackPublishLayersChoiceOutlivesProposals(t *testing.T) {
	t.Parallel()
	none := readmodel.StackAdvice{Choice: "none"}
	for name, tc := range map[string]struct {
		keys   []string                // pressed on the first reading
		advice []readmodel.StackAdvice // of each reading
		want   bool
	}{
		"taken out, then none proposed, then taken away": {keys: []string{"s"}, advice: []readmodel.StackAdvice{{}, none, {}}},
		"put in, read again, taken away, proposed again": {keys: []string{"s"}, advice: []readmodel.StackAdvice{none, none, {}, none}, want: true},
		"out and in again, then none proposed":           {keys: []string{"s", "s"}, advice: []readmodel.StackAdvice{{}, none, none}, want: true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			var now readmodel.StackAdvice
			rec := &layersRec{edit: func(pv *readmodel.PublishPreview) {
				pv.Stack.Advice, pv.Stack.Stack = now, !now.Used()
			}}
			now = tc.advice[0]
			m := layersModel(t, 120, 45, rec)
			see(m, tc.keys...)
			if got := pubOf(m).st.on; got != tc.want {
				t.Fatalf("after %v: in = %v", tc.keys, got)
			}
			for i, a := range tc.advice[1:] {
				now = a
				hand(m, msgsOf(m.prepare(false, m.keepPub(), "")))
				screenOf(m)
				if got := pubOf(m).st.on; got != tc.want {
					t.Errorf("reading %d (%+v): in = %v, the user chose %v", i+2, a, got, tc.want)
				}
			}
		})
	}
}
