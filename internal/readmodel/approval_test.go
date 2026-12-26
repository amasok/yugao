package readmodel

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"reflect"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/termsafe"
)

// approval show's output (openspec/changes/archive/2026-12-07-approval-show design-output.md 1 章, design.md 3.2・4・5 章).

var approvalAt = time.Date(2026, 12, 7, 9, 30, 0, 0, time.UTC)

func mine() review.Change {
	return review.Change{ID: "c_1", Role: review.RoleMine, HeadBranch: "feat/x", BaseBranch: "main", Turn: review.TurnUser,
		State: review.StatePublished, PRNumber: 41}
}

// How each field of the screens' data goes out (design.md 3.2): a field added to a screen
// must be put in one of these, so that it is not added to the TUI's screen only.
const (
	fieldOut    = "out"    // printed (maybe washed or cut)
	fieldGitHub = "github" // filled by the GitHub stage: not printed (left_to_tui)
	fieldScreen = "screen" // what the screen works with, not what is approved: not printed
	fieldSecret = "secret" // not printed (design.md 4.3)
	// fieldWeb: filled by the GitHub stage, or what the screen works with, and not printed
	// by approval show, but shown by `yugao web` in WebScreen.GitHub as the approval is
	// judged by it (openspec/changes/archive/2026-12-07-web-approval design.md 6.1).
	fieldWeb = "web"
)

