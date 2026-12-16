package readmodel

import (
	"time"

	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/termsafe"
)

// What the user asked the agents (openspec/changes/tui-redesign design-agent.md 3・4 章):
// yugao agent wait|requests|take|finish and the MCP tools wait_for_request, take_request and
// finish_request show these.

// Request is one request.
type Request struct {
	ID       string `json:"id"`
	ChangeID string `json:"change_id"`
	PR       int    `json:"pr,omitempty"`
	// Kind is reply (answer the threads), fix (fix what the threads ask) or review (review
	// the whole pull request).
	Kind string `json:"kind"`
	// State is queued, taken, done, failed, withdrawn or canceled.
	State   string        `json:"state"`
	Note    termsafe.Text `json:"note"`
	Threads []string      `json:"threads"`
	HeadOID string        `json:"head_oid"`
	TakenBy termsafe.Text `json:"taken_by,omitempty"`
	// TakenAt is when it was taken (nil before).
	TakenAt *time.Time `json:"taken_at,omitempty"`
	// ResultNote is the agent's own word on how it went: not checked by yugao.
	ResultNote termsafe.Text `json:"result_note,omitempty"`
	// Stale: taken, and nothing moved for 30 minutes (maybe stuck: the user may cancel it).
	Stale     bool      `json:"stale,omitempty"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// RequestOf is r as shown at now (pr: its change's pull request's number).
func RequestOf(r review.Request, pr int, now time.Time) Request {
	out := Request{ID: r.ID, ChangeID: string(r.ChangeID), PR: pr, Kind: string(r.Kind), State: string(r.State),
		Note: termsafe.TextOf(r.Note), Threads: []string{}, HeadOID: termsafe.Visible(r.HeadOID),
		TakenBy: termsafe.TextOf(string(r.TakenBy)), ResultNote: termsafe.TextOf(r.ResultNote),
		Stale: r.Stale(now), CreatedAt: r.CreatedAt.UTC(), UpdatedAt: r.UpdatedAt.UTC()}
	for _, id := range r.Threads {
		out.Threads = append(out.Threads, string(id))
	}
	if !r.TakenAt.IsZero() {
		at := r.TakenAt.UTC()
		out.TakenAt = &at
	}
	return out
}

// Requests are requests in the order asked.
type Requests struct {
	SchemaVersion int       `json:"schema_version"`
	Requests      []Request `json:"requests"`
	// More: there are more, left out to keep the answer small.
	More bool `json:"more,omitempty"`
}

// The states of a wait for a request.
const (
	RequestWaitQueued  = "queued"
	RequestWaitTimeout = "timeout"
)

// RequestWait is what waiting for a request found: queued and the requests waiting to be
// taken, or timeout and none.
type RequestWait struct {
	Status   string    `json:"status"`
	Requests []Request `json:"requests"`
	More     bool      `json:"more,omitempty"`
}

// RequestTaken is a request taken, with what it is about: the threads it names, as the
// agent may read them (only the comments handed to it). ThreadsOmitted: they were too many
// to fit; read them with get_thread (yugao thread show).
type RequestTaken struct {
	Request        Request  `json:"request"`
	Threads        []Thread `json:"threads"`
	ThreadsOmitted bool     `json:"threads_omitted,omitempty"`
}

// RequestUpdate is a request after it moved (finished or canceled).
type RequestUpdate struct {
	Request Request `json:"request"`
}
