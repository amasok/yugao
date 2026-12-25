package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// `yugao approval list` (openspec/changes/archive/2026-12-14-approval-list design-output.md 4 章).

type fakeListRepos struct {
	load app.ApprovalListLoad
	err  error
}

func (f fakeListRepos) Load(context.Context, string) (app.ApprovalListLoad, error) {
	return f.load, f.err
}

type fakeCands struct{ c review.ApprovalCandidates }

func (f fakeCands) ApprovalCandidates(context.Context, int) (review.ApprovalCandidates, error) {
	return f.c, nil
}

type fixedClock struct{}

func (fixedClock) Now() time.Time { return time.Date(2026, 12, 14, 10, 0, 0, 0, time.UTC) }

func listOf(mode string, repos app.ApprovalListRepos) ApprovalListOpener {
	return func(context.Context) (*app.ApprovalList, error) {
		return app.NewApprovalList(mode, repos, fixedClock{}), nil
	}
}

func runList(t *testing.T, open ApprovalListOpener, args ...string) (string, error) {
	t.Helper()
	cmd := ApprovalListCommand(open)
	cmd.SetArgs(args)
	var b bytes.Buffer
	cmd.SetOut(&b)
	cmd.SetErr(&bytes.Buffer{})
	err := cmd.ExecuteContext(context.Background())
	return b.String(), err
}

func TestApprovalListText(t *testing.T) {
	at := time.Date(2026, 12, 14, 9, 0, 0, 0, time.UTC)
	repos := fakeListRepos{load: app.ApprovalListLoad{Unscoped: 1, Entries: []app.ApprovalListEntry{
		{Scope: "acme/api", Store: fakeCands{review.ApprovalCandidates{Changes: []review.ApprovalCandidate{
			{ID: "chg_01J00000000000000000000AP1", Role: "mine", State: "open", Turn: "user", Title: "ログインを直す\x1b[2J",
				CreatedBy: "agent:cli", CreatedAt: at},
			{ID: "chg_01J00000000000000000000AP2", Role: "mine", State: "open", Turn: "agent", Title: "まだ", CreatedAt: at},
		}}}},
		{Scope: "acme/tools", Status: readmodel.CrossDuplicate, Reason: termsafe.TextOf("登録が重なっています")},
	}}}
	out, err := runList(t, listOf(readmodel.StatusFolder, repos))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"承認待ち 1 件・開けないもの 0 件 (登録 3 件", "acme/api", "P  PR を出す  ログインを直す", "agent:cli",
		"読まなかった登録", "acme/tools  登録が重なっています", "owner/name のない登録 1 件", "yugao approval show <change_id>"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in:\n%s", want, out)
		}
	}
	if strings.Contains(out, "まだ") || strings.ContainsRune(out, 0x1b) {
		t.Errorf("the agent's turn or an escape is shown:\n%s", out)
	}
	js, err := runList(t, listOf(readmodel.StatusFolder, repos), "--json")
	if err != nil {
		t.Fatal(err)
	}
	var l readmodel.ApprovalList
	if err := json.Unmarshal([]byte(js), &l); err != nil || len(l.Approvals) != 1 || l.Approvals[0].Kind != readmodel.ScreenPublish {
		t.Errorf("json = %s (%v)", js, err)
	}
}

