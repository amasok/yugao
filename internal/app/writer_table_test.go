package app

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
)

// tableWriters are the writers of writerTable, one of each a use case tells apart, in the
// order of an answer's words.
var tableWriters = []actor.Actor{actor.UserTUI, actor.UserWeb, actor.UserChrome, actor.UserAuto, actor.AgentCLI,
	actor.AgentMCP("x"), "github:me", "nobody"}

// writerTable is what every use case that takes a writer answers each of tableWriters
// (#343): "ok" when it lets the writer through, else the word (refusals) of the error it
// refuses with. A row is "Type.Method", with the screen's kind for one that takes a
// preview. A use case not here fails the test: decide who may, and write it down.
var writerTable = []struct{ answers, rows string }{
	// tui web chrome auto agent:cli agent:mcp github unknown

	// The user's, in the TUI only.
	{"ok tui-only not-chrome user-only user-only user-only user-only user-only", `
		Cross.CheckRepoWorktrees Cross.Register Cross.SetRepoWorktrees Cross.SetWorktrees Cross.Unregister
		FastForward.PrepareFastForward FastForward.RunFastForward
		Publish.ApproveAll Publish.Discard Publish.LookupReviewer Publish.PrepareTogether Publish.Retry
		Publish.PushDiff Publish.SendList Publish.SendProgress Publish.StopSending
		Publish.ApproveArtifact Publish.DiscardArtifact Publish.PrepareArtifact Publish.RetryArtifact
		Review.AcceptFix Review.AcceptPlan Review.AcceptRewrite Review.AcceptSeen Review.Cancel Review.Close
		Review.DeleteDraft Review.DeleteReply Review.Discard Review.DiscardAcceptedPlan Review.DiscardFix
		Review.DiscardPlan Review.EditAccept Review.EditDraft Review.EditPlan Review.EditRewrite Review.HandArtifact
		Review.HandOff Review.HandOffAgain Review.KeepSuggested Review.MarkHeadSeen Review.MarkSeen Review.PickSeen Review.MarkSendSeen
		Review.ReadConversation Review.Reopen Review.Request Review.Resolve Review.RestoreDraft Review.SetHold
		Review.SetResolveOnSend Review.TakeBack Review.TakeBackRound Review.TakeSuggestions
		Sync.ApproveLink Sync.DiscardLinkProposal Sync.FindLink Sync.LinkPR Sync.MarkSeen Sync.StartCandidates
		Sync.StartFromPR Sync.StartMine Sync.AutoLink Sync.AutoLinkedPR Sync.UnlinkPR
		Sync.AutoFollow Sync.FollowHeads
		Review.MarkFileSeen`},
	{"ok tui-only ok user-only user-only user-only user-only user-only", `Review.StartThread`},
	// The approvals with no passkey's proof.
	{"ok needs-proof not-chrome user-only user-only user-only user-only user-only", `
		Publish.Approve Publish.ApproveAlignBase Publish.ApproveEdit Publish.ApproveMerge Publish.ApproveRespond Publish.ApproveReview
		Publish.ApproveGroup/edit Publish.ApproveGroup/link Publish.ApproveGroup/merge Publish.ApproveGroup/publish
		Publish.ApproveGroup/respond Publish.ApproveGroup/review`},
	{"no-items needs-proof no-items no-items no-items no-items no-items no-items", `Publish.ApproveGroup`},
	// The approvals with it.
	{"web-only ok not-chrome user-only user-only user-only user-only user-only", `
		Publish.ApproveVerified/edit Publish.ApproveVerified/link Publish.ApproveVerified/merge
		Publish.ApproveVerified/publish Publish.ApproveVerified/respond Publish.ApproveVerified/review
		Publish.ApproveVerifiedGroup/edit Publish.ApproveVerifiedGroup/link Publish.ApproveVerifiedGroup/merge
		Publish.ApproveVerifiedGroup/publish Publish.ApproveVerifiedGroup/respond Publish.ApproveVerifiedGroup/review`},
	{"no-items no-items no-items no-items no-items no-items no-items no-items", `Publish.ApproveVerifiedGroup`},
	{"web-only ok web-only web-only web-only web-only web-only web-only", `Publish.SyncAbove Publish.SyncLinked`},
	// The confirmation screens, the cleanup and the narrowing of a group: the user's, in the
	// TUI and the browser.
	{"ok ok not-chrome user-only user-only user-only user-only user-only", `
		Publish.Prepare Publish.PrepareAlignBase Publish.PrepareEdit Publish.PrepareMerge Publish.PrepareRespond Publish.PrepareReview
		Publish.WebScreenAgain Publish.WebScreenPicked Publish.WebScreens
		Publish.ApprovalDigests/edit Publish.ApprovalDigests/link Publish.ApprovalDigests/merge
		Publish.ApprovalDigests/publish Publish.ApprovalDigests/respond Publish.ApprovalDigests/review
		Sync.PrepareLink Sync.ReadForSend
		Cleanup.Prepare Cleanup.PrepareRetry Cleanup.RetryCleanup Cleanup.Run
		Groups.Discard Groups.Exclude Groups.Restore`},
	// The user's and the agents'.
	{"ok tui-only not-chrome unknown ok ok unknown unknown", `
		Review.AddComment Review.DiscardEdit Review.DraftReply Review.DraftReplyAt Review.DraftReplyFor Review.Refresh
		Review.Reply Review.SetBase Review.SetRefs Review.StartReview Review.StartStack Review.UpdateDescription
		Review.SaveDescription Review.ProposeArtifact Review.WithdrawArtifact`},
	{"ok tui-only ok unknown ok ok unknown unknown", `Review.Say`},
	// The reading of GitHub: not the CLI's.
	{"ok tui-only not-chrome unknown no-cli-sync ok unknown unknown", `Sync.StartTheirs Sync.StartTheirsOf Sync.SyncPR`},
	{"ok tui-only not-chrome unknown no-cli-sync user-only unknown unknown", `Cross.SyncOwn Sync.FetchTheirs`},
	// The agents'.
	{"agent-only agent-only agent-only agent-only ok ok agent-only agent-only", `
		Groups.Create Review.DiscardReviewProposal Review.Finish Review.GroupApprovals Review.MarkAddressed
		Review.ProposeReview Review.ProposeReviewers Review.RequestReview Review.Take Review.WithdrawDraft`},
	{"agent-only tui-only not-chrome unknown ok ok unknown unknown", `Review.DraftRewrite`},
}