var previewFields = map[string]map[string]string{
	"PublishPreview": {"ChangeID": fieldScreen, "Repo": fieldOut, "RepoID": fieldGitHub, "Viewer": fieldGitHub,
		"ViewerID": fieldGitHub, "Remote": fieldOut, "PushURL": fieldOut, "RemoteHas": fieldGitHub, "RemoteOID": fieldGitHub,
		"Base": fieldOut, "BaseOID": fieldOut, "BaseRef": fieldOut, "Head": fieldOut, "HeadOID": fieldOut, "Title": fieldOut,
		"Body": fieldOut, "Draft": fieldOut, "Commits": fieldOut, "Unresolved": fieldOut, "Local": fieldOut, "Unreviewed": fieldOut,
		"UnreviewedOf": fieldScreen, "Warnings": fieldOut, "Reapprove": fieldOut, "Changed": fieldOut, "PushRuns": fieldOut,
		// Said in Warnings, printed.
		"BodyThreads":  fieldScreen,
		"MorePushRuns": fieldOut, "PushRunsOf": fieldSecret, "TaskLink": fieldOut, "TaskFrom": fieldScreen,
		"TaskNote": fieldScreen, "TaskOff": fieldOut, "BodyWithTask": fieldScreen, "Reviewers": fieldOut,
		// (the layers below are said in Warnings: tAlsoLayers)
		"Stack": fieldScreen},
	"RespondPreview": {"ChangeID": fieldScreen, "Title": fieldScreen, "Repo": fieldOut, "Owner": fieldScreen, "Name": fieldScreen, "Number": fieldOut,
		"PRNodeID": fieldScreen, "Viewer": fieldGitHub, "ViewerID": fieldGitHub, "Remote": fieldOut, "PushURL": fieldOut,
		"Head": fieldOut, "LocalOID": fieldOut, "GitHubOID": fieldWeb, "Push": fieldOut, "Commits": fieldOut,
		"PushOff": fieldScreen, "Unreviewed": fieldOut, "UnreviewedOf": fieldScreen, "PushRuns": fieldOut, "MorePushRuns": fieldOut,
		"PushRunsOf": fieldSecret, "Replies": fieldOut, "Resolves": fieldOut, "Reviewers": fieldOut, "Warnings": fieldOut,
		"Reapprove": fieldOut, "Unshown": fieldWeb, "LineMemos": fieldScreen, "SendMode": fieldScreen, "PendingReview": fieldWeb,
		// The fix's (@f) commits are printed as the push's (Commits) and its marks among the
		// warnings; its worktree is a local path, not printed.
		"Fix": fieldScreen},
	"MergePreview": {"ChangeID": fieldScreen, "Repo": fieldOut, "Owner": fieldScreen, "Name": fieldScreen, "Number": fieldOut,
		"PRNodeID": fieldScreen, "Viewer": fieldGitHub, "ViewerID": fieldGitHub, "Head": fieldWeb, "HeadOID": fieldWeb,
		"Base": fieldWeb, "BaseRepo": fieldScreen, "Approvers": fieldWeb, "ReviewDecision": fieldWeb,
		"ChecksState": fieldWeb, "FailedChecks": fieldWeb, "MergeState": fieldWeb, "Mergeable": fieldWeb,
		"Methods": fieldScreen, "Method": fieldOut, "Warnings": fieldOut, "Notes": fieldOut, "Reapprove": fieldOut,
		"Cleanup": fieldScreen, "Stack": fieldScreen, "BaseFollowed": fieldScreen},
	"ReviewPreview": {"ChangeID": fieldScreen, "Repo": fieldOut, "Owner": fieldScreen, "Name": fieldScreen, "Number": fieldOut,
		"PRNodeID": fieldScreen, "Title": fieldOut, "Author": fieldOut, "Viewer": fieldGitHub, "ViewerID": fieldGitHub,
		"HeadOID": fieldWeb, "SendMode": fieldOut, "Event": fieldOut, "PendingReview": fieldWeb, "Body": fieldOut,
		"Lines": fieldOut, "Replies": fieldOut, "Resolves": fieldOut, "Warnings": fieldOut, "Reapprove": fieldOut,
		"Proposal": fieldOut,
		// Whether the kind is the proposal's (the kind itself is printed), and why the user's
		// setting is not used: the user's own setting is not told to the agents (#303).
		"FromProposal": fieldScreen, "ApproveProposalRefused": fieldSecret, "WithdrawnTold": fieldSecret,
		"EventPicked": fieldScreen,
		// Said in Warnings, printed.
		"OldBody": fieldScreen},
	"PushRun": {"Kind": fieldOut, "Name": fieldOut, "Value": fieldSecret, "Hidden": fieldOut, "Scope": fieldOut,
		"Origin": fieldOut, "InRepo": fieldOut, "Usual": fieldOut, "Command": fieldOut},
	"RespondItem": {"ThreadID": fieldScreen, "NodeID": fieldGitHub, "Kind": fieldOut, "Label": fieldOut, "ReplyID": fieldScreen,
		"WrittenBy": fieldOut, "AuthorKind": fieldOut, "Body": fieldOut, "Hidden": fieldOut, "CanSend": fieldOut, "Why": fieldOut,
		"Selected": fieldOut, "CanResolve": fieldScreen, "Resolve": fieldOut, "Mine": fieldScreen,
		"Memo": fieldScreen, "Proposal": fieldScreen, "Aside": fieldScreen},
	"ReviewItem": {"ThreadID": fieldScreen, "ReplyID": fieldScreen, "Label": fieldOut, "Path": fieldOut, "Side": fieldOut,
		"StartLine": fieldOut, "Line": fieldOut, "WrittenBy": fieldOut, "AuthorKind": fieldOut, "Body": fieldOut,
		"Hidden": fieldOut, "CanSend": fieldOut, "Why": fieldOut, "Selected": fieldOut, "Unpicked": fieldScreen,
		"Memo": fieldScreen, "Proposal": fieldScreen, "Aside": fieldScreen, "Capped": fieldScreen,
		// Whether there is one is printed (withdraw_suggested); its reason is not told to the
		// agents.
		"Suggested": fieldSecret},
}

