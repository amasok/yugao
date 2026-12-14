package tui

import (
	"context"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// publishedModel is a Model on the overview of a published change of octo/hello, PR #1,
// with one GitHub thread whose comment's URL is url.
func publishedModel(t *testing.T, url string, opened *[]string) *Model {
	t.Helper()
	now := time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC)
	m := New(context.Background(), Options{Poll: -1, Now: func() time.Time { return now },
		OpenURL: func(u string) error { *opened = append(*opened, u); return nil }})
	m.width, m.height = 120, 40
	ov := readmodel.Overview{}
	ov.ID, ov.Repo, ov.Head, ov.Base, ov.State, ov.Turn, ov.PRNumber = "chg_1", "octo/hello", "feat/x", "main", "published", "user", 1
	ov.GH = &readmodel.GHBoard{State: "OPEN"}
	ov.Threads = []readmodel.Thread{{ID: "th_1", State: "open", GitHub: &readmodel.ThreadGitHub{Subject: "conversation", CanReply: true},
		Comments: []readmodel.Comment{{ID: "cm_1", Author: "github:rev", AuthorKind: "github", Body: "直して", External: true,
			GitHub: &readmodel.CommentGitHub{URL: termsafe.Text(url), Kind: "pr_comment", AuthorType: "User", Insider: true}}}}}
	m.changeID, m.ov = "chg_1", &ov
	m.pushView(m.oview)
	return m
}

// run runs cmd and what it gives back, as Bubble Tea would (without the timers).
func runCmd(m *Model, cmd tea.Cmd) {
	for i := 0; cmd != nil && i < 8; i++ {
		msg := cmd()
		if msg == nil {
			return
		}
		if b, ok := msg.(tea.BatchMsg); ok {
			for _, c := range b {
				runCmd(m, c)
			}
			return
		}
		if _, ok := msg.(doneMsg); !ok {
			return
		}
		cmd = func() tea.Msg { m.update(msg); return nil }
	}
}

// o opens only a comment's URL yugao makes again from checked parts: one a sandbox wrote
// in the store is refused (design.md 2.3, 5.6).
func TestResponseOpensOnlyCheckedURLs(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		url  string
		want string
	}{
		{"https://github.com/octo/hello/pull/1#issuecomment-12", "https://github.com/octo/hello/pull/1#issuecomment-12"},
		{"https://evil.example/login", ""},
		{"https://github.com/octo/other/pull/1#issuecomment-12", ""},
		{"https://github.com/octo/hello/pull/2#issuecomment-12", ""},
		{"https://github.com/octo/hello/pull/1#x\x1b]8;;https://evil.example\x07", ""},
	} {
		var opened []string
		m := publishedModel(t, tc.url, &opened)
		m.openResponse("th_1")
		runCmd(m, m.key(keyMsg("o")))
		got := ""
		if len(opened) > 0 {
			got = opened[0]
		}
		if got != tc.want {
			t.Errorf("%q: opened %q, want %q (status %q)", tc.url, got, tc.want, m.status)
		}
		if tc.want == "" && (!m.isErr || !strings.Contains(m.status, "開きません")) {
			t.Errorf("%q: status %q", tc.url, m.status)
		}
	}
}

// A published change whose link does not check out is never synced, so its pull request's
// state is not known: X closes it after asking (#16).
func TestCloseUnverifiedOnScreen(t *testing.T) {
	t.Parallel()
	var opened []string
	m := publishedModel(t, "", &opened)
	m.ov.GH = &readmodel.GHBoard{LinkUnverified: true}
	if !strings.Contains(m.overviewKeys(), "X 閉じる") {
		t.Errorf("keys = %q", m.overviewKeys())
	}
	m.key(keyMsg("X"))
	if m.confirm == nil || !strings.Contains(m.confirm.text, "PR の状態を確かめられません") {
		t.Fatalf("confirm = %+v, status %q", m.confirm, m.status)
	}
	// With the pull request open and the link checked, X is refused.
	m = publishedModel(t, "", &opened)
	m.key(keyMsg("X"))
	if m.confirm != nil || !strings.Contains(m.status, "PR が閉じられたときだけ") {
		t.Errorf("confirm = %+v, status %q", m.confirm, m.status)
	}
}
