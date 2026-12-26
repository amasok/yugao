package outbox

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"reflect"
	"slices"
	"time"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
)

// The making of several pull requests, one on another, at once (openspec/changes/archive/2026-12-25-stacked-prs
// design-github.md 4 章): one operation, approved once, of the changes of all its layers. It
// goes from the bottom up, and each layer is sent as an approval to publish it alone would
// be (PublishLayer.Op): its push, its pull request, its review request. A layer made is
// linked to its change at once, so that one that stopped halfway goes on from there and
// never makes the same pull request again.

const (
	// ApprovalPublishStack and KindPublishStack are the approval of several layers and its one
	// operation. An approval of one pull request stays publish_pr.
	ApprovalPublishStack ApprovalKind = "publish_stack"
	KindPublishStack     Kind         = "publish_stack"
)

// MaxPublishLayers is how many pull requests one approval makes.
const MaxPublishLayers = 10

// PublishStackPayload is what a publish_stack sends. All its layers are of one repository,
// pushed to one URL.
type PublishStackPayload struct {
	Owner    string `json:"owner"`
	Name     string `json:"name"`
	RepoID   string `json:"repo_id"`
	Remote   string `json:"remote"`
	PushURL  string `json:"push_url"`
	PushRuns string `json:"push_runs"`      // the approved digest of what runs on push
	Lang     string `json:"lang,omitempty"` // as CreatePayload's
	// Layers are the pull requests to make, from the bottom.
	Layers []PublishLayer `json:"layers"`
	// Stack: they are put in a stack of GitHub's once all are made. AddTo is the number of the
	// stack they go on top of (0: a new one), and With the pull requests there already, from
	// the bottom, that a new one begins with, or the top one of the stack AddTo and those over
	// it that are in none.
	Stack bool      `json:"stack"`
	AddTo int       `json:"add_to,omitempty"`
	With  []StackPR `json:"with,omitempty"`
}

// PublishLayer is one pull request to make: into Base, the branch of the layer below (at
// BaseOID, the head approved of it), or for the bottom one a branch GitHub has.
type PublishLayer struct {
	ChangeID string         `json:"change_id"`
	Base     string         `json:"base"`
	BaseOID  string         `json:"base_oid"`
	Head     string         `json:"head"`
	HeadOID  string         `json:"head_oid"`
	Title    string         `json:"title"`
	Body     string         `json:"body"`
	Draft    bool           `json:"draft"`
	TaskLink string         `json:"task_link,omitempty"`
	Users    []Reviewer     `json:"users,omitempty"`
	Teams    []TeamReviewer `json:"teams,omitempty"`
}

// StackPR is a pull request that is on GitHub already.
type StackPR struct {
	Number int    `json:"number"`
	NodeID string `json:"node_id"`
	Branch string `json:"branch"`
}

// ErrBadPublishLayers is a publish_stack not of its form.
var ErrBadPublishLayers = i18n.Errorf(tBadPubLayers)

// check is ErrBadPublishLayers for a payload not of its form: 2 to MaxPublishLayers layers,
// each on the one below at the head approved of it, no change or branch twice, the last the
// change the operation is of.
func (p PublishStackPayload) check(changeID string) error {
	n := len(p.Layers)
	// One alone is the rest of an approval that stopped halfway, put in a stack with those
	// made; any other single one is a publish_pr.
	if n == 0 || n == 1 && (!p.Stack || len(p.With) == 0) || n > MaxPublishLayers || p.Owner == "" || p.Name == "" || p.Remote == "" || p.PushURL == "" ||
		p.Layers[n-1].ChangeID != changeID {
		return ErrBadPublishLayers
	}
	if !ValidBodyLang(p.Lang) {
		return ErrBadLang
	}
	seen := map[string]bool{"branch " + p.Layers[0].Base: true}
	for i, l := range p.Layers {
		if l.ChangeID == "" || l.Base == "" || l.BaseOID == "" || l.Head == "" || l.HeadOID == "" {
			return ErrBadPublishLayers
		}
		if l.TaskLink != "" && !ValidTaskLink(l.TaskLink) {
			return ErrBadTaskLink
		}
		if i > 0 && (l.Base != p.Layers[i-1].Head || l.BaseOID != p.Layers[i-1].HeadOID) {
			return ErrBadPublishLayers
		}
		for _, k := range []string{"change " + l.ChangeID, "branch " + l.Head} {
			if seen[k] {
				return ErrBadPublishLayers
			}
			seen[k] = true
		}
	}
	return p.checkWith()
}