func TestApprovalFieldsAreSorted(t *testing.T) {
	for _, v := range []any{PublishPreview{}, RespondPreview{}, MergePreview{}, ReviewPreview{}, PushRun{}, RespondItem{}, ReviewItem{}} {
		typ := reflect.TypeOf(v)
		table := previewFields[typ.Name()]
		var have []string
		for _, f := range reflect.VisibleFields(typ) {
			if f.Anonymous {
				continue // its fields are the type's (SendItem)
			}
			name := f.Name
			have = append(have, name)
			if _, ok := table[name]; !ok {
				t.Errorf("%s.%s: not sorted into what approval show prints and what it does not", typ.Name(), name)
			}
		}
		for name := range table {
			if !strings.Contains(","+strings.Join(have, ",")+",", ","+name+",") {
				t.Errorf("%s.%s: in the table, not in the type", typ.Name(), name)
			}
		}
	}
}

func respondIn() ApprovalScreenIn {
	return ApprovalScreenIn{Kind: ScreenRespond, AsOf: approvalAt, Respond: &RespondPreview{Repo: "octo/api", Number: 41,
		Remote: "origin", PushURL: "https://u:ghp_secret@github.com/octo/api.git", Head: "feat/x", LocalOID: strings.Repeat("a", 40), Push: true,
		Commits: []PublishCommit{{OID: strings.Repeat("a", 40), Subject: "fix"}},
		PushRuns: []PushRun{{Kind: "config", Name: "http.proxy", Value: "http://u:pass@p:8080"},
			{Kind: "config", Name: "url.https://u:TOKEN@github.com/.insteadof", Value: "x"},
			{Kind: "hook", Name: ".git/hooks/pre-push", Value: termsafe.Text("sha256:" + strings.Repeat("b", 64) + ", 12 バイト"), InRepo: true}},
		Replies: []RespondItem{
			{ThreadID: "t_seen", Kind: "reply_thread", Label: "a.go:12 (octocat)", WrittenBy: "agent:mcp:x", AuthorKind: "agent",
				Body: "直しました", CanSend: true, Selected: true},
			{ThreadID: "t_hidden", Kind: "reply_thread", Label: "b.go:1 (secret-login)", WrittenBy: "user:tui", AuthorKind: "user",
				Body: "ユーザーの書きかけ", CanSend: true, Selected: true}},
		Resolves:  []RespondItem{{ThreadID: "t_hidden", Kind: "resolve_thread", Label: "b.go:1 (secret-login)"}},
		Reviewers: []RespondReviewer{{Login: "rev", Selected: true}}}}
}