// refusals are the words of the errors a writer is refused with.
var refusals = []struct {
	word string
	err  error
}{
	{"tui-only", actor.ErrTUIOnly}, {"needs-proof", ErrWebApproveNeedsProof}, {"web-only", ErrWebOnly},
	{"not-chrome", actor.ErrNotFromChrome}, {"user-only", actor.ErrUserOnly}, {"agent-only", actor.ErrAgentOnly},
	{"no-cli-sync", actor.ErrNoSyncFromCLI}, {"auto-only", actor.ErrAutoOnly}, {"unknown", actor.ErrUnknownActor},
	{"no-items", review.ErrGroupNothing}, // a group's, that comes before some writers' refusal
}

// tableUseCases are the types whose methods write for a writer (Query only reads).
var tableUseCases = []func() any{
	func() any { return &Review{} }, func() any { return &Publish{} }, func() any { return &Cross{} },
	func() any { return &Sync{agents: struct{ AgentSyncCounter }{}} }, // as the MCP server's
	func() any { return &FastForward{} }, func() any { return &Groups{} }, func() any { return &Cleanup{} },
}

// notUseCases are the methods this package's tests add to the types.
var notUseCases = map[string]bool{"Review.PickReply": true}

var tablePreviews = map[string]readmodel.Screen{"publish": readmodel.PublishPreview{}, "respond": readmodel.RespondPreview{},
	"merge": readmodel.MergePreview{}, "review": readmodel.ReviewPreview{}, "edit": readmodel.EditPreview{},
	"link": readmodel.LinkPreview{}}

