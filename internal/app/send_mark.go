package app

import (
	"context"
	"crypto/sha256"
	"errors"
	"strings"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/termsafe"
)

// The mark of a sending (openspec/changes/archive/2026-12-24-chrome-ask design.md 2.5): who sends across a
// connection that may be cut before the answer comes (the Chrome extension) makes 128
// random bits, and sends the same words again with the same mark. The message's id is made
// of the mark, so the first sending that came through late and the second one, in whatever
// order, write one message; the other gets the answer of the one written. Another text, or
// another place, with a mark used is refused.

// markLen is the length of a mark: 128 bits in lower case hexadecimal.
const markLen = 32

var (
	tSendMark = i18n.New("送信の印は 32 桁の 16 進数 (小文字) です", "the mark of a sending is 32 lower case hexadecimal digits")
	// ErrSendMark is a mark not of its form.
	ErrSendMark   = i18n.Errorf(tSendMark)
	tSendMarkUsed = i18n.New("この送信の印は、違う文か場所で使われています (新しい印で送り直してください)",
		"the mark of this sending was used for another text or place (send it with a new mark)")
	// ErrSendMarkUsed is a mark sent before with another text, place, change or writer.
	ErrSendMarkUsed = i18n.Errorf(tSendMarkUsed)
)

// messageID is the id of a new message by `by`: of the mark (the user's only) when there is
// one, else a new one.
func (r *Review) messageID(by actor.Actor, mark string) (string, error) {
	if mark == "" {
		return r.newID(review.PrefixMessage)
	}
	if !by.IsUser() {
		return "", actor.ErrUserOnly
	}
	return markedMessageID(mark)
}

// markedMessageID is the id of the message sent with mark: the first 128 bits of the mark's
// SHA-256 in an id's form.
func markedMessageID(mark string) (string, error) {
	if len(mark) != markLen || strings.Trim(mark, "0123456789abcdef") != "" {
		return "", inputErr("mark", ErrSendMark)
	}
	sum := sha256.Sum256([]byte(mark))
	return review.PrefixMessage + encodeULID([16]byte(sum[:16])), nil
}

// saidBefore is the message id made of a mark, when by said body on change id with it before
// (false when the mark was not used). ErrSendMarkUsed when it was used for something else.
func saidBefore(tx ReadTx, msgID string, by actor.Actor, id review.ChangeID, body string) (review.Message, bool, error) {
	m, err := tx.Message(msgID)
	if errors.Is(err, review.ErrNoMessage) {
		return review.Message{}, false, nil
	}
	if err != nil {
		return review.Message{}, false, err
	}
	// What the store reads has passed termsafe: the body sent is compared as it would read.
	if m.Author != by || m.ChangeID != id || m.Kind != review.MessageSay || m.Body != termsafe.String(body) {
		return review.Message{}, false, inputErr("mark", ErrSendMarkUsed)
	}
	return m, true, nil
}

// startedBefore is the thread in started with its mark before, and its first word (false
// when the mark was not used), read outside any write.
func (r *Review) startedBefore(ctx context.Context, msgID string, by actor.Actor, in CommentInput) (th review.Thread, m review.Message, ok bool, err error) {
	id, err := r.changeID(ctx, in.Change)
	if err != nil {
		return th, m, false, err
	}
	err = r.store.View(ctx, func(tx ReadTx) error {
		th, m, ok, err = startedBefore(tx, msgID, by, id, in)
		return err
	})
	return th, m, ok, err
}

// startedBefore is Review.startedBefore in tx, of change id.
func startedBefore(tx ReadTx, msgID string, by actor.Actor, id review.ChangeID, in CommentInput) (review.Thread, review.Message, bool, error) {
	m, ok, err := saidBefore(tx, msgID, by, id, in.Body)
	if err != nil || !ok {
		return review.Thread{}, review.Message{}, false, err
	}
	used := inputErr("mark", ErrSendMarkUsed)
	if m.ThreadID == "" {
		return review.Thread{}, review.Message{}, false, used
	}
	th, err := tx.Thread(m.ThreadID)
	if errors.Is(err, review.ErrNotFound) {
		return review.Thread{}, review.Message{}, false, used
	}
	if err != nil {
		return review.Thread{}, review.Message{}, false, err
	}
	// The word that made the thread, not one said on it later, and the same place.
	if th.CreatedBy != by || !th.CreatedAt.Equal(m.CreatedAt) || !startsAt(th, in) {
		return review.Thread{}, review.Message{}, false, used
	}
	m.OnSideOf(th)
	return th, m, true, nil
}

// startsAt reports whether th was made at the place in names (the lines of the title or body
// are not compared: they follow the text).
func startsAt(th review.Thread, in CommentInput) bool {
	if in.About != "" || th.About != nil {
		return th.About != nil && th.About.Part == in.About
	}
	a := in.lines()
	if a == nil || th.Anchor == nil {
		return a == nil && th.Anchor == nil
	}
	return a.Path == th.Anchor.Path && a.Side == th.Anchor.Side && a.StartLine == th.Anchor.StartLine && a.Line == th.Anchor.Line
}
