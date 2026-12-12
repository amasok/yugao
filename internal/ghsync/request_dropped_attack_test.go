package ghsync

import (
	"context"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/testsupport/fakegithub"
)

func noControl(t *testing.T, s string) {
	t.Helper()
	for _, r := range s {
		if r < 0x20 || r == 0x7f || (r >= 0x80 && r < 0xa0) || r == 0x202e || r == 0x2066 {
			t.Errorf("message has control %U: %q", r, s)
		}
	}
}

// A name with terminal controls (an escape sequence, a bidi override, a newline) comes out
// of the message clean and on one line.
func TestAttackDroppedMessageIsTerminalSafe(t *testing.T) {
	s, _, p := senderWithServer(t)
	pr := p.Add(fakegithub.PR{Head: "feat/x", Base: "main"})
	p.Collaborators("nobody")
	evil := "bo\x1b]52;c;aGk=\x07b‮\nx"
	op := publishedRequest([]outbox.Reviewer{{ID: "U_evil", Login: evil}}, nil)
	r := s.RequestPublished(context.Background(), vf(t, op), pr.ID)
	if r.Outcome != outbox.Refused || !strings.Contains(r.Message, "協力者でないため") {
		t.Fatalf("report = %+v", r)
	}
	noControl(t, r.Message)
	if strings.Contains(r.Message, "\n") {
		t.Errorf("not one line: %q", r.Message)
	}
	// The team's slug and the asked ones go through it too.
	_, raw, _ := dropped([]string{"T_c", "U_x"}, "U_me", []outbox.Reviewer{{ID: "U_ok", Login: "a\x1b[2Jb"}, {ID: "U_x", Login: "x"}},
		[]outbox.TeamReviewer{{ID: "T_c", Slug: "o/c\x1b]0;x\x07"}})
	msg := clip(raw)
	noControl(t, msg)
	if strings.Contains(msg, "[2J") && strings.Contains(msg, "\x1b") {
		t.Errorf("escape left: %q", msg)
	}
}

// Many outsiders make a long message: it is cut at 200 characters, in characters not bytes.
func TestAttackDroppedMessageClippedAt200(t *testing.T) {
	s, _, p := senderWithServer(t)
	pr := p.Add(fakegithub.PR{Head: "feat/x", Base: "main"})
	p.Collaborators("nobody")
	var users []outbox.Reviewer
	for i := 0; i < 40; i++ {
		users = append(users, outbox.Reviewer{ID: "U_u" + strings.Repeat("x", i+1), Login: "日本語の名前" + strings.Repeat("あ", i)})
	}
	r := s.RequestPublished(context.Background(), vf(t, publishedRequest(users, nil)), pr.ID)
	if r.Outcome != outbox.Refused {
		t.Fatalf("report = %+v", r)
	}
	if n := utf8.RuneCountInString(r.Message); n != outbox.MaxMessage || !strings.HasSuffix(r.Message, "…") {
		t.Errorf("message has %d runes: %q", n, r.Message)
	}
	if !utf8.ValidString(r.Message) {
		t.Error("cut in the middle of a character")
	}
}

// Only some dropped: the others are named as asked; teams alone (no user to drop) is
// sent; an answer GitHub gave without the list is not a Sent.
func TestAttackRequestPartialTeamOnlyAndNoList(t *testing.T) {
	s, _, p := senderWithServer(t)
	pr := p.Add(fakegithub.PR{Head: "feat/x", Base: "main"})
	p.Collaborators("alice", "carol")
	ctx := context.Background()
	op := publishedRequest([]outbox.Reviewer{{ID: "U_alice", Login: "alice"}, {ID: "U_bob", Login: "bob"}, {ID: "U_carol", Login: "carol"}}, nil)
	r := s.RequestPublished(ctx, vf(t, op), pr.ID)
	if r.Outcome != outbox.Refused || !strings.Contains(r.Message, "@bob は協力者でない") || strings.Contains(r.Message, "@alice は") ||
		!strings.Contains(r.Message, "@alice・@carol には頼みました") {
		t.Errorf("partial: %+v", r)
	}
	// Teams only, even when nobody is a collaborator.
	p.Collaborators()
	op = publishedRequest(nil, []outbox.TeamReviewer{{ID: "T_core", Slug: "octo/core"}})
	if r := s.RequestPublished(ctx, vf(t, op), pr.ID); r.Outcome != outbox.Sent || r.Result.At.IsZero() {
		t.Errorf("team only: %+v", r)
	}
	// No reviewRequests in the answer: not Sent.
	p.OmitRequestList(true)
	op = publishedRequest([]outbox.Reviewer{{ID: "U_alice", Login: "alice"}}, nil)
	if r := s.RequestPublished(ctx, vf(t, op), pr.ID); r.Outcome == outbox.Sent {
		t.Errorf("no list taken as sent: %+v", r)
	}
}

// Dropped in both ways at once (an outsider and the author) say both reasons.
func TestAttackDroppedMessageBothReasons(t *testing.T) {
	_, msg, _ := dropped([]string{"U_bob", "U_me"}, "U_me", []outbox.Reviewer{{ID: "U_bob", Login: "bob"}, {ID: "U_me", Login: "me"}}, nil)
	for _, want := range []string{"@bob は協力者でないため", "@me は PR を出した本人のため"} {
		if !strings.Contains(msg, want) {
			t.Errorf("%q lacks %q", msg, want)
		}
	}
	if strings.Contains(msg, "には頼みました") {
		t.Errorf("nobody was asked: %q", msg)
	}
}