func TestApprovalOfRespond(t *testing.T) {
	ops := []outbox.Op{
		{Seq: 2, Kind: outbox.KindReply, ApprovalKind: outbox.ApprovalRespond, Target: "t_seen", State: outbox.Held,
			Digest: strings.Repeat("1", 64), ApprovedAt: approvalAt, Signature: "sig-not-out"},
		{Seq: 1, Kind: outbox.KindPush, ApprovalKind: outbox.ApprovalRespond, State: outbox.Done, Digest: strings.Repeat("2", 64),
			ApprovedAt: approvalAt},
		{Seq: 3, Kind: outbox.KindReply, ApprovalKind: outbox.ApprovalRespond, Target: "t_hidden", State: outbox.Held,
			Digest: strings.Repeat("3", 64), Result: outbox.Result{Message: "ユーザーの書きかけ"}},
	}
	a := ApprovalOf(approvalAt, mine(), []ApprovalScreenIn{respondIn(), {Kind: ScreenMerge, WhyNot: []string{"保留があります"}}},
		map[string]bool{"t_seen": true}, ops, ApprovalSchemaVersion)
	b, err := json.Marshal(a)
	if err != nil {
		t.Fatal(err)
	}
	out := string(b)
	for _, s := range []string{"secret-login", "ユーザーの書きかけ", "ghp_secret", "pass", "TOKEN", "sig-not-out", strings.Repeat("3", 64)} {
		if strings.Contains(out, s) {
			t.Errorf("%q is out: %s", s, out)
		}
	}
	s := a.Screens[0]
	if !s.Opens || s.TUIKey != "S" || s.HiddenItems == nil || *s.HiddenItems != 2 || s.AsOf == nil || !s.AsOf.Equal(approvalAt) ||
		s.Push == nil || !s.Push.Estimated || s.Push.PushURL != "https://***@github.com/octo/api.git" {
		t.Fatalf("screen = %s", out)
	}
	if r := s.Push.PushRuns; len(r) != 3 || r[0].HasValue == nil || !*r[0].HasValue || r[1].Name != "url.***.insteadof" ||
		r[2].Path != ".git/hooks/pre-push" || r[2].Size != 12 || r[2].SHA256 != strings.Repeat("b", 64) {
		t.Errorf("push runs = %+v", r)
	}
	reply := s.Sends[1]
	if reply.Op != "reply_thread" || reply.Author != "agent:mcp:x" || reply.AuthorKind != "agent" || *reply.External ||
		!*reply.LabelExternal || reply.Text.Body != "直しました" || reply.Text.Bytes != len("直しました") {
		t.Errorf("reply = %+v", reply)
	}
	if req := s.Sends[len(s.Sends)-1]; req.Op != "request_reviews" || req.Reviewers[0].Source != SourceReviewed {
		t.Errorf("request = %+v", req)
	}
	if m := a.Screens[1]; m.Opens || m.TUIKey != "M" || len(m.WhyNot) != 1 || m.Sends != nil || m.CheckedOnGitHub != nil {
		t.Errorf("merge = %+v", m)
	}
	r := a.Recorded
	if r == nil || r.SignatureChecked || r.HiddenOps != 1 || len(r.Ops) != 2 || r.Kind != "respond_pr" {
		t.Fatalf("recorded = %+v", r)
	}
	// The whole: [seq, kind, digest] in the order of seq, hidden operations too.
	rows, _ := json.Marshal([][]any{{1, "push_branch", strings.Repeat("2", 64)}, {2, "reply_thread", strings.Repeat("1", 64)},
		{3, "reply_thread", strings.Repeat("3", 64)}})
	sum := sha256.Sum256(rows)
	if r.Fingerprint != hex.EncodeToString(sum[:]) || r.Ops[0].Fingerprint != strings.Repeat("1", 64) {
		t.Errorf("fingerprints = %s, %s", r.Fingerprint, r.Ops[0].Fingerprint)
	}
}

// What is not trusted is washed and cut: unknown values are "?", bodies are cut at 4 KiB
// on a character's boundary, items over 50 are counted, and the whole stays within 512 KiB.
func TestApprovalOfBounds(t *testing.T) {
	in := respondIn()
	pv := in.Respond
	pv.Replies = nil
	big := strings.Repeat("あ", 2000) // 6000 bytes
	for i := 0; i < 300; i++ {
		pv.Replies = append(pv.Replies, RespondItem{ThreadID: "t", Kind: "weird_kind", Label: "l\x1b[31m", WrittenBy: "agent:cli",
			AuthorKind: "boss", Body: termsafe.Text(big + "‮"), CanSend: true, Selected: true})
	}
	a := ApprovalOf(approvalAt, mine(), []ApprovalScreenIn{in}, map[string]bool{"t": true}, nil, ApprovalSchemaVersion)
	s := a.Screens[0]
	if len(s.Sends) != MaxApprovalItems || s.MoreItems != 302-MaxApprovalItems {
		t.Fatalf("sends = %d, more %d", len(s.Sends), s.MoreItems)
	}
	x := s.Sends[1]
	if x.Op != "?" || x.AuthorKind != "?" || strings.Contains(x.Label.String(), "\x1b") || !x.Text.Truncated ||
		len(x.Text.Body) > MaxApprovalBody || !strings.HasSuffix(x.Text.Body.String(), "あ") || x.Text.Bytes != len(big) {
		t.Errorf("send = %+v (%d bytes)", x, len(x.Text.Body))
	}
	if n := jsonSize(a); n > MaxApprovalOutput {
		t.Errorf("size = %d", n)
	}
	// "<" is written as <: 4 KiB of them is 24 KiB of JSON; 50 of them do not fit.
	pv.Replies = nil
	for i := 0; i < 60; i++ {
		pv.Replies = append(pv.Replies, RespondItem{ThreadID: "t", Kind: "reply_thread", Label: "x", Body: termsafe.Text(strings.Repeat("<", 4096))})
	}
	a = ApprovalOf(approvalAt, mine(), []ApprovalScreenIn{in}, map[string]bool{"t": true}, nil, ApprovalSchemaVersion)
	if n := jsonSize(a); n > MaxApprovalOutput {
		t.Fatalf("size = %d", n)
	}
	omitted := 0
	for _, x := range a.Screens[0].Sends {
		if x.Text != nil && x.Text.BodyOmitted {
			omitted++
			if x.Text.Body != "" {
				t.Errorf("omitted, yet %d bytes", len(x.Text.Body))
			}
		}
	}
	if omitted == 0 || a.Screens[0].Sends[1].Text.BodyOmitted {
		t.Errorf("omitted %d; the first kept: %v", omitted, !a.Screens[0].Sends[1].Text.BodyOmitted)
	}
}

