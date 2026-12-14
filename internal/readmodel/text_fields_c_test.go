package readmodel

import (
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/termsafe"
)

// The texts the CLI, the MCP tools and the Web show that mix the app's own words with what
// came from outside are termsafe.Text from #155 段 c (docs/design/termsafe-text.md); the
// next actions, the app's own words only, stay strings, as do the codes and the ids.
func TestTextFieldsOfStageC(t *testing.T) {
	text := reflect.TypeOf(termsafe.Text(""))
	texts := reflect.TypeOf([]termsafe.Text(nil))
	str := reflect.TypeOf("")
	for _, c := range []struct {
		v     any
		texts []string
		strs  []string
	}{
		{ChangeResult{}, nil, []string{"NextAction"}},
		{DetailResult{}, nil, []string{"NextAction"}},
		{RequestResult{}, []string{"Warnings"}, []string{"NextAction"}},
		{AddressedResult{}, nil, []string{"NextAction"}},
		{WaitResult{}, nil, []string{"NextAction", "Status"}},
		{Status{}, []string{"Note"}, []string{"Mode"}},
		{Diff{}, []string{"Note"}, []string{"BaseOID", "HeadOID", "Range"}},
		{CrossRepo{}, []string{"Reason"}, []string{"Name", "Status", "Key"}},
		{RepoNote{}, []string{"Text"}, []string{"Key", "Repo", "Kind"}},
		{CrossSyncNote{}, []string{"Text"}, []string{"Key", "Repo", "ChangeID"}},
		{PlannedNote{}, []string{"Text"}, []string{"Key", "Repo"}},
		{StatusPlanned{}, []string{"Reason"}, []string{"State"}},
		{StatusReviews{}, []string{"DirectNote", "TeamNote"}, []string{"State", "DirectNoteKind", "TeamNoteKind"}},
		{FFGuide{}, []string{"Text"}, []string{"Reason"}},
		{PublishReviewer{}, []string{"Why"}, []string{"ID", "Source"}},
		{PublishPreview{}, []string{"Warnings"}, []string{"UnreviewedOf"}},
		{FFResult{}, []string{"Warnings"}, nil},
		{Approval{}, []string{"Reason"}, []string{"Status"}},
		{ApprovalChange{}, []string{"Head", "Base"}, []string{"ChangeID", "Role", "Turn", "State"}},
		{ApprovalScreen{}, []string{"WhyNot", "Changed", "Repo", "Warnings"}, []string{"Kind", "TUIKey"}},
		{ApprovalPush{}, []string{"Remote", "PushURL", "Head", "Base", "BaseRef"}, []string{"HeadOID", "BaseOID"}},
		{ApprovalCommit{}, []string{"Subject"}, []string{"OID"}},
		{ApprovalPushRun{}, []string{"Name", "Scope", "Origin", "Path"}, []string{"Kind", "SHA256"}},
		{ApprovalSend{}, []string{"Label", "Author", "Why", "TaskLink", "Path"}, []string{"Op", "AuthorKind", "Event", "SendMode", "Method", "Side"}},
		{ApprovalText{}, []string{"Title", "Body", "Hidden"}, nil},
		{ApprovalReviewer{}, []string{"Name"}, []string{"Source"}},
		{ApprovalRecordedOp{}, []string{"Message", "Warning", "Reviewers"}, []string{"Op", "State", "Fingerprint"}},
		{WebGitHub{}, []string{"Head", "Base", "Approvers", "FailedChecks"}, []string{"HeadOID", "GitHubOID", "ReviewDecision", "ChecksState", "MergeState", "Mergeable"}},
	} {
		ty := reflect.TypeOf(c.v)
		for _, name := range c.texts {
			if f, ok := ty.FieldByName(name); !ok || (f.Type != text && f.Type != texts) {
				t.Errorf("%s.%s is not termsafe.Text", ty.Name(), name)
			}
		}
		for _, name := range c.strs {
			if f, ok := ty.FieldByName(name); !ok || f.Type != str {
				t.Errorf("%s.%s is not string", ty.Name(), name)
			}
		}
	}
}

// What came from outside into those fields goes through termsafe once, where it is made a
// Text, and the JSON is the same string as before.
func TestStageCTextsAreSafe(t *testing.T) {
	evil := "x\x1b]52;c;ZXZpbA==\x07‮y"
	check := func(name string, s termsafe.Text) {
		t.Helper()
		if !termsafe.Safe(string(s)) || strings.ContainsAny(string(s), "\x1b\x07‮") {
			t.Errorf("%s = %q: not through termsafe", name, s)
		}
	}
	for _, w := range FromWarnings([]string{evil}) {
		check("RequestResult.Warnings", w)
	}
	check("Status.Note", StatusOf(StatusRepo, nil, time.Now(), evil).Note)
	check("StatusPlanned.Reason", PlannedNotRead(evil).Reason)
	r := ReviewsWithMine(Others{DirectNote: evil, TeamNote: evil, Notes: []RepoNote{{Text: termsafe.Text(evil)}}}, nil, nil, nil)
	check("StatusReviews.DirectNote", r.DirectNote)
	check("StatusReviews.TeamNote", r.TeamNote)
	check("StatusReviews.Notes", r.Notes[0].Text)
	check("FFGuide.Text", GuideFor(outbox.FFDirty, evil, "main", evil).Text)
	a := ApprovalNotRead(time.Now(), ApprovalUnreadable, evil, ApprovalSchemaVersion)
	check("Approval.Reason", a.Reason)
	b, err := json.Marshal(a)
	if err != nil || !strings.Contains(string(b), `"reason":"x]52;c;ZXZpbA==y"`) {
		t.Errorf("json %s %v", b, err)
	}
	c := review.Change{ID: "c", HeadBranch: evil, BaseBranch: evil}
	ap := ApprovalOf(time.Now(), c, []ApprovalScreenIn{{Kind: ScreenPublish, WhyNot: []string{evil}}}, nil, nil, ApprovalSchemaVersion)
	check("ApprovalChange.Head", ap.Change.Head)
	check("ApprovalScreen.WhyNot", ap.Screens[0].WhyNot[0])
}

var tTestCannotRead = i18n.New("読めません: %s", "cannot read: %s")

// MessageText is the exit of an error shown: worded in the language asked for, through
// termsafe once.
func TestMessageText(t *testing.T) {
	if got := MessageText(i18n.Ja, nil); got != "" {
		t.Errorf("nil = %q", got)
	}
	plain := errors.New("bad \x1b[2J‮name\nnext")
	if got := MessageText(i18n.En, plain); got != termsafe.TextOf(plain.Error()) || strings.Contains(string(got), "\x1b") {
		t.Errorf("plain = %q", got)
	}
	e := i18n.Errorf(tTestCannotRead, "\x1b]0;t\x07x")
	if got := MessageText(i18n.En, e); got != "cannot read: ]0;tx" {
		t.Errorf("en = %q", got)
	}
	if got := MessageText(i18n.Ja, e); got != "読めません: ]0;tx" {
		t.Errorf("ja = %q", got)
	}
}