// checkWith checks what the layers are put in a stack with.
func (p PublishStackPayload) checkWith() error {
	if !p.Stack && (p.AddTo != 0 || len(p.With) > 0) || p.AddTo < 0 || p.AddTo > 0 && len(p.With) == 0 {
		return ErrBadPublishLayers
	}
	seen := map[string]bool{}
	for _, w := range p.With {
		if w.Number <= 0 || !review.ValidNodeID(w.NodeID) || w.Branch == "" || seen[w.NodeID] {
			return ErrBadPublishLayers
		}
		seen[w.NodeID] = true
	}
	if n := len(p.With); n > 0 && p.With[n-1].Branch != p.Layers[0].Base {
		return ErrBadPublishLayers
	}
	return nil
}

// Fingerprint is what a publish_pr of layer i alone would have approved: what is compared
// with git and the store now, and told when it changed.
func (p PublishStackPayload) Fingerprint(i int, viewerID string) Fingerprint {
	l := p.Layers[i]
	return Fingerprint{Owner: p.Owner, Name: p.Name, PushURL: p.PushURL, BaseBranch: l.Base, BaseOID: l.BaseOID, HeadBranch: l.Head, HeadOID: l.HeadOID,
		Title: l.Title, Body: l.Body, Draft: l.Draft, ViewerID: viewerID, PushRuns: p.PushRuns, TaskLink: l.TaskLink, Lang: p.Lang}
}

// SetLayer puts f, what is there now of layer i, into p (whose layers must be its own).
func (p *PublishStackPayload) SetLayer(i int, f Fingerprint) {
	p.Owner, p.Name, p.PushURL, p.PushRuns, p.Lang = f.Owner, f.Name, f.PushURL, f.PushRuns, f.Lang
	l := &p.Layers[i]
	l.Base, l.BaseOID, l.Head, l.HeadOID, l.Title, l.Body, l.Draft, l.TaskLink = f.BaseBranch, f.BaseOID, f.HeadBranch, f.HeadOID,
		f.Title, f.Body, f.Draft, f.TaskLink
}

