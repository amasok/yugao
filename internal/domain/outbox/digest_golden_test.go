package outbox

import (
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/actor"
)

// The very bytes that are signed for an approval to review, to merge and to rewrite the title
// and body, and the fingerprints in them (openspec/changes/archive/2026-12-25-approval-flow design.md 3 章の 1).
// The approvals waiting in a store, and those recorded for the browser, were made with them:
// a change here makes them all unsendable. Those of publish_pr and respond_pr are in
// reviewers_attack_test.go.
//
// These are values the code gave on 2026-12-25. Do not write them again to make the test pass.

var (
	goldenAt     = time.Date(2031, 5, 5, 12, 0, 0, 7, time.UTC)
	goldenViewer = Viewer{ID: "U_me", Login: "me"}
)

const (
	goldenBase = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	goldenHead = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
)

// goldenOp is an operation's kind, its fingerprint, and what is signed before (head) and
// after (payload) the parts that are written the same for all of them.
type goldenOp struct {
	kind    Kind
	digest  string
	head    string
	payload string
}

func (g goldenOp) signed() string {
	return `["yugao-approval-v2",` + g.head + `,"user:tui",1935748800000000007,"` + g.digest + `","U_me","me",` + g.payload + `]`
}

func checkGolden(t *testing.T, ops []Op, err error, want []goldenOp) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
	if len(ops) != len(want) {
		t.Fatalf("%d operations, want %d", len(ops), len(want))
	}
	for i, o := range ops {
		if o.Kind != want[i].kind || o.Seq != i+1 {
			t.Errorf("operation %d is %s (seq %d), want %s", i+1, o.Kind, o.Seq, want[i].kind)
		}
		if o.Digest != want[i].digest {
			t.Errorf("%s: the fingerprint is %s, want %s", o.Kind, o.Digest, want[i].digest)
		}
		if got := string(SignedMessage(o)); got != want[i].signed() {
			t.Errorf("%s: the bytes signed are\n%s\nwant\n%s", o.Kind, got, want[i].signed())
		}
	}
}

func goldenReview(mode, event, pendingCommit string) ReviewApproval {
	token := func(c string) string { return strings.Repeat(c, TokenLen) }
	return ReviewApproval{ChangeID: "chg_1", ApprovalID: "apv_1", By: actor.UserTUI, At: goldenAt, Viewer: goldenViewer,
		Whole: ReviewPayload{Owner: "Octo", Name: "Hello", Number: 2, PRNodeID: "PR_2", HeadOID: goldenHead, Mode: mode, PendingCommit: pendingCommit},
		Event: event,
		Body:  &ReviewBody{ThreadID: "th_1", ReplyID: "rp_1", Body: "全体 <b>"},
		Lines: []ReviewLine{{ThreadID: "th_2", ReplyID: "rp_2", Path: "a.go", Side: "RIGHT", StartLine: 1, Line: 2, Body: "ここ"},
			{ThreadID: "th_3", ReplyID: "rp_3", Path: "b.go", Side: "LEFT", Line: 9, Body: "here"}},
		Replies:  []ReviewReply{{ThreadID: "th_4", ThreadNodeID: "PRRT_4", ReplyID: "rp_4", Body: "はい", ID: "op_r", Token: token("r")}},
		Resolves: []ReviewResolve{{ThreadID: "th_4", ThreadNodeID: "PRRT_4", ID: "op_v"}},
		OpIDs:    []string{"op_1", "op_2", "op_3", "op_4"}, Tokens: []string{token("a"), token("b"), token("c")}}
}

