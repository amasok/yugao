package outbox

import (
	"fmt"
	"go/ast"
	"go/parser"
	gotoken "go/token"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/i18n"
)

// Every field of what is approved is in its fingerprint, and in the words that say what
// changed (#326): the fields are found by reflection and changed one at a time, so a field
// added to a payload and forgotten in its Digest or its *Changes fails here. One left out on
// purpose is in digestLeavesOut, with why.

// digestCase is how one kind of operation of one kind of approval is fingerprinted.
type digestCase struct {
	approval ApprovalKind
	kind     Kind
	payload  any // a value of the payload's type
	digest   func(p any, viewerID string) string
	changes  func(a, b any) []string // nil: it has no words of its own (why is in wordless)
}

// name is "<approval>/<kind>".
func (c digestCase) name() string { return string(c.approval) + "/" + string(c.kind) }

func digestCases() []digestCase {
	publish := func(k Kind, payload any, op func(p any) Op) digestCase {
		approved := func(p any, viewerID string) Fingerprint {
			o := op(p)
			o.Viewer.ID = viewerID
			return Approved([]Op{o})
		}
		return digestCase{ApprovalPublish, k, payload,
			func(p any, viewerID string) string { return approved(p, viewerID).Digest() },
			func(a, b any) []string { return Changes(approved(a, "U_me"), approved(b, "U_me")) }}
	}
	cases := []digestCase{
		publish(KindPush, PushPayload{}, func(p any) Op { v := p.(PushPayload); return Op{Kind: KindPush, Push: &v} }),
		publish(KindCreatePR, CreatePayload{}, func(p any) Op { v := p.(CreatePayload); return Op{Kind: KindCreatePR, Create: &v} }),
		{ApprovalPublish, KindRequest, RequestPayload{},
			func(p any, viewerID string) string { return RequestDigest(p.(RequestPayload), viewerID) }, nil},
		{ApprovalMerge, KindMerge, MergePayload{},
			func(p any, viewerID string) string { return MergeDigest(p.(MergePayload), viewerID) },
			func(a, b any) []string { return MergeChanges(a.(MergePayload), b.(MergePayload)) }},
		{ApprovalMerge, KindDeleteBranch, MergePayload{},
			func(p any, viewerID string) string { return DeleteBranchDigest(p.(MergePayload), viewerID) },
			func(a, b any) []string { return MergeChanges(a.(MergePayload), b.(MergePayload)) }},
		{ApprovalEdit, KindUpdatePR, EditPayload{},
			func(p any, viewerID string) string { return EditDigest(p.(EditPayload), viewerID) },
			func(a, b any) []string { return EditChangesIn(i18n.Ja, a.(EditPayload), b.(EditPayload)) }},
		{ApprovalArtifact, KindPutArtifact, ArtifactPayload{},
			func(p any, viewerID string) string { return ArtifactDigest(p.(ArtifactPayload), viewerID) },
			func(a, b any) []string { return ArtifactChangesIn(i18n.Ja, a.(ArtifactPayload), b.(ArtifactPayload)) }},
	}
	cases = append(cases, digestCase{ApprovalPublishStack, KindPublishStack, PublishStackPayload{},
		func(p any, viewerID string) string { return PublishStackDigest(p.(PublishStackPayload), viewerID) },
		func(a, b any) []string {
			return PublishStackChanges(a.(PublishStackPayload), b.(PublishStackPayload))
		}})
	for _, k := range []Kind{KindPush, KindReply, KindComment, KindResolve, KindRequest, KindPendingReview, KindReviewBody} {
		cases = append(cases, digestCase{ApprovalRespond, k, RespondPayload{},
			func(p any, viewerID string) string { return RespondDigest(k, p.(RespondPayload), viewerID) },
			func(a, b any) []string { return RespondChanges(k, a.(RespondPayload), b.(RespondPayload)) }})
	}
	for _, k := range []Kind{KindReply, KindResolve, KindSubmitReview, KindPendingReview, KindReviewThread, KindReviewBody} {
		cases = append(cases, digestCase{ApprovalReview, k, ReviewPayload{},
			func(p any, viewerID string) string { return ReviewDigest(k, p.(ReviewPayload), viewerID) },
			func(a, b any) []string { return ReviewChanges(k, a.(ReviewPayload), b.(ReviewPayload)) }})
	}
	return cases
}

