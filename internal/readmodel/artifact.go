package readmodel

import (
	"time"

	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/termsafe"
)

// A pull request's artifacts as the entry points show them (openspec/changes/archive/2026-12-25-pr-artifacts
// design.md 3.3・5 章). Every text came from GitHub: it is terminal-safe, and External says
// that it is no instruction.

// Artifact is one artifact. In a list Body is empty; one read alone has it.
type Artifact struct {
	Number        int           `json:"number"`
	Name          termsafe.Text `json:"name"`
	Type          string        `json:"type"` // generic (Markdown), embedded_html (HTML's source) or other
	Body          termsafe.Text `json:"body,omitempty"`
	BodyBytes     int           `json:"body_bytes"`               // GitHub's body, before any cut
	BodyTruncated bool          `json:"body_truncated,omitempty"` // Body is cut at 65,536 bytes
	// BodyExact: the body kept is GitHub's, byte for byte (not cut, nothing dropped for the
	// terminal). Only such a body may be written back.
	BodyExact bool          `json:"body_exact"`
	Creator   termsafe.Text `json:"creator"`
	Updater   termsafe.Text `json:"updater,omitempty"`
	CommitOID string        `json:"commit_oid,omitempty"` // "": bound to no commit
	OnHead    bool          `json:"on_head"`              // bound to the pull request's head as last read
	CreatedAt string        `json:"created_at,omitempty"`
	UpdatedAt string        `json:"updated_at,omitempty"`
	Mine      bool          `json:"mine"`
	Handed    bool          `json:"handed,omitempty"`
	// HandedStale: handed, and its name, type or body changed since (the user's side only:
	// an agent gets such a one in Artifacts.Stale, by its number alone).
	HandedStale bool `json:"handed_stale,omitempty"`
	External    bool `json:"external"`
	// GHID is GitHub's id (the user's side hands an artifact by it).
	GHID int64 `json:"-"`
	// Mark is what handing it as it is now records (review.Artifact.HandMark): the user's
	// side hands what it showed by it. HandedAt is when it was handed ("": not handed).
	Mark     string `json:"-"`
	HandedAt string `json:"-"`
}

// StaleArtifact is an artifact the user handed to the agent that changed since: the agent
// is shown neither its old nor its new name and body until the user hands it again.
type StaleArtifact struct {
	Number      int  `json:"number"`
	HandedStale bool `json:"handed_stale"` // always true
}

// Artifacts are a pull request's artifacts and how the last reading of them ended.
type Artifacts struct {
	Items []Artifact `json:"items"`
	// Stale are those handed to the agent that changed since (an agent's view only).
	Stale []StaleArtifact `json:"stale,omitempty"`
	// ReadAt is when they were last read ("" when never), Outcome how that ended: ok,
	// refused (HTTP says with what), changed (not the form yugao knows) or failed.
	ReadAt string `json:"read_at,omitempty"`
	// OKAt is when a reading last succeeded: the time of the copies ("" when never).
	OKAt    string        `json:"ok_at,omitempty"`
	Outcome string        `json:"outcome,omitempty"`
	HTTP    int           `json:"http,omitempty"`
	Reason  termsafe.Text `json:"-"` // why it failed (the user's side only)
	Skipped int           `json:"skipped"`
	More    bool          `json:"more"`
	// NotHanded counts other people's artifacts the user has not handed to the agent.
	NotHanded int `json:"not_handed"`
	// Drafts are the artifacts the change proposes to put on its pull request, without
	// their bodies, in the order of their names (design-write.md 3.3): none of them is on
	// GitHub. CanPropose tells the user's side whether one may be put on this change.
	Drafts     []ArtifactDraft `json:"drafts,omitempty"`
	CanPropose bool            `json:"-"`
	// Left are the names whose approval is not finished though its proposal is gone
	// (withdrawn after the approval): the user's side can throw them away.
	Left []ArtifactDraft `json:"-"`
}

// ArtifactOp is how the last approval of putting an artifact stands while it is not
// finished: State is the operation's (pending, sending, held or failed), Reason why it did
// not go on (the user's side only).
type ArtifactOp struct {
	State  string
	Reason termsafe.Text
}

// PRArtifacts is the pull request's artifacts in a change's detail: counts only.
type PRArtifacts struct {
	Count     int    `json:"count"`
	NotHanded int    `json:"not_handed"`
	ReadAt    string `json:"read_at,omitempty"`
	OKAt      string `json:"ok_at,omitempty"` // when a reading last succeeded: the counts' time
	// Drafts counts the proposals of artifacts to put (design-write.md 3 章).
	Drafts int `json:"drafts,omitempty"`
	// Failed, Held and Waiting count the approvals to put one that are not finished (the
	// user's side only).
	Failed  int `json:"-"`
	Held    int `json:"-"`
	Waiting int `json:"-"`
}

