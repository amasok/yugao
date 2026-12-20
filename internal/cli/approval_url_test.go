package cli

import (
	"fmt"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
)

// approval show's text lists the record's URLs under the record's line, ten at most, and
// how many are stacked (openspec/changes/archive/2026-12-18-hub-feed design.md 1.4).
func TestApprovalTextShowsRecordedPlaces(t *testing.T) {
	t.Parallel()
	r := &readmodel.ApprovalRecorded{Kind: "respond_pr", Fingerprint: "0123456789abcdef"}
	r.Ops = append(r.Ops, readmodel.ApprovalRecordedOp{Op: "push_branch", State: "done"})
	for i := range 12 {
		r.Ops = append(r.Ops, readmodel.ApprovalRecordedOp{Op: "reply_thread", State: "done",
			URL: fmt.Sprintf("https://github.com/acme/api/pull/42#discussion_r%d", i+1)})
	}
	r.Ops = append(r.Ops, readmodel.ApprovalRecordedOp{Op: "comment_pr", State: "done", Pending: true},
		readmodel.ApprovalRecordedOp{Op: "review_thread", State: "done", Pending: true})
	a := readmodel.Approval{Status: readmodel.ApprovalOK, Change: &readmodel.ApprovalChange{}, Recorded: r}
	for _, tc := range []struct {
		l    i18n.Lang
		want []string
	}{
		{i18n.Ja, []string{"  返信 https://github.com/acme/api/pull/42#discussion_r1\n",
			"  返信 https://github.com/acme/api/pull/42#discussion_r10\n", "  ほか 2 件\n",
			"  保留中のレビューに積んだもの 2 件 (提出すると URL が出ます)\n"}},
		{i18n.En, []string{"  replied https://github.com/acme/api/pull/42#discussion_r1\n", "  2 more\n",
			"  2 items stacked on the pending review (submit it to get their URLs)\n"}},
	} {
		var b strings.Builder
		writeApproval(&b, tc.l, a)
		out := b.String()
		for _, w := range tc.want {
			if !strings.Contains(out, w) {
				t.Errorf("%v: no %q in\n%s", tc.l, w, out)
			}
		}
		if strings.Contains(out, "discussion_r11") || strings.Count(out, "https://") != 10 {
			t.Errorf("%v: more than 10 URLs:\n%s", tc.l, out)
		}
		last := map[i18n.Lang]string{i18n.Ja: "最後の承認", i18n.En: "Last approval"}[tc.l]
		if i := strings.Index(out, last); i < 0 || strings.Index(out, "https://") < i {
			t.Errorf("%v: the URLs are not under the record's line:\n%s", tc.l, out)
		}
	}
	// One stacked, in English: the singular.
	one := &readmodel.ApprovalRecorded{Kind: "review_pr", Ops: []readmodel.ApprovalRecordedOp{{Op: "review_thread", State: "done", Pending: true}}}
	var b strings.Builder
	writeApproval(&b, i18n.En, readmodel.Approval{Status: readmodel.ApprovalOK, Change: &readmodel.ApprovalChange{}, Recorded: one})
	if !strings.Contains(b.String(), "  1 item stacked on the pending review (submit it to get its URL)\n") {
		t.Errorf("one stacked:\n%s", b.String())
	}
}
