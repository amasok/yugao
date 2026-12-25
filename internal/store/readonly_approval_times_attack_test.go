//go:build !windows

package store

import (
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/review"
)

// Values of updated_at that pass the SQL's check of a time's form but are no time Go reads:
// they sort after every real time, so max() would take one and hide the other drafts'
// (openspec/changes/archive/2026-12-25-approval-times design.md 3 章: a value not of the form is as none).
func TestApprovalDraftTimesUnreadableDoesNotHide(t *testing.T) {
	t.Parallel()
	for name, value := range map[string]string{
		"a day the month lacks": `'9999-02-30T00:00:00.000000000Z'`,
		"no seconds":            `'9999-12-31T00:00Z'`,
		"a NUL and more":        `'9999-12-31T00:00:00Z' || char(0) || 'xZ'`,
		"hour 24":               `'9999-12-31T24:00:00Z'`,
		"a space before Z":      `'9999-12-31T00:00:00 Z'`,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			c := timesStore(t)
			rawExec(t, c, `UPDATE gh_replies SET updated_at = `+value+` WHERE id = 'rp2'`)
			wantTimes(t, c, name, atOf(9), atOf(2))
		})
	}
}

// Values a person or a sandbox may write that are times: read as such, without stopping.
func TestApprovalDraftTimesReadable(t *testing.T) {
	t.Parallel()
	for value, want := range map[string]time.Time{
		`'2026-12-20T00:00:00Z'`:     time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC),
		`'9999-12-31T23:59:59.999Z'`: time.Date(9999, 12, 31, 23, 59, 59, 999e6, time.UTC),
	} {
		c := timesStore(t)
		rawExec(t, c, `UPDATE gh_replies SET updated_at = `+value+` WHERE id = 'rp2'`)
		d := readCandidates(t, c)[apC1].Drafts
		if !d.UpdatedAtSeen.Equal(want) || !d.UpdatedAt.Equal(want) || d.Waiting != 2 || d.Accepted != 1 {
			t.Errorf("%s: %+v, want %s", value, d, want)
		}
	}
}

// A proposal's time of no form is as no proposal, and the drafts of the change and their
// times are still read.
func TestApprovalProposedAtShapes(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		value string
		want  time.Time // zero: none
	}{
		"as the store writes": {`'2026-12-05T01:02:03.000000004Z'`, time.Date(2026, 12, 5, 1, 2, 3, 4, time.UTC)},
		"no nanoseconds":      {`'2026-12-05T01:02:03Z'`, time.Date(2026, 12, 5, 1, 2, 3, 0, time.UTC)},
		"a zone":              {`'2026-12-05T10:02:03+09:00'`, time.Date(2026, 12, 5, 1, 2, 3, 0, time.UTC)},
		"far ahead":           {`'9999-12-31T00:00:00Z'`, time.Date(9999, 12, 31, 0, 0, 0, 0, time.UTC)},
		"a number":            {`99999999999`, time.Time{}},
		"a blob of no time":   {`x'00ff1b'`, time.Time{}},
		"long":                {`'2026-12-05T01:02:03.' || replace(hex(zeroblob(4096)), '0', '1') || 'Z'`, time.Time{}},
		"empty":               {`''`, time.Time{}},
		"no time":             {`'zzzz'`, time.Time{}},
	} {
		c := timesStore(t)
		rawExec(t, c, `INSERT INTO review_proposals (change_id, event, send_mode, reason, head_oid, proposed_by, proposed_at)
  VALUES ('`+apC1+`','`+review.EventComment+`','','r','`+oid("a")+`','agent:cli',`+tc.value+`)`)
		got := readCandidates(t, c)[apC1]
		if got.HasProposal == tc.want.IsZero() || !got.Proposal.ProposedAt.Equal(tc.want) {
			t.Errorf("%s: has %v at %s, want %s", name, got.HasProposal, got.Proposal.ProposedAt, tc.want)
		}
		wantTimes(t, c, name, atOf(9), atOf(3))
	}
}