// The number and the second line of a review (openspec/changes/archive/2026-12-23-approval-marks design.md 5.2).
func TestApprovalListTextReview(t *testing.T) {
	at := time.Date(2026, 12, 23, 1, 0, 0, 0, time.Local)
	head := strings.Repeat("a", 40)
	id := review.ChangeID("chg_01J00000000000000000000AP1")
	repos := fakeListRepos{load: app.ApprovalListLoad{Entries: []app.ApprovalListEntry{
		{Scope: "acme/api", Store: fakeCands{review.ApprovalCandidates{Changes: []review.ApprovalCandidate{
			{ID: string(id), Role: "theirs", State: "open", Turn: "user", Title: "ログインの失敗を数える", CreatedBy: "agent:cli", CreatedAt: at,
				HeadOID: head, PRNumber: 90, HasProposal: true, Proposal: review.ReviewProposal{ChangeID: id, Event: review.EventRequestChanges,
					HeadOID: strings.Repeat("b", 40), ProposedAt: at},
				Drafts: review.ReviewDrafts{Waiting: 4, WaitingSeen: 3, Accepted: 1, AcceptedSeen: 1, UpdatedAt: at.Add(9 * time.Hour),
					UpdatedAtSeen: at.Add(7 * time.Minute)}},
			{ID: "chg_01J00000000000000000000AP2", Role: "mine", State: "open", Turn: "user", Title: "並び順を覚える", CreatedBy: "agent:cli",
				CreatedAt: at.Add(time.Minute)},
		}}}},
	}}}
	out, err := runList(t, listOf(readmodel.StatusFolder, repos))
	if err != nil {
		t.Fatal(err)
	}
	want := "\n" +
		"  S  レビューを送る  #90  ログインの失敗を数える  agent:cli  12/23 01:00\n" +
		"     案: 変更の依頼 (12/23 01:00) ・ 受け入れ待ち 3 ・ 済み 1 ・ 下書き 12/23 01:07 ・ ほかの下書き 1 ・ ⚠ 案が古い\n"
	// (The time of the draft not handed, 10:00, is not told.)
	if !strings.Contains(out, want) || strings.Contains(out, "10:00") ||
		!strings.Contains(out, "  P  PR を出す            並び順を覚える          agent:cli  12/23 01:01\n") {
		t.Errorf("out:\n%s\nwant:\n%s", out, want)
	}
	var b bytes.Buffer
	l := approvalListOf(readmodel.StatusRepo, at, []readmodel.ApprovalItem{readmodel.ApprovalItemOf(readmodel.ApprovalItemIn{
		ChangeID: string(id), Kind: readmodel.ScreenReview, Summary: "T", CreatedBy: "agent:cli", CreatedAt: at, Lane: "prj-a",
		Review: readmodel.ReviewMarksIn{Drafts: review.ReviewDrafts{Waiting: 2}}})},
		[]readmodel.ApprovalListRepo{{Status: readmodel.CrossOK, Approvals: 1}})
	writeApprovalList(&b, i18n.En, l, "")
	if !strings.Contains(b.String(), "\n  [prj-a]  S  send review  T  agent:cli  12/23 01:00\n"+
		"              no proposal · 0 to accept · 0 ready · 2 other drafts\n") {
		t.Errorf("en:\n%s", b.String())
	}
}

func TestApprovalListTextEnglishAndNone(t *testing.T) {
	var b bytes.Buffer
	writeApprovalList(&b, i18n.En, approvalListOf(readmodel.StatusFolder, time.Now(), nil,
		[]readmodel.ApprovalListRepo{{Scope: "acme/api", Status: readmodel.CrossOK}}), "")
	if !strings.Contains(b.String(), "nothing awaits approval (1 registered)") || strings.Contains(b.String(), "lane") {
		t.Errorf("out = %q", b.String())
	}
}

// #224: narrowed by --lane, the text says so even with nothing listed.
func TestApprovalListTextLaneWithNone(t *testing.T) {
	for _, mode := range []string{readmodel.StatusFolder, readmodel.StatusRepo} {
		var b bytes.Buffer
		writeApprovalList(&b, i18n.En, approvalListOf(mode, time.Now(), nil,
			[]readmodel.ApprovalListRepo{{Scope: "acme/api", Status: readmodel.CrossOK}}), "prj-a")
		if !strings.Contains(b.String(), "narrowed to lane prj-a (--lane)") {
			t.Errorf("%s: out = %q", mode, b.String())
		}
	}
	var b bytes.Buffer
	writeApprovalList(&b, i18n.Ja, approvalListOf(readmodel.StatusRepo, time.Now(), nil, nil), "prj-a")
	if !strings.Contains(b.String(), "レーン prj-a で絞っています") {
		t.Errorf("ja: out = %q", b.String())
	}
	// Run as the command: the lane of --lane reaches the text.
	cmd := ApprovalListCommand(listOf(readmodel.StatusRepo, fakeListRepos{}))
	cmd.SetArgs(nil)
	b.Reset()
	cmd.SetOut(&b)
	cmd.SetErr(&bytes.Buffer{})
	if err := cmd.ExecuteContext(context.WithValue(context.Background(), laneKey{}, review.Lane("prj-a"))); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(b.String(), "レーン prj-a で絞っています") {
		t.Errorf("command: out = %q", b.String())
	}
}

// A refused --repo is exit code 2.
func TestApprovalListRepoRefused(t *testing.T) {
	for _, e := range []error{app.ErrStatusRepoUnknown, app.ErrScopeDuplicated, app.ErrStatusRepoAmbiguous} {
		_, err := runList(t, listOf(readmodel.StatusFolder, fakeListRepos{err: e}), "--repo", "x")
		var ee *ExitError
		if !errors.As(err, &ee) || ee.Code != ExitUsage {
			t.Errorf("%v: err = %v", e, err)
		}
	}
	_, err := runList(t, listOf(readmodel.StatusRepo, fakeListRepos{}), "--repo", "x")
	var ee *ExitError
	if !errors.As(err, &ee) || ee.Code != ExitUsage || !errors.Is(err, app.ErrStatusRepoInRepo) {
		t.Errorf("in a repository: %v", err)
	}
}
