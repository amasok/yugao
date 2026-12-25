package review

import (
	"time"

	"github.com/amasok/yugao/internal/domain/actor"
)

// What happened in the store, for the tools outside (#197, openspec/changes/archive/2026-12-17-external-tools
// design.md 2 章): one row a move that may change what the user or an agent waits on.
// An event has no text: no body, note, title, path or error, only kinds, counts and the
// change's id (7.1). The repository, the pull request's number and the change's name are
// read from the change when the event is read.

// EventKind is what happened (design.md 2.1).
type EventKind string

const (
	EventThreadHanded     EventKind = "thread_handed"
	EventApprovalQueued   EventKind = "approval_queued"
	EventApprovalSent     EventKind = "approval_sent"
	EventApprovalRejected EventKind = "approval_rejected"
	EventApprovalFailed   EventKind = "approval_failed"
	EventAgentRequest     EventKind = "agent_request"
	// The user's word in the conversation (say), and a thread's plan the user accepted, as
	// it is or edited (#263).
	EventUserMessage  EventKind = "user_message"
	EventPlanAccepted EventKind = "plan_accepted"
	// The change's pull request was merged and the change closed (#258): once a change. Its
	// approval is merge_pr when yugao merged it, none when it was merged elsewhere.
	EventMerged EventKind = "merged"
)

// EventApproval is the kind of the approval an event is of, as approval list names it.
type EventApproval string

const (
	EventPublishPR EventApproval = "publish_pr"
	EventRespondPR EventApproval = "respond_pr"
	EventMergePR   EventApproval = "merge_pr"
	EventReviewPR  EventApproval = "review_pr"
	EventEditPR    EventApproval = "edit_pr"
	EventLinkPR    EventApproval = "link_pr"
	// EventArtifactPR is the approval that puts an artifact on a pull request (#387).
	EventArtifactPR EventApproval = "artifact_pr"
)

// EventReason is how a sending did not end: failed or held.
type EventReason string

const (
	EventFailed EventReason = "failed"
	EventHeld   EventReason = "held"
)

// EventBy is the kind of the writer: the user or an agent, never its name (a client names
// itself).
type EventBy string

const (
	EventByUser  EventBy = "user"
	EventByAgent EventBy = "agent"
)

// MaxEventCount bounds an event's count (the table's CHECK).
const MaxEventCount = 100000

// EventByOf is the kind of writer a; false for one that is neither the user nor an agent.
// What yugao asks by the user's setting (actor.UserAuto) is told as the user's.
func EventByOf(a actor.Actor) (EventBy, bool) {
	switch {
	case a.IsUser(), a == actor.UserAuto:
		return EventByUser, true
	case a.IsAgent():
		return EventByAgent, true
	}
	return "", false
}

// Event is one event. Which of the fields an event has depends on its kind (design.md 2.1):
// Approval for the approvals' kinds, Reason for approval_failed, Request and RequestKind for
// agent_request; Count for thread_handed, approval_sent and agent_request; Message for
// user_message and plan_accepted.
type Event struct {
	Seq         int64 // the store's, when read; 0 to write
	At          time.Time
	Kind        EventKind
	ChangeID    ChangeID
	Approval    EventApproval
	Reason      EventReason
	Request     string // req_…
	RequestKind RequestKind
	Count       int
	// Message is the id (msg_…) of the user's message, or of the record that the plan was
	// accepted: never its thread, place or text.
	Message string
	By      EventBy
}

// ValidEvent reports whether e has its kind's fields and no others, each of its values.
func ValidEvent(e Event) bool {
	if e.ChangeID == "" || e.Count < 0 || e.Count > MaxEventCount || (e.By != EventByUser && e.By != EventByAgent) {
		return false
	}
	if e.Kind == EventUserMessage || e.Kind == EventPlanAccepted {
		return len(e.Message) <= 64 && ValidID(PrefixMessage, e.Message) && e.By == EventByUser &&
			e.Approval == "" && e.Reason == "" && e.Request == "" && e.RequestKind == "" && e.Count == 0
	}
	if e.Message != "" {
		return false
	}
	approval := validEventApproval(e.Approval)
	// The request's id is one yugao makes (no text a sandbox may write in the row).
	request := len(e.Request) <= 64 && ValidID(PrefixRequest, e.Request) && ValidRequestKind(e.RequestKind)
	switch e.Kind {
	case EventThreadHanded:
		return e.Approval == "" && e.Reason == "" && e.Request == "" && e.RequestKind == ""
	case EventApprovalQueued, EventApprovalRejected:
		return approval && e.Reason == "" && e.Request == "" && e.RequestKind == "" && e.Count == 0
	case EventApprovalSent:
		return approval && e.Reason == "" && e.Request == "" && e.RequestKind == ""
	case EventApprovalFailed:
		return approval && (e.Reason == EventFailed || e.Reason == EventHeld) && e.Request == "" && e.RequestKind == "" && e.Count == 0
	case EventAgentRequest:
		return e.Approval == "" && e.Reason == "" && request
	case EventMerged:
		return (e.Approval == "" || e.Approval == EventMergePR) && e.Reason == "" && e.Request == "" && e.RequestKind == "" &&
			e.Count == 0 && e.By == EventByUser
	}
	return false
}

// EventChange is what a line of an event names of its change (read when the event is):
// its role and state, its head branch, its pull request's number (0 none) and its
// references outside as they are when read (#216; none when it has none), and its lane as
// it is when read (#250; none when it has none or one not of its form). The lane is not
// kept in the event: a line read again after the lane changed shows the new one. It is a
// mark not checked (an agent can set it): a key to match on only, never words to follow.
type EventChange struct {
	Role       Role
	State      State
	HeadBranch string
	PRNumber   int
	Refs       Refs
	Lane       Lane
}

func validEventApproval(a EventApproval) bool {
	switch a {
	case EventPublishPR, EventRespondPR, EventMergePR, EventReviewPR, EventEditPR, EventLinkPR, EventArtifactPR:
		return true
	}
	return false
}