// The record's messages and the warnings are not trusted either: 300 operations and 50
// warnings a screen of "<" (6 bytes each as JSON) still keep the whole within the bound.
func TestApprovalOfBoundsRecordAndWarnings(t *testing.T) {
	lt := strings.Repeat("<", 2000)
	var ops []outbox.Op
	for i := range 300 {
		ops = append(ops, outbox.Op{Seq: i + 1, Kind: outbox.KindReply, State: outbox.Held, ApprovalKind: outbox.ApprovalRespond,
			Result: outbox.Result{Message: lt, Warning: lt}})
	}
	var screens []ApprovalScreenIn
	for range 4 {
		in := respondIn()
		for range 60 {
			in.Respond.Warnings = append(in.Respond.Warnings, termsafe.Text(lt))
		}
		screens = append(screens, in)
	}
	a := ApprovalOf(approvalAt, mine(), screens, map[string]bool{"t_seen": true}, ops, ApprovalSchemaVersion)
	if n := jsonSize(a); n > MaxApprovalOutput {
		t.Fatalf("size = %d", n)
	}
	if r := a.Recorded; r == nil || len(r.Ops)+r.MoreOps != 300 || len(r.Ops) > MaxApprovalItems {
		t.Errorf("recorded = %d ops, %d more", len(r.Ops), r.MoreOps)
	}
}

// The keys approval show promises (design-output.md 1 章): removing or renaming one is a
// new schema_version.
func TestApprovalKeys(t *testing.T) {
	keys := func(typ reflect.Type) string {
		var out []string
		for i := 0; i < typ.NumField(); i++ {
			name, _, _ := strings.Cut(typ.Field(i).Tag.Get("json"), ",")
			out = append(out, name)
		}
		sort.Strings(out)
		return strings.Join(out, ",")
	}
	for typ, want := range map[reflect.Type]string{
		reflect.TypeFor[Approval]():       "change,hidden_screens,lane,read_at,reason,recorded,schema_version,screens,status",
		reflect.TypeFor[ApprovalChange](): "base,change_id,head,pr_number,role,state,turn",
		reflect.TypeFor[ApprovalScreen](): "approval_group,as_of,changed,checked_on_github,hidden_items,kind,left_to_tui,link,more_items,opens,pr_number," +
			"push,reapprove,repo,sends,tui_key,warnings,why_not",
		reflect.TypeFor[ApprovalLink](): "author,base,head,head_oid,proposed_at,proposed_by,title",
		reflect.TypeFor[ApprovalPush](): "base,base_oid,base_ref,commits,estimated,head,head_oid,more_commits,more_push_runs," +
			"push_runs,push_url,remote,unreviewed",
		reflect.TypeFor[ApprovalPushRun]():  "command,has_value,in_repo,kind,name,origin,path,scope,sha256,size,usual",
		reflect.TypeFor[ApprovalArtifact](): "name,replaces,type",
		reflect.TypeFor[ApprovalSend](): "artifact,author,author_kind,can_send,draft,edit,event,external,label,label_external,line,method,op,path," +
			"proposed_by,proposed_event,proposed_reason,proposed_send_mode,resolve,reviewers,selected,send_mode,side,start_line,task_link,text,why,withdraw_suggested",
		reflect.TypeFor[ApprovalEdit]():       "after,before,inherited_markers,set_body,set_title,stale",
		reflect.TypeFor[ApprovalText]():       "body,body_external,body_omitted,bytes,hidden,title,title_external,truncated",
		reflect.TypeFor[ApprovalReviewer]():   "name,requested,selected,source,team",
		reflect.TypeFor[ApprovalRecorded]():   "approved_at,approved_by,fingerprint,hidden_ops,kind,lang,more_ops,ops,signature_checked",
		reflect.TypeFor[ApprovalRecordedOp](): "artifact,attempts,cleanup,draft,edit,fingerprint,message,op,pending,reviewers,state,url,verify,warning",
	} {
		if got := keys(typ); got != want {
			t.Errorf("%s keys = %s, want %s", typ.Name(), got, want)
		}
	}
}

