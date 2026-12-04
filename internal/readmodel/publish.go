package readmodel

import (
	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/termsafe"
)

// PublishCommit is a commit the push sends. Unreviewed: it came after the head the agent
// last asked the user to review.
type PublishCommit struct {
	OID        string `json:"oid"`
	Subject    string `json:"subject"`
	Unreviewed bool   `json:"unreviewed"`
}

// PublishPreview is what the confirmation screen shows (design.md 3.7): the values the
// user approves, and what to know before.
type PublishPreview struct {
	ChangeID     string          `json:"change_id"`
	Repo         string          `json:"repo"` // owner/name
	RepoID       string          `json:"repo_id"`
	Viewer       string          `json:"viewer"` // login
	ViewerID     string          `json:"viewer_id"`
	Remote       string          `json:"remote"`
	PushURL      string          `json:"push_url"`
	RemoteHas    bool            `json:"remote_has_branch"` // the head branch is on the remote (the push moves it on)
	RemoteOID    string          `json:"remote_oid,omitempty"`
	Base         string          `json:"base"`
	BaseOID      string          `json:"base_oid"` // refs/remotes/<remote>/<base>
	BaseRef      string          `json:"base_ref"` // <remote>/<base>
	Head         string          `json:"head"`
	HeadOID      string          `json:"head_oid"`
	Title        string          `json:"title"`
	Body         string          `json:"body"`
	Draft        bool            `json:"draft"`
	Commits      []PublishCommit `json:"commits"`
	Unresolved   int             `json:"unresolved"`
	Unreviewed   int             `json:"unreviewed"`
	UnreviewedOf string          `json:"unreviewed_of"` // the head last asked to review (or the start)
	Warnings     []string        `json:"warnings"`      // the base's, and what else to know
	Reapprove    bool            `json:"reapprove"`
	Changed      []string        `json:"changed,omitempty"` // what changed since the approval approved again
}

// PublishOp is one operation of a change's latest approval, as the overview shows it.
type PublishOp struct {
	ID       string `json:"id"`
	Kind     string `json:"kind"`
	State    string `json:"state"`
	Verify   bool   `json:"verify"`
	Attempts int    `json:"attempts"`
	Message  string `json:"message,omitempty"`
	Warning  string `json:"warning,omitempty"`
	PRNumber int    `json:"pr_number,omitempty"`
	PRURL    string `json:"pr_url,omitempty"`
	Draft    bool   `json:"draft,omitempty"`
}

// FromOps shows the operations of an approval.
func FromOps(ops []outbox.Op) []PublishOp {
	out := make([]PublishOp, 0, len(ops))
	for _, o := range ops {
		p := PublishOp{ID: o.ID, Kind: string(o.Kind), State: string(o.State), Verify: o.Verify, Attempts: o.Attempts,
			Message: termsafe.String(o.Result.Message), Warning: termsafe.String(o.Result.Warning),
			PRNumber: o.Result.Number, PRURL: termsafe.String(o.Result.URL)}
		if o.Create != nil {
			p.Draft = o.Create.Draft
		}
		out = append(out, p)
	}
	return out
}

// SendResult is what one send of the outbox did.
type SendResult struct {
	Sent     int    `json:"sent"`      // operations done
	PRNumber int    `json:"pr_number"` // the pull request made (or found), 0 when none
	PRURL    string `json:"pr_url,omitempty"`
	Stopped  string `json:"stopped,omitempty"` // why an operation did not go on (held, failed, waiting)
	Busy     bool   `json:"busy,omitempty"`    // another process was sending
}
