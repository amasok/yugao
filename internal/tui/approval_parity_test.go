package tui

import (
	"context"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/wire"
)

// The TUI's confirmation screen and approval show are made from the same local stage
// (openspec/changes/archive/2026-12-07-approval-show design.md 3.2, design-output.md 4 章 同じものから作る):
// what the screen draws (the title, the body, the replies and their labels, head, base,
// the push URL) is in approval show's output too, with the same values.

func approvalOf(t *testing.T, f *pubFixture) readmodel.Approval {
	t.Helper()
	s, err := wire.OpenApproval(context.Background(), f.repo.Dir, wire.WithEnv(f.env))
	if err != nil {
		t.Fatal(err)
	}
	a, err := s.Show(context.Background(), "feat/x")
	if err != nil {
		t.Fatal(err)
	}
	if a.Status != readmodel.ApprovalOK {
		t.Fatalf("approval = %+v", a)
	}
	return a
}

func approvalScreen(t *testing.T, a readmodel.Approval, kind string) readmodel.ApprovalScreen {
	t.Helper()
	for _, s := range a.Screens {
		if s.Kind == kind && s.Opens {
			return s
		}
	}
	t.Fatalf("no open %s in %+v", kind, a.Screens)
	return readmodel.ApprovalScreen{}
}

func approvalSend(t *testing.T, s readmodel.ApprovalScreen, op string) readmodel.ApprovalSend {
	t.Helper()
	for _, x := range s.Sends {
		if x.Op == op && x.Text != nil {
			return x
		}
	}
	t.Fatalf("no %s in %+v", op, s.Sends)
	return readmodel.ApprovalSend{}
}

func TestApprovalShowMatchesThePublishScreen(t *testing.T) {
	t.Parallel()
	f := newPubFixture(t)
	title, body := "ログインを直す", "本文の一行目\n\n二段落目"
	if _, err := f.other.Review.UpdateDescription(context.Background(), agent, "", f.change, &title, &body); err != nil {
		t.Fatal(err)
	}
	r := start(t, f.options())
	r.waitFor("feat/x → main")
	r.key("enter")
	r.waitFor("P PR を出す")
	r.groupKey("P")
	r.waitFor("PR を出す ─ octo/hello")
	r.key("m") // the raw body, as approval show prints it
	r.waitFor("二段落目")

	a := approvalOf(t, f)
	s := approvalScreen(t, a, readmodel.ScreenPublish)
	create := approvalSend(t, s, "create_pr")
	if create.Text.Title.String() != title || create.Text.Body.String() != body || s.Push == nil {
		t.Fatalf("create = %+v, push %+v", create.Text, s.Push)
	}
	p := s.Push
	screen := r.screen()
	for _, w := range []string{title, "本文の一行目", "二段落目", p.PushURL.String(), p.Head.String() + " @ " + p.HeadOID[:7], p.Base.String() + " @ " + p.BaseOID[:7], "octo/hello"} {
		if !strings.Contains(screen, w) {
			t.Errorf("the TUI's screen lacks %q:\n%s", w, screen)
		}
	}
	if s.Repo != "octo/hello" || p.Head != "feat/x" || p.Base != "main" || p.HeadOID != f.repo.OID("feat/x") {
		t.Errorf("approval show's screen = %+v, push %+v", s, p)
	}
}

func TestApprovalShowMatchesTheRespondScreen(t *testing.T) {
	t.Parallel()
	f := newPubFixture(t)
	r := start(t, f.syncOptions())
	draftedOnScreen(t, f, r)
	r.key("S")
	r.waitFor("送るもの ─ octo/hello #1")
	r.waitFor("[//]: # (secret)")

	a := approvalOf(t, f)
	s := approvalScreen(t, a, readmodel.ScreenRespond)
	reply := approvalSend(t, s, "reply_thread")
	if !strings.HasPrefix(reply.Text.Body.String(), "3 にしました\n\n[//]: # (secret)") || reply.AuthorKind != "agent" || s.PRNumber != 1 {
		t.Fatalf("reply = %+v, screen %+v", reply, s)
	}
	screen := r.screen()
	for _, w := range []string{reply.Label.String(), "3 にしました", "[//]: # (secret)", "◆ agent:mcp:claude-code が書いた", "octo/hello #1"} {
		if !strings.Contains(screen, w) {
			t.Errorf("the TUI's screen lacks %q:\n%s", w, screen)
		}
	}
	if reply.Label != "a.go:3 (rev)" {
		t.Errorf("label = %q", reply.Label)
	}
}