// wordless are the cases without words for what changed, and why.
var wordless = map[string]string{
	"publish_pr/request_reviews": "nothing of it is read again: one that does not match its fingerprint is held with a sentence of its own (app/reviewers.go)",
}

// digestLeavesOut are the fields that are not in the fingerprint, by case ("<approval>/*"
// for all of an approval's) and field, and why that is safe. All of them are in the
// signature, which covers the whole payload (SignedMessage).
//
// The fields of another kind of operation, which the approval leaves empty, are not here:
// TestDigestFieldsOfAnotherKindAreEmpty checks that they are.
var digestLeavesOut = map[string]map[string]string{
	"publish_pr/push_branch": {
		"Remote": "a name only: where the push goes is PushURL; the remote only says which tracking ref is moved afterwards, and what runs on push is read of it and compared with PushRuns",
	},
	"publish_pr/create_pr": {
		"RepoID": "GitHub's id of Owner/Name, read from GitHub for the screen, never chosen or shown; Owner and Name are in",
	},
	"respond_pr/*": {
		"Remote": "a name only, as the push of publish_pr's",
		"Lang":   "it only makes Body (the heading over the fix commits), and Body, which is what is sent, is in",
	},
	"merge_pr/delete_branch": {
		"Method": "how the merge was made: the deletion comes after it and does not use it",
	},
}

func leftOutWhy(c digestCase, field string) string {
	if why := digestLeavesOut[c.name()][field]; why != "" {
		return why
	}
	return digestLeavesOut[string(c.approval)+"/*"][field]
}

func TestEveryFieldIsInTheDigestAndTheWords(t *testing.T) {
	t.Parallel()
	used := map[string]bool{}
	for _, c := range digestCases() {
		t.Run(c.name(), func(t *testing.T) {
			empty := emptyFieldsOf(t, c)
			if (c.changes == nil) != (wordless[c.name()] != "") {
				t.Errorf("without words = %v, but in wordless = %v", c.changes == nil, wordless[c.name()] != "")
			}
			base := filled(t, c.payload)
			if c.digest(base, "U_me") == c.digest(base, "U_other") {
				t.Error("the fingerprint is the same for another viewer")
			}
			for _, ch := range changed(t, c.payload) {
				same := c.digest(base, "U_me") == c.digest(ch.value, "U_me")
				if leftOutWhy(c, ch.field) != "" {
					used[c.name()+" "+ch.field], used[string(c.approval)+"/* "+ch.field] = true, true
					if !same {
						t.Errorf("%s: in digestLeavesOut, but it changes the fingerprint (take it out)", ch.what)
					}
					continue
				}
				if empty[ch.field] {
					continue // another kind's
				}
				if same {
					t.Errorf("%s: the fingerprint stays the same: put %s in the digest, or in digestLeavesOut with why", ch.what, ch.field)
				}
				if c.changes != nil && len(c.changes(base, ch.value)) == 0 {
					t.Errorf("%s: no words say that it changed (the *Changes function)", ch.what)
				}
			}
			if c.changes != nil {
				if got := c.changes(base, filled(t, c.payload)); len(got) != 0 {
					t.Errorf("words for a payload that did not change: %q", got)
				}
			}
		})
	}
	for name, fields := range digestLeavesOut {
		for field := range fields {
			if !used[name+" "+field] {
				t.Errorf("digestLeavesOut[%q][%q]: no such case or field (take it out)", name, field)
			}
		}
	}
}

// Fingerprint itself: every field is in its Digest and its Changes, and comes back from the
// operations of an approval (Approved), which the sender compares with what is there now.
func TestEveryFieldOfTheFingerprint(t *testing.T) {
	t.Parallel()
	base := filled(t, Fingerprint{}).(Fingerprint)
	for _, ch := range changed(t, Fingerprint{}) {
		f := ch.value.(Fingerprint)
		if f.Digest() == base.Digest() {
			t.Errorf("%s: the fingerprint stays the same", ch.what)
		}
		if len(Changes(base, f)) == 0 {
			t.Errorf("%s: no words say that it changed", ch.what)
		}
	}
	base.TaskLink, base.Lang = TaskURL("1201"), "ja" // of their forms
	ops, err := NewApproval(Approval{By: actor.UserTUI, Token: strings.Repeat("a", TokenLen), Viewer: Viewer{ID: base.ViewerID}, Values: base})
	if err != nil {
		t.Fatal(err)
	}
	if got := Approved(ops); got != base {
		t.Errorf("Approved = %+v, want what was approved: %+v", got, base)
	}
}