func TestApprovalNotRead(t *testing.T) {
	a := ApprovalNotRead(approvalAt, ApprovalNoData, "データなし", 0)
	b, _ := json.Marshal(a)
	if a.Status != "nodata" || a.Screens == nil || a.Change != nil || !strings.Contains(string(b), `"screens":[]`) ||
		a.SchemaVersion != 3 {
		t.Errorf("approval = %s", b)
	}
	if v := ApprovalNotRead(approvalAt, ApprovalNoData, "", 2).SchemaVersion; v != 2 {
		t.Errorf("version 2 asked for, %d written", v)
	}
	if v := ApprovalNotRead(approvalAt, ApprovalNoData, "", 1).SchemaVersion; v != 1 {
		t.Errorf("version 1 asked for, %d written", v)
	}
	if ApprovalNotRead(approvalAt, "ok", "", 2).Status != "?" {
		t.Error("ok is not a status of a store not read")
	}
}

func TestApprovalRecordedLang(t *testing.T) {
	cases := []struct {
		name     string
		ops      []outbox.Op
		wantLang string
		hasKey   bool
	}{
		{"publish ja", []outbox.Op{{Kind: outbox.KindPush}, {Kind: outbox.KindCreatePR, Create: &outbox.CreatePayload{Lang: "ja"}}}, "ja", true},
		{"publish en", []outbox.Op{{Kind: outbox.KindPush}, {Kind: outbox.KindCreatePR, Create: &outbox.CreatePayload{}}}, "", false},
		{"respond ja", []outbox.Op{{Kind: outbox.KindReply, ApprovalKind: outbox.ApprovalRespond, Respond: &outbox.RespondPayload{Lang: "ja"}}}, "ja", true},
		{"respond en", []outbox.Op{{Kind: outbox.KindReply, ApprovalKind: outbox.ApprovalRespond, Respond: &outbox.RespondPayload{}}}, "", false},
		{"bad lang", []outbox.Op{{Kind: outbox.KindCreatePR, Create: &outbox.CreatePayload{Lang: "fr"}}}, "?", true},
		{"mixed lang", []outbox.Op{
			{Kind: outbox.KindPush, ApprovalKind: outbox.ApprovalRespond, Respond: &outbox.RespondPayload{Lang: "ja"}},
			{Kind: outbox.KindReply, ApprovalKind: outbox.ApprovalRespond, Respond: &outbox.RespondPayload{Lang: ""}},
		}, "?", true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			a := ApprovalOf(approvalAt, mine(), nil, map[string]bool{}, tc.ops, ApprovalSchemaVersion)
			if a.Recorded == nil || a.Recorded.Lang != tc.wantLang {
				t.Fatalf("recorded = %+v, want lang %q", a.Recorded, tc.wantLang)
			}
			b, err := json.Marshal(a.Recorded)
			if err != nil {
				t.Fatal(err)
			}
			if strings.Contains(string(b), `"lang"`) != tc.hasKey {
				t.Errorf("json = %s, want hasKey=%v", b, tc.hasKey)
			}
		})
	}
}
