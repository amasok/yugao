package wire

import (
	"encoding/json"
	"testing"

	"github.com/amasok/yugao/internal/readmodel"
)

// Without --reviews (get_status without reviews: true) the summaries have no count of
// GitHub's, and GitHub is not asked for them, by the CLI's status and by the MCP's.
func TestStatusSummaryWithoutReviewsAsksNothing(t *testing.T) {
	t.Parallel()
	x := newReviewsFx(t)
	before := x.asked() // the fixture's own publishing

	check := func(who string, st readmodel.Status) {
		t.Helper()
		if len(st.Repos) != 1 || st.Repos[0].Summary == nil {
			t.Fatalf("%s: repos %+v", who, st.Repos)
		}
		b, _ := json.Marshal(st.Repos[0].Summary)
		var m map[string]any
		if err := json.Unmarshal(b, &m); err != nil {
			t.Fatal(err)
		}
		for _, k := range []string{"asks", "asks_you", "mine", "planned"} {
			if _, ok := m[k]; ok {
				t.Errorf("%s: %q in %s", who, k, b)
			}
		}
	}

	cli, err := OpenStatus(ctx, x.f.repo.Dir, append([]Option{WithEnv(tenv(t))}, x.opts(x.state(t), WithStatusReviews())...)...)
	if err != nil {
		t.Fatal(err)
	}
	st, err := cli.Read(ctx)
	if err != nil {
		t.Fatal(err)
	}
	check("cli", st)

	svc, err := OpenMCP(ctx, x.f.repo.Dir, append([]Option{WithEnv(tenv(t))}, x.opts(x.state(t))...)...)
	if err != nil {
		t.Fatal(err)
	}
	defer svc.Close()
	st, err = svc.Status.Read(ctx)
	if err != nil {
		t.Fatal(err)
	}
	check("mcp", st)

	if n := x.asked(); n != before {
		t.Errorf("GitHub asked %d more times", n-before)
	}
}
