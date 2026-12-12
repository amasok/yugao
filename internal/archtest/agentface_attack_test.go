package archtest

import (
	"go/ast"
	"go/parser"
	"go/types"
	"testing"
)

// TestAgentFaceAttackFinds feeds agentFaceProblems the shapes the old name check
// (Approve*, Prepare*, ReadForSend) found, and the other ways past the agents' side
// (#143): each must still be found, and the agents' side must stay clean.
func TestAgentFaceAttackFinds(t *testing.T) {
	l := loadAgentEntryPoints(t)
	const head = `package cli

import (
	"context"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/actor"
)

var (
	_ context.Context
	_ actor.Actor
	_ app.Agent
	by actor.Actor
)
`
	for _, c := range []struct {
		name, src string
		found     bool
	}{
		// What the old regexp found, each through a local interface asserted from any.
		{"Approve through any", `func f(ctx context.Context, x any) {
	x.(interface{ Approve(context.Context, actor.Actor, app.ApproveInput) }).Approve(ctx, by, app.ApproveInput{})
}`, true},
		{"ApproveVerified through any", `type v interface {
	ApproveVerified(context.Context, actor.Actor, any, *app.WebProof) error
}

func f(ctx context.Context, x v) { x.ApproveVerified(ctx, by, nil, nil) }`, true},
		{"ApproveRespond through a local interface", `type v interface {
	ApproveRespond(context.Context, actor.Actor, int) error
}

func f(ctx context.Context, x v) { x.ApproveRespond(ctx, by, 0) }`, true},
		{"ApproveReview through a local interface", `type v interface {
	ApproveReview(context.Context, actor.Actor, int) error
}

func f(ctx context.Context, x v) { x.ApproveReview(ctx, by, 0) }`, true},
		{"PrepareFastForward through a local interface", `type v interface {
	PrepareFastForward(context.Context, actor.Actor, string) error
}

func f(ctx context.Context, x v) { x.PrepareFastForward(ctx, by, "") }`, true},
		{"PrepareMerge through a local interface", `type v interface {
	PrepareMerge(context.Context, actor.Actor, string) error
}

func f(ctx context.Context, x v) { x.PrepareMerge(ctx, by, "") }`, true},
		{"PrepareReview through a local interface", `type v interface {
	PrepareReview(context.Context, actor.Actor, string, bool) error
}

func f(ctx context.Context, x v) { x.PrepareReview(ctx, by, "", false) }`, true},
		{"Prepare through a local interface", `type v interface {
	Prepare(context.Context, actor.Actor, string, bool) error
}

func f(ctx context.Context, x v) { x.Prepare(ctx, by, "", false) }`, true},
		{"ReadForSend through a local interface", `type v interface {
	ReadForSend(context.Context, actor.Actor, string) error
}

func f(ctx context.Context, x v) { x.ReadForSend(ctx, by, "") }`, true},
		{"LinkPR on the agent's sync asserted through any", `func f(ctx context.Context, a app.Agent) {
	var x any = a.Sync
	x.(interface {
		LinkPR(context.Context, actor.Actor, app.LinkCandidate) error
	}).LinkPR(ctx, by, app.LinkCandidate{})
}`, true},
		// Where the type is named.
		{"embedded in a struct", `type S struct{ *app.Publish }`, true},
		{"embedded FastForward", `type S struct{ app.FastForward }`, true},
		{"a slice of the sync", `func f(s []*app.Sync) {}`, true},
		{"a map to the review", `var m map[string]*app.Review`, true},
		{"a channel of publish", `var c chan *app.Publish`, true},
		{"a func result", `func f() (*app.Review, error) { return nil, nil }`, true},
		{"an alias of the review", `type R = app.Review`, true},
		{"a defined type from the review", `type R app.Review`, true},
		{"a method expression", `var _ = (*app.Review).Close`, true},
		{"a type assertion from any to the review", `func f(x any) { _, _ = x.(*app.Review) }`, true},
		{"a type assertion from any to the publish", `func f(x any) { _, _ = x.(*app.Publish) }`, true},
		{"a type switch from any to the sync", `func f(x any) {
	switch x.(type) {
	case *app.Sync:
	}
}`, true},
		{"a conversion to the review", `func f() { _ = (*app.Review)(nil) }`, true},
		{"a new of the publish", `func f() { _ = new(app.Publish) }`, true},
		{"a literal of the sync", `func f() { _ = &app.Sync{} }`, true},
		{"the agent's query asserted to a wider interface", `func f(a app.Agent) { _, _ = a.Query.(interface{ Changes() }) }`, true},
		{"the agent's review asserted to the agent's sync", `func f(a app.Agent) { _, _ = a.Review.(app.AgentSync) }`, true},
		// The agents' side stays clean.
		{"the agent embedded", `type S struct {
	app.Agent
	Status *app.Status
}

func (s S) f(ctx context.Context) { s.Query.Changes(ctx, by) }`, false},
		{"the agent's methods as values", `func f(a app.Agent) { _ = a.Review.Reply; _ = a.Query.Wait; _ = a.Sync.SyncPR }`, false},
		{"a local interface of the agent's methods", `type q interface {
	Changes(ctx context.Context, viewer actor.Actor) error
}

func f(ctx context.Context, x q) { x.Changes(ctx, by) }`, false},
		{"errors and inputs", `func f() { _ = app.StartInput{}; _ = app.DraftAtInput{}; var _ *app.AgentLimitError }`, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			f, err := parser.ParseFile(l.fset, "x.go", head+c.src, parser.SkipObjectResolution)
			if err != nil {
				t.Fatal(err)
			}
			info := newInfo()
			if _, err := (&types.Config{Importer: l.imp}).Check("example.com/cli", l.fset, []*ast.File{f}, info); err != nil {
				t.Fatalf("test source does not type check: %v", err)
			}
			got := agentFaceProblems(l.fset, []*ast.File{f}, info, l.app)
			if (len(got) > 0) != c.found {
				t.Errorf("found %v, want found = %v", got, c.found)
			}
		})
	}
}

// TestAgentFaceForbiddenCoversTheOldNames checks that every method the old name check
// (Approve*, Prepare*, ReadForSend) matched, and LinkPR and Close, is in the forbidden
// set, so no name slips into agentFace's allowed names by mistake.
func TestAgentFaceForbiddenCoversTheOldNames(t *testing.T) {
	l := loadAgentEntryPoints(t)
	forbidden := forbiddenMethods(l.app)
	for _, name := range []string{"Approve", "ApproveVerified", "ApproveRespond", "ApproveMerge", "ApproveReview",
		"Prepare", "PrepareRespond", "PrepareMerge", "PrepareReview", "PrepareFastForward",
		"ReadForSend", "LinkPR", "Close"} {
		if !forbidden[name] {
			t.Errorf("%s is not in the forbidden methods", name)
		}
	}
}
