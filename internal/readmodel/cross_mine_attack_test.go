package readmodel

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/review"
)

// What the dashboard's preview reads of GitHub (#362) adds nothing to the row's JSON
// (status --json and the MCP's), and its values are checked.
func TestCrossRowMineGitHubAttack(t *testing.T) {
	t.Parallel()
	oid := strings.Repeat("a", 40)
	c := review.CrossChange{ID: "chg_01J00000000000000000000001"}
	bare, err := json.Marshal(CrossRowOf("r", c))
	if err != nil {
		t.Fatal(err)
	}
	c.HeadOID, c.PRHeadOID = oid, oid
	c.ChangesBy = []string{"a\x1b[2J", "ねこ", "one", "two", "three", "four"}
	c.NewBy, c.NewAt = "x y", time.Unix(1_700_000_000, 0)
	row := CrossRowOf("r", c)
	full, err := json.Marshal(row)
	if err != nil {
		t.Fatal(err)
	}
	if string(full) != string(bare) {
		t.Errorf("the JSON changed:\n%s\n%s", bare, full)
	}
	var names []string
	for _, s := range row.ChangesBy {
		names = append(names, s.String())
	}
	if got := strings.Join(names, ","); got != "one,two,three" || row.NewBy.String() != "" || row.Heads != HeadsSame {
		t.Errorf("asked by %q, new by %q, heads %d", got, row.NewBy, row.Heads)
	}
	for _, h := range [][2]string{{"", oid}, {oid, ""}, {"", ""}, {oid, "abc"}, {strings.Repeat("g", 40), oid}} {
		c.HeadOID, c.PRHeadOID = h[0], h[1]
		if got := CrossRowOf("r", c).Heads; got != HeadsUnknown {
			t.Errorf("heads %q: %d, want unknown", h, got)
		}
	}
	c.HeadOID, c.PRHeadOID = oid, strings.Repeat("b", 40)
	if got := CrossRowOf("r", c).Heads; got != HeadsDiffer {
		t.Errorf("other heads: %d", got)
	}
}
