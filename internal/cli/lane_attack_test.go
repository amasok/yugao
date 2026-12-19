package cli

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
)

// Attacks on how the lane shows in the text of approval list and approval show (#221,
// openspec/changes/archive/2026-12-19-approval-lane design.md 5.2).

func laneItem(id string, lane review.Lane) readmodel.ApprovalItem {
	return readmodel.ApprovalItemOf(readmodel.ApprovalItemIn{Scope: "acme/api", ChangeID: id, Kind: readmodel.ScreenPublish,
		Summary: "title " + id, CreatedBy: "agent:cli", CreatedAt: time.Date(2026, 12, 19, 10, 0, 0, 0, time.UTC), Lane: lane})
}

func listText(items ...readmodel.ApprovalItem) string {
	var b bytes.Buffer
	writeApprovalList(&b, i18n.En, readmodel.ApprovalListOf(readmodel.StatusFolder, time.Now(), "", items,
		[]readmodel.ApprovalListRepo{{Scope: "acme/api", Status: readmodel.CrossOK, Approvals: len(items)}}, 0), "")
	return b.String()
}

// The lane's tag is [lane] before the screen's name, only when an item has one; the items
// without one are padded to line up with it; a lane not of its form (a store written
// directly) never shows.
func TestAttackListTextShowsTheLaneTag(t *testing.T) {
	out := listText(laneItem("chg_a", "prj-security"), laneItem("chg_b", ""), laneItem("chg_c", "-x"), laneItem("chg_d", "\x1b[31m"))
	if !strings.Contains(out, "[prj-security]") {
		t.Errorf("no tag:\n%s", out)
	}
	if strings.Contains(out, "[-x]") || strings.ContainsAny(out, "\x1b") || strings.Count(out, "[") != 1 {
		t.Errorf("a lane not of its form shows:\n%q", out)
	}
	// The screen's column starts at the same place on every line.
	col, n := -1, 0
	for _, ln := range strings.Split(out, "\n") {
		i := strings.Index(ln, "title chg_")
		if i < 0 {
			continue
		}
		n++
		if col == -1 {
			col = i
		} else if i != col {
			t.Errorf("columns are not aligned (%d vs %d):\n%s", i, col, out)
		}
	}
	if n != 4 {
		t.Errorf("%d item lines:\n%s", n, out)
	}
	if plain := listText(laneItem("chg_a", ""), laneItem("chg_b", "")); strings.Contains(plain, "[") {
		t.Errorf("a tag with no lane:\n%s", plain)
	}
}

// approval show's head carries the change's lane, and the JSON always has the key.
func TestAttackShowHeadAndJSONLane(t *testing.T) {
	a := readmodel.Approval{Status: readmodel.ApprovalOK, Change: &readmodel.ApprovalChange{Head: "feat/x", Base: "main"}, Lane: "prj-a"}
	var b bytes.Buffer
	writeApproval(&b, i18n.En, a)
	if head := strings.SplitN(b.String(), "\n", 2)[0]; !strings.HasPrefix(head, "lane prj-a  feat/x → main") {
		t.Errorf("head (the lane first, #224): %q", head)
	}
	// With a PR, the lane stays before it (approval list and the TUI's order).
	a.Change.PRNumber = 7
	b.Reset()
	writeApproval(&b, i18n.En, a)
	if head := strings.SplitN(b.String(), "\n", 2)[0]; head != "lane prj-a  feat/x → main  PR #7" {
		t.Errorf("head with a PR: %q", head)
	}
	a.Change.PRNumber = 0
	a.Lane = ""
	b.Reset()
	writeApproval(&b, i18n.En, a)
	if strings.Contains(b.String(), "lane ") {
		t.Errorf("a lane shown for none: %q", b.String())
	}
	js, err := json.Marshal(laneItem("chg_a", ""))
	if err != nil || !strings.Contains(string(js), `"lane":""`) {
		t.Errorf("item json: %s (%v)", js, err)
	}
}