// What runs on push is one digest in the payloads: every field of a PushRun is in it.
func TestEveryFieldOfAPushRun(t *testing.T) {
	t.Parallel()
	base := PushRunsDigest([]PushRun{filled(t, PushRun{}).(PushRun)})
	for _, ch := range changed(t, PushRun{}) {
		if PushRunsDigest([]PushRun{ch.value.(PushRun)}) == base {
			t.Errorf("%s: the digest stays the same", ch.what)
		}
	}
}

// The cases above are all there are: every pair KindOf allows, and every payload of Op.
func TestDigestCasesAreAll(t *testing.T) {
	t.Parallel()
	kinds, approvals := constsOf(t, "Kind"), constsOf(t, "ApprovalKind")
	if len(kinds) < 10 || len(approvals) < 5 {
		t.Fatalf("found the kinds %q and %q: too few", kinds, approvals)
	}
	have := map[string]bool{}
	types := map[reflect.Type]bool{}
	for _, c := range digestCases() {
		have[c.name()] = true
		types[reflect.TypeOf(c.payload)] = true
	}
	want := map[string]bool{}
	for _, a := range approvals {
		for _, k := range kinds {
			if KindOf(ApprovalKind(a), Kind(k)) {
				want[a+"/"+k] = true
			}
		}
	}
	if !reflect.DeepEqual(have, want) {
		t.Errorf("the cases are %v, want what KindOf allows: %v", have, want)
	}
	op := reflect.TypeFor[Op]()
	for i := range op.NumField() {
		if f := op.Field(i); f.Type.Kind() == reflect.Pointer && !types[f.Type.Elem()] {
			t.Errorf("Op.%s: no case has the payload %s", f.Name, f.Type)
		}
	}
}