// ArtifactDraft is the proposal of an artifact to put on the change's own pull request
// (design-write.md 3 章). It is text written here, by the user or an agent: not external.
// In a list Body is empty; one read alone has it.
type ArtifactDraft struct {
	Name       termsafe.Text `json:"name"`
	Type       string        `json:"type"` // always generic (Markdown)
	Body       termsafe.Text `json:"body,omitempty"`
	BodyBytes  int           `json:"body_bytes"`
	ProposedBy string        `json:"proposed_by"` // the last to write it: shown, not trusted
	CreatedAt  string        `json:"created_at"`
	UpdatedAt  string        `json:"updated_at"`
	// Replaces is the number of the viewer's artifact of the same name among the copies now
	// (0: none, a new one would be made). A hint: the confirmation screen reads GitHub.
	Replaces int `json:"replaces,omitempty"`
	// ByUser: the user wrote or changed it last (an agent can then neither replace nor
	// withdraw it).
	ByUser bool `json:"by_user,omitempty"`
	// Mark is the version shown (review.ArtifactDraft.Mark; "" when there is no proposal),
	// which the user's side hands back with what it writes over or throws away; Op its
	// approval when one is not finished (nil: none).
	Mark string      `json:"-"`
	Op   *ArtifactOp `json:"-"`
}

// ArtifactOne is what reading one artifact gives: the artifact of a number (its fields as
// they are), or, asked by a proposal's name, that proposal under draft.
type ArtifactOne struct {
	*Artifact
	Draft *ArtifactDraft `json:"draft,omitempty"`
}

// ArtifactProposed is the result of putting or withdrawing a proposal (propose_artifact,
// yugao artifact propose): the proposal as it is now (none once withdrawn), and what
// happens next. Nothing was sent to GitHub.
type ArtifactProposed struct {
	Change     string         `json:"change"`
	Draft      *ArtifactDraft `json:"draft,omitempty"`
	Withdrawn  termsafe.Text  `json:"withdrawn,omitempty"` // the name of the one taken away
	NextAction string         `json:"next_action"`
}

// ArtifactNext is ArtifactProposed's next action: of one put, or (withdrawn) taken away.
func ArtifactNext(withdrawn bool) string {
	if withdrawn {
		return tNextArtifactGone.In(i18n.Default())
	}
	return tNextArtifact.In(i18n.Default())
}

// FromArtifactDraft shows d: replaces is the number of the artifact it would replace among
// the copies now (0: none). withBody keeps the body.
func FromArtifactDraft(d review.ArtifactDraft, replaces int, withBody bool) ArtifactDraft {
	out := ArtifactDraft{
		Name: termsafe.TextOf(d.Name), Type: review.ArtifactMarkdown, BodyBytes: len(d.Body),
		ProposedBy: termsafe.String(string(d.ProposedBy)), CreatedAt: timeText(d.CreatedAt), UpdatedAt: timeText(d.UpdatedAt),
		Replaces: replaces, ByUser: d.ProposedBy.IsUser(), Mark: d.Mark(),
	}
	if withBody {
		out.Body = termsafe.TextOf(d.Body)
	}
	return out
}

// FromArtifact shows a: head is the pull request's head as last read, viewer the database
// id of the account the artifacts were read with (0: not known). withBody keeps the body.
func FromArtifact(a review.Artifact, head string, viewer int64, withBody bool) Artifact {
	out := Artifact{
		Number: a.Number, Name: termsafe.TextOf(a.Name), Type: review.ArtifactTypeOf(a.Type),
		BodyBytes: a.BodyBytes, BodyTruncated: a.BodyTruncated(), BodyExact: a.BodyExact,
		Creator: termsafe.TextOf(a.Creator), Updater: termsafe.TextOf(a.Updater),
		CommitOID: termsafe.String(a.CommitOID), OnHead: a.OnHead(head),
		Mine: a.Mine(viewer), Handed: a.Handed(), HandedStale: a.HandedStale(), External: true, GHID: a.GHID,
		Mark: a.HandMark(),
	}
	if a.HandedMark != "" && !a.HandedAt.IsZero() {
		out.HandedAt = timeText(a.HandedAt)
	}
	if !a.CreatedAt.IsZero() {
		out.CreatedAt = timeText(a.CreatedAt)
	}
	if !a.UpdatedAt.IsZero() {
		out.UpdatedAt = timeText(a.UpdatedAt)
	}
	if withBody {
		out.Body = termsafe.TextOf(a.Body)
	}
	return out
}

// FromArtifactRead fills how the last reading ended.
func (as *Artifacts) FromArtifactRead(r review.ArtifactReadState) {
	as.ReadAt, as.OKAt, as.Outcome, as.HTTP = artifactTime(r.ReadAt), artifactTime(r.OKAt), string(r.Outcome), r.HTTP
	as.Reason, as.Skipped, as.More = termsafe.TextOf(r.Reason), r.Skipped, r.More
}

func artifactTime(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return timeText(t)
}