// PublishStackDigest is the fingerprint of p approved as viewerID: everything in it, in the
// order it is written, from the bottom layer up.
func PublishStackDigest(p PublishStackPayload, viewerID string) string {
	b, err := json.Marshal([]any{"publish_stack", viewerID, p})
	if err != nil {
		panic("outbox: " + err.Error())
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// PublishStackChanges are what differs from approved a to now b, in words in
// i18n.Default(), each layer's after its branch.
func PublishStackChanges(a, b PublishStackPayload) []string {
	l := i18n.Default()
	var out []string
	if a.RepoID != b.RepoID {
		out = append(out, tChRepository.In(l))
	}
	if a.Remote != b.Remote {
		out = append(out, tChPushURL.In(l))
	}
	if len(a.Layers) != len(b.Layers) {
		out = append(out, tChPubLayers.In(l))
	}
	for i := range min(len(a.Layers), len(b.Layers)) {
		x, y := a.Layers[i], b.Layers[i]
		if x.ChangeID != y.ChangeID {
			out = append(out, tChPubLayers.In(l))
			continue
		}
		words := ChangesIn(l, a.Fingerprint(i, ""), b.Fingerprint(i, ""))
		if !sameList(x.Users, y.Users) || !sameList(x.Teams, y.Teams) {
			words = append(words, tChReviewers.In(l))
		}
		for _, w := range words {
			out = append(out, tChOfLayer.F(l, x.Head, w))
		}
	}
	if a.Stack != b.Stack || a.AddTo != b.AddTo || !sameList(a.With, b.With) {
		out = append(out, tChStacking.In(l))
	}
	return out
}

func sameList[T any](a, b []T) bool { return len(a)+len(b) == 0 || reflect.DeepEqual(a, b) }

// PublishStackApproval is what NewPublishStackApproval needs. Token is the marker of every
// pull request it makes: they are told apart by their branches.
type PublishStackApproval struct {
	ApprovalID string
	ID         string
	Token      string
	By         actor.Actor
	At         time.Time
	Viewer     Viewer
	Stack      PublishStackPayload
}

// NewPublishStackApproval is the operation of an approval to publish several layers,
// pending, of the topmost's change. Only the user approves (ADR 0101).
func NewPublishStackApproval(a PublishStackApproval) ([]Op, error) {
	if err := actor.Check(a.By, actor.OpApprove); err != nil {
		return nil, err
	}
	if !ValidToken(a.Token) {
		return nil, ErrBadToken
	}
	o := Op{ID: a.ID, ApprovalID: a.ApprovalID, ApprovalKind: ApprovalPublishStack, Seq: 1, Kind: KindPublishStack, PublishStack: &a.Stack,
		Marker: a.Token, ApprovedBy: a.By, ApprovedAt: a.At, Viewer: a.Viewer, State: Pending, CreatedAt: a.At, UpdatedAt: a.At}
	o = o.clone()
	p := o.PublishStack
	if len(p.Layers) == 0 {
		return nil, ErrBadPublishLayers
	}
	o.ChangeID = p.Layers[len(p.Layers)-1].ChangeID
	if err := p.check(o.ChangeID); err != nil {
		return nil, err
	}
	for i := range p.Layers {
		l := &p.Layers[i]
		if len(l.Users)+len(l.Teams) == 0 {
			l.Users, l.Teams = nil, nil
			continue
		}
		var err error
		if l.Users, l.Teams, err = CheckReviewers(l.Users, l.Teams); err != nil {
			return nil, err
		}
	}
	o.Digest = PublishStackDigest(*p, a.Viewer.ID)
	return []Op{o}, nil
}

// PublishLayer is the operation of kind k (KindPush, KindCreatePR or KindRequest) that
// layer i of o would have as an approval of its own: what the sender of one gives GitHub.
// false: o has no such layer, or the layer asks no review. It is no operation of the store,
// and is not verified by itself: only what a Verified gives may be sent.
func (o Op) PublishLayer(i int, k Kind) (Op, bool) {
	if o.Kind != KindPublishStack || o.PublishStack == nil || i < 0 || i >= len(o.PublishStack.Layers) {
		return Op{}, false
	}
	p, l := o.PublishStack, o.PublishStack.Layers[i]
	out := Op{ID: o.ID, ChangeID: l.ChangeID, ApprovalID: o.ApprovalID, ApprovalKind: ApprovalPublish, Kind: k, ApprovedBy: o.ApprovedBy,
		ApprovedAt: o.ApprovedAt, Viewer: o.Viewer}
	switch k {
	case KindPush:
		out.Push = &PushPayload{PushURL: p.PushURL, Remote: p.Remote, Branch: l.Head, OID: l.HeadOID, PushRuns: p.PushRuns}
	case KindCreatePR:
		out.Marker = o.Marker
		out.Create = &CreatePayload{PushURL: p.PushURL, Owner: p.Owner, Name: p.Name, RepoID: p.RepoID, Base: l.Base, BaseOID: l.BaseOID,
			Head: l.Head, HeadOID: l.HeadOID, Title: l.Title, Body: l.Body, Draft: l.Draft, PushRuns: p.PushRuns, TaskLink: l.TaskLink, Lang: p.Lang}
	case KindRequest:
		if len(l.Users)+len(l.Teams) == 0 {
			return Op{}, false
		}
		out.Request = &RequestPayload{Owner: p.Owner, Name: p.Name, Users: slices.Clone(l.Users), Teams: slices.Clone(l.Teams)}
	default:
		return Op{}, false
	}
	return out, true
}

// ApprovedOf is Approved for change id: of an approval of several layers, its own layer's.
func ApprovedOf(ops []Op, id string) Fingerprint {
	for _, o := range ops {
		if p := o.PublishStack; p != nil {
			for i, l := range p.Layers {
				if l.ChangeID == id {
					return p.Fingerprint(i, o.Viewer.ID)
				}
			}
		}
	}
	return Approved(ops)
}

// The way through the layers. Which are made is told by the changes' signed links, never by
// the operation: only what those cannot tell is kept with it.

// LayerMade records that the pull request of the layer being sent, the nth from the bottom,
// is made and linked: what was kept to look for it is for the next one now.
func (o *Op) LayerMade(n int, now time.Time) {
	o.Result.Made = max(o.Result.Made, n)
	o.Verify, o.FirstSentAt, o.Attempts = false, time.Time{}, 0
	o.touch(now)
}

// LayerThrough records that nothing of the n lowest layers is left to send, their review
// requests included.
func (o *Op) LayerThrough(n int, now time.Time) {
	o.Result.Through = max(o.Result.Through, n)
	o.touch(now)
}

// Unasked are the names of the reviewers of o, a publishing of several layers, not asked
// yet, from the bottom layer's, each once (nil for another operation).
func (o Op) Unasked() []string {
	if o.PublishStack == nil {
		return nil
	}
	var out []string
	add := func(n string) {
		if !slices.Contains(out, n) {
			out = append(out, n)
		}
	}
	for i, l := range o.PublishStack.Layers {
		if i < o.Result.Through {
			continue
		}
		for _, u := range l.Users {
			add(u.Login)
		}
		for _, t := range l.Teams {
			add(t.Slug)
		}
	}
	return out
}

// StackHas reports whether the pull requests ids are one right on another, from the bottom,
// in the stack read (those merged or closed under or between them left out).
func StackHas(s StackState, ids []string) bool {
	if s.Number == 0 || len(ids) == 0 {
		return false
	}
	var have []string
	for _, x := range s.Pulls {
		if x.State == "OPEN" || slices.Contains(ids, x.NodeID) {
			have = append(have, x.NodeID)
		}
	}
	at := slices.Index(have, ids[0])
	return at >= 0 && len(have)-at >= len(ids) && slices.Equal(have[at:at+len(ids)], ids)
}

// StackingCheck is what the stack as read (s: the one the lowest of ids is in) says before
// the pull requests ids are put in one: done when they are already, refused when GitHub has
// other stacks than the ones approved; decided is false when GitHub may be asked.
func StackingCheck(p PublishStackPayload, s StackState, ids []string) (r Report, decided bool) {
	l := i18n.Default()
	switch {
	case StackHas(s, ids):
		return Report{Outcome: Sent, Result: Result{At: s.At}}, true
	case s.Number > 0 && !s.Whole:
		return Report{Outcome: Retryable, Message: tStackingUnread.In(l)}, true
	case s.Number != p.AddTo:
		return Report{Outcome: Refused, Message: tStackingOther.In(l)}, true
	case p.AddTo > 0:
		open := slices.DeleteFunc(slices.Clone(s.Pulls), func(x StackPull) bool { return x.State != "OPEN" })
		if len(open) == 0 || open[len(open)-1].NodeID != ids[0] {
			return Report{Outcome: Refused, Message: tStackingOther.In(l)}, true
		}
	}
	return Report{}, false
}