func TestGoldenReviewSubmitted(t *testing.T) {
	t.Parallel()
	const pr = `{"owner":"Octo","name":"Hello","number":2,"pr_node_id":"PR_2","head_oid":"` + goldenHead + `","send_mode":"submit",`
	ops, err := NewReviewApproval(goldenReview(ModeSubmit, EventRequestChanges, ""))
	checkGolden(t, ops, err, []goldenOp{
		{KindSubmitReview, "c28987e2e597787515c7387305520c03b8737e49e178149ae9c4caefca2dc15b",
			`"review_pr","op_1","apv_1","chg_1",1,"submit_review","","aaaaaaaaaaaaaaaaaaaaaa"`,
			pr + `"event":"REQUEST_CHANGES","reply_id":"rp_1","body":"全体 \u003cb\u003e","lines":[` +
				`{"thread_id":"th_2","reply_id":"rp_2","path":"a.go","side":"RIGHT","start_line":1,"line":2,"body":"ここ"},` +
				`{"thread_id":"th_3","reply_id":"rp_3","path":"b.go","side":"LEFT","line":9,"body":"here"}]}`},
		{KindReply, "ffb6a9121a12fe92ba20dd9e4ef6c3861f4ef78bceef72ea69576cd68f4461ec",
			`"review_pr","op_r","apv_1","chg_1",2,"reply_thread","th_4","rrrrrrrrrrrrrrrrrrrrrr"`,
			pr + `"reply_id":"rp_4","body":"はい","thread_node_id":"PRRT_4"}`},
		{KindResolve, "2e2bbefa11e843547805229eb6012104fd328b3542ac7b94180ef135b543351c",
			`"review_pr","op_v","apv_1","chg_1",3,"resolve_thread","th_4",""`,
			pr + `"thread_node_id":"PRRT_4"}`},
	})
}

func TestGoldenReviewStacked(t *testing.T) {
	t.Parallel()
	const pr = `{"owner":"Octo","name":"Hello","number":2,"pr_node_id":"PR_2","head_oid":"` + goldenHead + `","send_mode":"pending","pending_commit":"` + goldenBase + `"`
	ops, err := NewReviewApproval(goldenReview(ModePending, "", goldenBase))
	checkGolden(t, ops, err, []goldenOp{
		{KindPendingReview, "8dd74c137b3a0e71dffea4c8a3702246dcdde0c4f54c685098981c649155738d",
			`"review_pr","op_1","apv_1","chg_1",1,"pending_review","",""`, pr + `}`},
		{KindReviewThread, "8cbf3ca05696ef5efc3ca9cf4505f571bcc64198455fc85413ab27ebda3b4d63",
			`"review_pr","op_2","apv_1","chg_1",2,"review_thread","th_2","aaaaaaaaaaaaaaaaaaaaaa"`,
			pr + `,"line":{"thread_id":"th_2","reply_id":"rp_2","path":"a.go","side":"RIGHT","start_line":1,"line":2,"body":"ここ"}}`},
		{KindReviewThread, "ee4434afd42ef2e73c049ec1b02997380f2c626b2483383866e30a076c957b93",
			`"review_pr","op_3","apv_1","chg_1",3,"review_thread","th_3","bbbbbbbbbbbbbbbbbbbbbb"`,
			pr + `,"line":{"thread_id":"th_3","reply_id":"rp_3","path":"b.go","side":"LEFT","line":9,"body":"here"}}`},
		{KindReply, "db463be0b6052c496ba7ab9e3029c04e9e3b0d0abb6c20e2a004d6c0042358de",
			`"review_pr","op_r","apv_1","chg_1",4,"reply_thread","th_4","rrrrrrrrrrrrrrrrrrrrrr"`,
			pr + `,"reply_id":"rp_4","body":"はい","thread_node_id":"PRRT_4","pending":true}`},
		{KindReviewBody, "113cc02eb3d99e05868326cf92a573f8f68bc0c886c49057ee9fe1a44b871d0c",
			`"review_pr","op_4","apv_1","chg_1",5,"review_body","th_1","cccccccccccccccccccccc"`,
			pr + `,"reply_id":"rp_1","body":"全体 \u003cb\u003e"}`},
		{KindResolve, "a7d36524d048a85d9cd97c8d7661c34761558b160d899e11a702d8b77526ef7b",
			`"review_pr","op_v","apv_1","chg_1",6,"resolve_thread","th_4",""`,
			pr + `,"thread_node_id":"PRRT_4"}`},
	})
}