// constsOf are the values of the package's string constants of type typ.
func constsOf(t *testing.T, typ string) []string {
	t.Helper()
	paths, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, path := range paths {
		if strings.HasSuffix(path, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(gotoken.NewFileSet(), path, nil, parser.SkipObjectResolution)
		if err != nil {
			t.Fatal(err)
		}
		for _, d := range f.Decls {
			g, ok := d.(*ast.GenDecl)
			if !ok || g.Tok != gotoken.CONST {
				continue
			}
			for _, s := range g.Specs {
				vs := s.(*ast.ValueSpec)
				if id, ok := vs.Type.(*ast.Ident); !ok || id.Name != typ {
					continue
				}
				for _, v := range vs.Values {
					lit, ok := v.(*ast.BasicLit)
					if !ok {
						t.Fatalf("%s: a constant of type %s that is not written as a string", path, typ)
					}
					s, err := strconv.Unquote(lit.Value)
					if err != nil {
						t.Fatal(err)
					}
					out = append(out, s)
				}
			}
		}
	}
	return out
}

// approvedOps are the operations of approvals made with everything they may hold: each kind
// of each approval, as it is queued. The approvals are returned too:
// TestApprovedOpsGiveEverything checks that nothing is missing in them.
func approvedOps(t *testing.T) (out []Op, approvals []any) {
	t.Helper()
	at := time.Date(2031, 5, 5, 12, 0, 0, 0, time.UTC)
	viewer := Viewer{ID: "U_me", Login: "me"}
	token := strings.Repeat("a", TokenLen)
	users, teams := []Reviewer{{ID: "U_a", Login: "alice"}}, []TeamReviewer{{ID: "T_a", Slug: "octo/core"}}
	add := func(approval any, ops []Op, err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		out, approvals = append(out, ops...), append(approvals, approval)
	}

	f := filled(t, Fingerprint{}).(Fingerprint)
	f.TaskLink, f.Lang = TaskURL("1201"), "ja"
	publish := Approval{ChangeID: "c_1", ApprovalID: "ap_1", PushID: "op_1", CreateID: "op_2", RequestID: "op_3", Token: token,
		By: actor.UserTUI, At: at, Remote: "origin", RepoID: "R_1", Viewer: viewer, Values: f, Users: users, Teams: teams}
	ops, err := NewApproval(publish)
	add(publish, ops, err)

	// Whole is filled in every field: the constructors must empty what is one operation's own.
	for _, pending := range []bool{false, true} {
		whole := filled(t, RespondPayload{}).(RespondPayload)
		whole.Lang, whole.Mode = "ja", ""
		talk := RespondOp{Kind: KindComment, Target: "t_2", ID: "op_4", Token: token, ReplyID: "r_2", Body: "talk"}
		if pending {
			whole.Mode, talk.Kind = ModePending, KindReviewBody
		}
		respond := RespondApproval{ChangeID: "c_1", ApprovalID: "ap_1", By: actor.UserTUI, At: at, Viewer: viewer, Whole: whole,
			PushID: "op_1", PendingID: "op_2",
			Ops: []RespondOp{
				{Kind: KindReply, Target: "t_1", ID: "op_3", Token: token, ThreadNodeID: "PRRT_1", ReplyID: "r_1", Body: "done"}, talk,
				{Kind: KindResolve, Target: "t_1", ID: "op_5", ThreadNodeID: "PRRT_1"},
				{Kind: KindRequest, ID: "op_6", Reviewers: users, Teams: teams},
			}}
		ops, err := NewRespondApproval(respond)
		add(respond, ops, err)

		all := filled(t, ReviewPayload{}).(ReviewPayload)
		event := EventComment
		all.Mode = ModeSubmit
		if pending {
			all.Mode, event = ModePending, ""
		}
		review := ReviewApproval{ChangeID: "c_1", ApprovalID: "ap_1", By: actor.UserTUI, At: at, Viewer: viewer, Whole: all, Event: event,
			Body:     &ReviewBody{ThreadID: "t_1", ReplyID: "r_1", Body: "all"},
			Lines:    []ReviewLine{{ThreadID: "t_2", ReplyID: "r_2", Path: "a.go", Side: "RIGHT", StartLine: 1, Line: 2, Body: "here"}},
			Replies:  []ReviewReply{{ThreadID: "t_3", ThreadNodeID: "PRRT_3", ReplyID: "r_3", Body: "yes", ID: "op_8", Token: token}},
			Resolves: []ReviewResolve{{ThreadID: "t_3", ThreadNodeID: "PRRT_3", ID: "op_9"}},
			OpIDs:    []string{"op_1", "op_2", "op_3"}, Tokens: []string{token, token}}
		ops, err = NewReviewApproval(review)
		add(review, ops, err)
	}

	hash := strings.Repeat("a", 64)
	merge := MergeApproval{ChangeID: "c_1", ApprovalID: "ap_1", ID: "op_1", DeleteID: "op_2", By: actor.UserTUI, At: at, Viewer: viewer, Merge: MergePayload{
		Owner: "octo", Name: "hello", Number: 1, PRNodeID: "PR_1", Branch: "feat/x", HeadOID: "bbb", BaseBranch: "main",
		BaseRepo: "octo/hello", Method: MethodSquash, Cleanup: &MergeCleanup{GHBranch: true,
			Base:     &CleanupBase{Branch: "main", OID: strings.Repeat("a", 40), Worktree: "/w/main", URL: "https://github.com/octo/hello.git", Runs: hash},
			Fix:      &CleanupTree{Path: "/w/fix", Branch: "yugao/fix-3"},
			Worktree: &CleanupTree{Path: "/w/x", Branch: "feat/x", Ignored: &CleanupIgnored{Count: 1, Digest: hash}},
			Branch:   "feat/x"}}}
	ops, err = NewMergeApproval(merge)
	add(merge, ops, err)

	stack := merge
	stack.Merge.Cleanup, stack.Merge.Number, stack.Merge.PRNodeID, stack.Merge.Stack = nil, 2, "PR_2", 40
	stack.Merge.Layers = []MergeLayer{{Number: 1, PRNodeID: "PR_1", Branch: "feat/w", HeadOID: "aaa", ChangeID: "c_0",
		Cleanup: &MergeCleanup{GHBranch: true, Branch: "feat/w"}},
		{Number: 2, PRNodeID: "PR_2", Branch: "feat/x", HeadOID: "bbb", ChangeID: "c_1", Cleanup: merge.Merge.Cleanup}}
	stack.DeleteIDs = []string{"op_2", "op_3"}
	ops, err = NewMergeApproval(stack)
	add(stack, ops, err)

	layers := PublishStackApproval{ApprovalID: "ap_1", ID: "op_1", Token: token, By: actor.UserTUI, At: at, Viewer: viewer, Stack: PublishStackPayload{
		Owner: "octo", Name: "hello", RepoID: "R_1", Remote: "origin", PushURL: "https://github.com/octo/hello.git", PushRuns: hash, Lang: "ja",
		Stack: true, AddTo: 40, With: []StackPR{{Number: 1, NodeID: "PR_1", Branch: "feat/w"}},
		Layers: []PublishLayer{{ChangeID: "c_0", Base: "feat/w", BaseOID: "aaa", Head: "feat/x", HeadOID: "bbb", Title: "x", Body: "b", Draft: true,
			TaskLink: TaskURL("1201"), Users: users, Teams: teams}, {ChangeID: "c_1", Base: "feat/x", BaseOID: "bbb", Head: "feat/y", HeadOID: "ccc", Title: "y"}}}}
	ops, err = NewPublishStackApproval(layers)
	add(layers, ops, err)

	edit := EditApproval{ChangeID: "c_1", ApprovalID: "ap_1", ID: "op_1", By: actor.UserTUI, At: at, Viewer: viewer, Edit: EditPayload{
		Owner: "octo", Name: "hello", Number: 1, PRNodeID: "PR_1", SetTitle: true, BeforeTitle: "a", AfterTitle: "b",
		SetBody: true, BeforeBody: "c", AfterBody: "d", ProposedBy: "agent:cli"}}
	ops, err = NewEditApproval(edit)
	add(edit, ops, err)

	artifact := ArtifactApproval{ChangeID: "c_1", ApprovalID: "ap_1", ID: "op_1", By: actor.UserTUI, At: at, Viewer: viewer, Artifact: ArtifactPayload{
		Owner: "octo", Name: "hello", Number: 1, PRNodeID: "PR_1", ViewerDBID: 7, ArtifactName: "test-report", Type: "generic",
		HasBefore: true, BeforeNumber: 2, BeforeSHA: hash, BeforeCommit: strings.Repeat("a", 40), AfterBody: "# report",
		CommitOID: strings.Repeat("b", 40), ProposedBy: "agent:cli"}}
	ops, err = NewArtifactApproval(artifact)
	add(artifact, ops, err)
	return out, approvals
}

// Every field of the approvals of approvedOps, and of the package's structs in them, is set
// in at least one value of its type. A new field that is not given there is empty in every
// operation, and would be taken for another kind's: not looked for in the fingerprint.
func TestApprovedOpsGiveEverything(t *testing.T) {
	t.Parallel()
	_, approvals := approvedOps(t)
	for _, f := range neverSet(approvals...) {
		t.Errorf("%s: no approval of approvedOps has it: give it a value there first, then see whether the fingerprint has it", f)
	}
}

func TestNeverSetFinds(t *testing.T) {
	t.Parallel()
	got := neverSet(RespondApproval{ChangeID: "c", Ops: []RespondOp{{Kind: KindReply, ID: "a"}, {Target: "t", Body: "b"}}},
		MergePayload{Cleanup: &MergeCleanup{Base: &CleanupBase{OID: "o"}}})
	for _, f := range []string{"RespondApproval.ApprovalID", "RespondOp.Token", "RespondOp.Teams", "MergePayload.Owner", "MergeCleanup.Fix", "CleanupBase.URL"} {
		if !slices.Contains(got, f) {
			t.Errorf("%s: never set, but not found in %q", f, got)
		}
	}
	for _, f := range []string{"RespondApproval.ChangeID", "RespondOp.Kind", "RespondOp.Target", "RespondOp.Body", "MergePayload.Cleanup", "CleanupBase.OID"} {
		if slices.Contains(got, f) {
			t.Errorf("%s: set, but found", f)
		}
	}
}

// neverSet are the fields ("Type.Field") of the package's structs in values that are empty in
// every value of their type.
func neverSet(values ...any) []string {
	set := map[string]bool{}
	var walk func(v reflect.Value)
	walk = func(v reflect.Value) {
		switch v.Kind() {
		case reflect.Pointer:
			if !v.IsNil() {
				walk(v.Elem())
			}
		case reflect.Slice:
			for i := range v.Len() {
				walk(v.Index(i))
			}
		case reflect.Struct:
			if v.Type().PkgPath() != reflect.TypeFor[Op]().PkgPath() {
				return // a time.Time: one value
			}
			for i := range v.NumField() {
				name := v.Type().Name() + "." + v.Type().Field(i).Name
				set[name] = set[name] || !v.Field(i).IsZero()
				walk(v.Field(i))
			}
		}
	}
	for _, v := range values {
		walk(reflect.ValueOf(v))
	}
	var out []string
	for name, ok := range set {
		if !ok {
			out = append(out, name)
		}
	}
	slices.Sort(out)
	return out
}

// payloadOf is the one payload of o.
func payloadOf(t *testing.T, o Op) any {
	t.Helper()
	var out any
	v := reflect.ValueOf(o)
	for i := range v.NumField() {
		if f := v.Field(i); f.Kind() == reflect.Pointer && !f.IsNil() {
			if out != nil {
				t.Fatalf("%s has two payloads", o.Kind)
			}
			out = f.Elem().Interface()
		}
	}
	if out == nil {
		t.Fatalf("%s has no payload", o.Kind)
	}
	return out
}

// emptyFieldsOf are the top fields of c's payload that are empty in every operation of its
// kind that an approval makes, though the approval was given everything: another kind's.
func emptyFieldsOf(t *testing.T, c digestCase) map[string]bool {
	t.Helper()
	empty := map[string]bool{}
	n := 0
	ops, _ := approvedOps(t)
	for _, o := range ops {
		a := o.ApprovalKind
		if a == "" {
			a = ApprovalPublish
		}
		if a != c.approval || o.Kind != c.kind {
			continue
		}
		v := reflect.ValueOf(payloadOf(t, o))
		for i := range v.NumField() {
			name := v.Type().Field(i).Name
			if n == 0 {
				empty[name] = true
			}
			if !v.Field(i).IsZero() {
				delete(empty, name)
			}
		}
		n++
	}
	if n == 0 {
		t.Fatalf("no approval of approvedOps has a %s", c.name())
	}
	return empty
}

// The fields each case leaves empty are these and no others: a field that is forgotten when
// an approval is made would be taken for another kind's, and is seen here instead.
func TestDigestFieldsOfAnotherKindAreEmpty(t *testing.T) {
	t.Parallel()
	respond := []string{"ThreadNodeID", "ReplyID", "Body", "Pending", "Reviewers", "Teams"}
	review := []string{"Event", "ReplyID", "Body", "Line", "Lines", "ThreadNodeID", "Pending"}
	but := func(all []string, own ...string) []string {
		return slices.DeleteFunc(slices.Clone(all), func(f string) bool { return slices.Contains(own, f) })
	}
	want := map[string][]string{
		"respond_pr/push_branch":     respond,
		"respond_pr/pending_review":  respond,
		"respond_pr/reply_thread":    but(respond, "ThreadNodeID", "ReplyID", "Body", "Pending"),
		"respond_pr/comment_pr":      append(but(respond, "ReplyID", "Body"), "Mode", "PendingCommit"), // sent at once only
		"respond_pr/review_body":     but(respond, "ReplyID", "Body"),
		"respond_pr/resolve_thread":  but(respond, "ThreadNodeID"),
		"respond_pr/request_reviews": but(respond, "Reviewers", "Teams"),
		"review_pr/pending_review":   review,
		"review_pr/submit_review":    append(but(review, "Event", "ReplyID", "Body", "Lines"), "PendingCommit"),
		"review_pr/review_thread":    but(review, "Line"),
		"review_pr/review_body":      but(review, "ReplyID", "Body"),
		"review_pr/reply_thread":     but(review, "ThreadNodeID", "ReplyID", "Body", "Pending"),
		"review_pr/resolve_thread":   but(review, "ThreadNodeID"),
		"merge_pr/delete_branch":     {"Cleanup", "Layers", "Stack"},
	}
	for _, c := range digestCases() {
		var got []string
		for f := range emptyFieldsOf(t, c) {
			got = append(got, f)
		}
		w := slices.Clone(want[c.name()])
		slices.Sort(got)
		slices.Sort(w)
		if !slices.Equal(got, w) {
			t.Errorf("%s: the fields left empty are %q, want %q (a new field: have approvedOps give it a value and the New*Approval put it in the payload; only one that is another kind's goes in want, and is then not looked for in this kind's fingerprint)", c.name(), got, w)
		}
	}
}

// change is a value with one field changed.
type change struct {
	field string // the top field
	what  string // the field's path, and how it was changed
	value any
}

// filled is a value of p's type with every field set, those inside it too.
func filled(t *testing.T, p any) any {
	t.Helper()
	v := reflect.New(reflect.TypeOf(p)).Elem()
	fill(t, v, v.Type().Name())
	return v.Interface()
}

func fill(t *testing.T, v reflect.Value, path string) {
	t.Helper()
	switch v.Kind() {
	case reflect.String:
		v.SetString("x-" + strings.ToLower(path))
	case reflect.Bool:
		v.SetBool(true)
	case reflect.Int, reflect.Int64:
		v.SetInt(7)
	case reflect.Pointer:
		v.Set(reflect.New(v.Type().Elem()))
		fill(t, v.Elem(), path)
	case reflect.Slice:
		v.Set(reflect.MakeSlice(v.Type(), 2, 2))
		for i := range v.Len() {
			fill(t, v.Index(i), fmt.Sprintf("%s[%d]", path, i))
		}
	case reflect.Struct:
		if v.Type() == reflect.TypeFor[time.Time]() { // of an Op; no payload has one
			v.Set(reflect.ValueOf(time.Date(2031, 5, 5, 12, 0, 0, 0, time.UTC)))
			return
		}
		for i := range v.NumField() {
			f := v.Type().Field(i)
			if !f.IsExported() {
				t.Fatalf("%s.%s: a field that is not exported is neither signed nor kept", path, f.Name)
			}
			fill(t, v.Field(i), path+"."+f.Name)
		}
	default:
		t.Fatalf("%s: a field of kind %s: teach fill and mutate to change it", path, v.Kind())
	}
}

// changed are the filled values of p's type with one field changed: each to another value and
// to none, those inside a pointer, a slice and a struct too, and a slice with one more, one
// less and its order turned.
func changed(t *testing.T, p any) []change {
	t.Helper()
	var out []change
	typ := reflect.TypeOf(p)
	for i := range typ.NumField() {
		field := typ.Field(i).Name
		// How many ways there are to change the field is known by trying them in turn.
		for n := 0; ; n++ {
			v := reflect.New(typ).Elem()
			fill(t, v, typ.Name())
			left := n
			how := mutate(v.Field(i), typ.Name()+"."+field, &left)
			if how == "" {
				break
			}
			out = append(out, change{field, how, v.Interface()})
		}
	}
	return out
}

// mutate changes v in the *n-th way, and says how ("": there are not that many).
func mutate(v reflect.Value, path string, n *int) string {
	turn := func() bool { *n--; return *n < 0 }
	if turn() {
		v.SetZero()
		return path + " emptied"
	}
	switch v.Kind() {
	case reflect.String:
		if turn() {
			v.SetString(v.String() + "-other")
			return path + " changed"
		}
	case reflect.Int, reflect.Int64:
		if turn() {
			v.SetInt(v.Int() + 1)
			return path + " changed"
		}
	case reflect.Pointer:
		return mutateInside(v.Elem(), path, n)
	case reflect.Struct:
		return mutateInside(v, path, n)
	case reflect.Slice:
		last := v.Len() - 1
		if turn() {
			v.Set(v.Slice(0, last))
			return path + " with one less"
		}
		if turn() {
			v.Set(reflect.Append(v, v.Index(0)))
			return path + " with one more"
		}
		if turn() {
			first := reflect.New(v.Type().Elem()).Elem()
			first.Set(v.Index(0))
			v.Index(0).Set(v.Index(last))
			v.Index(last).Set(first)
			return path + " in another order"
		}
		return mutate(v.Index(last), fmt.Sprintf("%s[%d]", path, last), n)
	}
	return ""
}

func mutateInside(v reflect.Value, path string, n *int) string {
	if v.Kind() != reflect.Struct {
		return mutate(v, path, n)
	}
	for i := range v.NumField() {
		if how := mutate(v.Field(i), path+"."+v.Type().Field(i).Name, n); how != "" {
			return how
		}
	}
	return ""
}