// answer calls method name of u for by, with preview where it takes one and zero values
// elsewhere, and says the refusal's word, or "ok" when the writer was let through: the use
// cases here have no port, so what is let through fails (or panics) on the first one.
func answer(u any, name string, by actor.Actor, preview readmodel.Screen) (word string) {
	defer func() {
		if recover() != nil {
			word = "ok"
		}
	}()
	m := reflect.ValueOf(u).MethodByName(name)
	in := make([]reflect.Value, m.Type().NumIn())
	for i := range in {
		switch t := m.Type().In(i); {
		case t == reflect.TypeFor[context.Context]():
			in[i] = reflect.ValueOf(context.Background())
		case t == reflect.TypeFor[actor.Actor]():
			in[i] = reflect.ValueOf(by)
		case t == reflect.TypeFor[readmodel.Screen]() && preview != nil:
			in[i] = reflect.ValueOf(preview)
		case t == reflect.TypeFor[[]readmodel.Screen]() && preview != nil:
			in[i] = reflect.ValueOf([]readmodel.Screen{preview})
		default:
			in[i] = reflect.Zero(t)
		}
	}
	call := m.Call
	if m.Type().IsVariadic() {
		call = m.CallSlice
	}
	out := call(in)
	err, _ := out[len(out)-1].Interface().(error)
	for _, r := range refusals {
		if errors.Is(err, r.err) {
			return r.word
		}
	}
	return "ok"
}

// What a writer refused reads, in both languages.
func TestWriterRefusalTexts(t *testing.T) {
	t.Parallel()
	for word, want := range map[string][2]string{
		"tui-only":    {"この操作は TUI だけでできます (ブラウザでできるのは承認だけです)", "this can be done only in the TUI (the browser can only approve)"},
		"needs-proof": {"ブラウザの承認は本人確認を通してだけできます", "the browser approves only through the passkey check"},
		"not-chrome":  {"この操作は Chrome の拡張からはできません (TUI でしてください)", "this cannot be done from the Chrome extension (do it in the TUI)"},
		"user-only":   {"この操作はユーザーだけができます", "only the user can do this"},
		"agent-only":  {"この操作はエージェントだけができます", "only an agent can do this"},
		"no-cli-sync": {"CLI からは GitHub を取り込めません (TUI か MCP の sync_reviews を使ってください)",
			"the CLI cannot read GitHub (use the TUI or the MCP tool sync_reviews)"},
		"unknown": {"書き手が分かりません", "unknown writer"},
	} {
		for _, r := range refusals {
			if r.word != word {
				continue
			}
			if ja, en := i18n.Message(i18n.Ja, r.err), i18n.Message(i18n.En, r.err); ja != want[0] || en != want[1] {
				t.Errorf("%s reads %q and %q, want %q", word, ja, en, want)
			}
		}
	}
}

// Every use case that takes a writer answers each writer as writerTable says.
func TestWriterTableOfUseCases(t *testing.T) {
	t.Parallel()
	want := map[string]string{}
	for _, g := range writerTable {
		for row := range strings.FieldsSeq(g.rows) {
			if _, twice := want[row]; twice {
				t.Errorf("%s is in the table twice", row)
			}
			want[row] = g.answers
		}
	}
	check := func(row, method string, newOf func() any, preview readmodel.Screen) {
		words := make([]string, len(tableWriters))
		for i, by := range tableWriters {
			words[i] = answer(newOf(), method, by, preview)
		}
		if got := strings.Join(words, " "); got != want[row] {
			t.Errorf("%s answers %v\n\tgot:  %s\n\twant: %s", row, tableWriters, got, want[row])
		}
		delete(want, row)
	}
	for _, newOf := range tableUseCases {
		of := reflect.TypeOf(newOf())
		for m := range of.Methods() {
			row := of.Elem().Name() + "." + m.Name
			takes := map[reflect.Type]bool{}
			for in := range m.Type.Ins() {
				takes[in] = true
			}
			if !takes[reflect.TypeFor[actor.Actor]()] || notUseCases[row] {
				continue
			}
			one, many := takes[reflect.TypeFor[readmodel.Screen]()], takes[reflect.TypeFor[[]readmodel.Screen]()]
			if !one {
				check(row, m.Name, newOf, nil) // of a group: with no screen
			}
			if one || many {
				for kind, pv := range tablePreviews {
					check(row+"/"+kind, m.Name, newOf, pv)
				}
			}
		}
	}
	for row := range want {
		t.Errorf("%s is in the table and is no use case", row)
	}
}