func goldenMerge(c *MergeCleanup) MergeApproval {
	return MergeApproval{ChangeID: "chg_1", ApprovalID: "apv_1", ID: "op_1", DeleteID: "op_2", By: actor.UserTUI, At: goldenAt, Viewer: goldenViewer,
		Merge: MergePayload{Owner: "Octo", Name: "Hello", Number: 1, PRNodeID: "PR_1", Branch: "feat/x", HeadOID: goldenHead, BaseBranch: "main",
			BaseRepo: "Octo/Hello", Method: MethodSquash, Cleanup: c}}
}

// goldenMergePR is the payload of goldenMerge without its last brace.
const goldenMergePR = `{"owner":"Octo","name":"Hello","number":1,"pr_node_id":"PR_1","branch":"feat/x","head_oid":"` + goldenHead +
	`","base_branch":"main","base_repo":"Octo/Hello","method":"SQUASH"`

func TestGoldenMerge(t *testing.T) {
	t.Parallel()
	ops, err := NewMergeApproval(goldenMerge(nil))
	checkGolden(t, ops, err, []goldenOp{
		{KindMerge, "efc1ca643c6392ccd8016d04a4f97fae5aa36463c4643bac5242924568f68fc3",
			`"merge_pr","op_1","apv_1","chg_1",1,"merge_pr","",""`, goldenMergePR + `}`},
	})
}

func TestGoldenMergeWithCleanup(t *testing.T) {
	t.Parallel()
	hash := strings.Repeat("c", 64)
	ops, err := NewMergeApproval(goldenMerge(&MergeCleanup{GHBranch: true,
		Base:     &CleanupBase{Branch: "main", OID: goldenBase, Worktree: "/w/main", URL: "https://github.com/octo/hello.git", Runs: hash},
		Fix:      &CleanupTree{Path: "/w/fix", Branch: "yugao/fix-1"},
		Worktree: &CleanupTree{Path: "/w/x", Branch: "feat/x", Ignored: &CleanupIgnored{Count: 3, Digest: hash}},
		Branch:   "feat/x"}))
	checkGolden(t, ops, err, []goldenOp{
		{KindMerge, "9077c6247998989423451a3278cc8b447b2a11c5b5b7218559ed4aa8a1ae9daf",
			`"merge_pr","op_1","apv_1","chg_1",1,"merge_pr","",""`,
			goldenMergePR + `,"cleanup":{"gh_branch":true,` +
				`"base":{"branch":"main","oid":"` + goldenBase + `","worktree":"/w/main","url":"https://github.com/octo/hello.git","runs":"` + hash + `"},` +
				`"fix":{"path":"/w/fix","branch":"yugao/fix-1"},` +
				`"worktree":{"path":"/w/x","branch":"feat/x","ignored":{"count":3,"digest":"` + hash + `"}},"branch":"feat/x"}}`},
		{KindDeleteBranch, "13c9ef1ff13f0f109f916a3d8d9ccd5d86da71065656a14a3c26ea40fbb17baa",
			`"merge_pr","op_2","apv_1","chg_1",2,"delete_branch","",""`, goldenMergePR + `}`},
	})
}

func TestGoldenEdit(t *testing.T) {
	t.Parallel()
	ops, err := NewEditApproval(EditApproval{ChangeID: "chg_1", ApprovalID: "apv_1", ID: "op_1", By: actor.UserTUI, At: goldenAt, Viewer: goldenViewer,
		Edit: EditPayload{Owner: "Octo", Name: "Hello", Number: 1, PRNodeID: "PR_1", SetTitle: true, BeforeTitle: "前", AfterTitle: "後 & x",
			SetBody: true, BeforeBody: "a\r\nb", AfterBody: "a\nc", ProposedBy: "agent:cli"}})
	checkGolden(t, ops, err, []goldenOp{
		{KindUpdatePR, "56012dfe1e9e7bf096045ef042296a6533ab9913d365676a85e0252bc9f93a9b",
			`"edit_pr","op_1","apv_1","chg_1",1,"update_pr","",""`,
			`{"owner":"Octo","name":"Hello","number":1,"pr_node_id":"PR_1","set_title":true,"before_title":"前","after_title":"後 \u0026 x",` +
				`"set_body":true,"before_body":"a\r\nb","after_body":"a\nc","proposed_by":"agent:cli"}`},
	})
}

// The artifact put on a pull request (#387): the values the code gave on 2026-12-25, when
// the kind was added.
func TestGoldenArtifact(t *testing.T) {
	t.Parallel()
	sha := strings.Repeat("c", 64)
	ops, err := NewArtifactApproval(ArtifactApproval{ChangeID: "chg_1", ApprovalID: "apv_1", ID: "op_1", By: actor.UserTUI, At: goldenAt, Viewer: goldenViewer,
		Artifact: ArtifactPayload{Owner: "Octo", Name: "Hello", Number: 1, PRNodeID: "PR_1", ViewerDBID: 583231, ArtifactName: "Test report.v2",
			Type: "generic", HasBefore: true, BeforeNumber: 2, BeforeSHA: sha, BeforeCommit: goldenBase, AfterBody: "# 結果 <b>\n\n- ok & done",
			CommitOID: goldenHead, ProposedBy: "agent:mcp:claude-code"}})
	checkGolden(t, ops, err, []goldenOp{
		{KindPutArtifact, "1dbc3b1dd854a477e2d337a071be1691ad939b5f1b6ae9981087afed8aace2b6",
			`"artifact_pr","op_1","apv_1","chg_1",1,"put_artifact","",""`,
			`{"owner":"Octo","name":"Hello","number":1,"pr_node_id":"PR_1","viewer_db_id":583231,"artifact_name":"Test report.v2","type":"generic",` +
				`"has_before":true,"before_number":2,"before_sha":"` + sha + `","before_commit":"` + goldenBase + `",` +
				`"after_body":"# 結果 \u003cb\u003e\n\n- ok \u0026 done","commit_oid":"` + goldenHead + `","proposed_by":"agent:mcp:claude-code"}`},
	})
}

// A new artifact (nothing of the name on GitHub) has the before's fields written all the
// same: false, 0 and "".
func TestGoldenArtifactNew(t *testing.T) {
	t.Parallel()
	ops, err := NewArtifactApproval(ArtifactApproval{ChangeID: "chg_1", ApprovalID: "apv_1", ID: "op_1", By: actor.UserTUI, At: goldenAt, Viewer: goldenViewer,
		Artifact: ArtifactPayload{Owner: "Octo", Name: "Hello", Number: 1, PRNodeID: "PR_1", ViewerDBID: 583231, ArtifactName: "report",
			Type: "generic", AfterBody: "ok", CommitOID: goldenHead, ProposedBy: "user:tui"}})
	checkGolden(t, ops, err, []goldenOp{
		{KindPutArtifact, "e3985c60400e418bd12f2c986208aa163daf56bbf5890d33e364022e195586ae",
			`"artifact_pr","op_1","apv_1","chg_1",1,"put_artifact","",""`,
			`{"owner":"Octo","name":"Hello","number":1,"pr_node_id":"PR_1","viewer_db_id":583231,"artifact_name":"report","type":"generic",` +
				`"has_before":false,"before_number":0,"before_sha":"","before_commit":"",` +
				`"after_body":"ok","commit_oid":"` + goldenHead + `","proposed_by":"user:tui"}`},
	})
}
