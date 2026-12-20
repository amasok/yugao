package tui

import (
	"errors"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
)

// The note of the revocations not recorded (#237 の 2) is told in both languages, with the
// count in the English singular and plural, and never when there is none.
func TestAttackRevokeFailedCountAndLanguage(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		lang i18n.Lang
		n    int
		want string
	}{
		{i18n.En, 1, "could not record the revocation of 1 approval done; it is recorded again at the next send"},
		{i18n.En, 2, "could not record the revocation of 2 approvals done; they are recorded again at the next send"},
		{i18n.En, 100000, "could not record the revocation of 100000 approvals done; they are recorded again at the next send"},
		{i18n.Ja, 1, "済んだ承認 1 件の取り消しを記録できませんでした。次に送るときに記録し直します"},
		{i18n.Ja, 7, "済んだ承認 7 件の取り消しを記録できませんでした。次に送るときに記録し直します"},
	} {
		m := &Model{lang: tc.lang}
		m.gotSend(sendMsg{res: readmodel.SendResult{RevokeFailed: tc.n}})
		if m.status != tc.want || !m.isErr {
			t.Errorf("%v n=%d: status %q (err %v), want %q as an error", tc.lang, tc.n, m.status, m.isErr, tc.want)
		}
	}
	for _, n := range []int{0, -1} {
		m := &Model{lang: i18n.En}
		m.gotSend(sendMsg{res: readmodel.SendResult{Sent: 1, Responded: []string{"c1"}, RevokeFailed: n}})
		if m.status != "sent the replies" || m.isErr {
			t.Errorf("n=%d: status %q (err %v)", n, m.status, m.isErr)
		}
	}
}

// With the send itself failed or stopped, the note follows the error and the line stays an
// error line.
func TestAttackRevokeFailedAfterAnError(t *testing.T) {
	t.Parallel()
	m := &Model{lang: i18n.En}
	m.gotSend(sendMsg{err: errors.New("boom"), res: readmodel.SendResult{RevokeFailed: 2}})
	if !m.isErr || !strings.HasPrefix(m.status, "boom") || !strings.Contains(m.status, "2 approvals") {
		t.Errorf("error + note: %q (err %v)", m.status, m.isErr)
	}
	m = &Model{lang: i18n.En}
	m.gotSend(sendMsg{res: readmodel.SendResult{Stopped: "held", RevokeFailed: 1}})
	if !m.isErr || !strings.HasPrefix(m.status, "held") || !strings.Contains(m.status, "1 approval done") {
		t.Errorf("stopped + note: %q (err %v)", m.status, m.isErr)
	}
	m = &Model{lang: i18n.En}
	m.gotSend(sendMsg{res: readmodel.SendResult{PRNumber: 3, PRURL: "https://example.test/pull/3", RevokeFailed: 1}})
	if !strings.HasPrefix(m.status, "made PR #3") || !strings.Contains(m.status, "; could not record") {
		t.Errorf("made + note: %q", m.status)
	}
}

// A send that said nothing of its own (nothing to send) does not take the line left by
// something else, an earlier success or an earlier error, into its own: the note is the
// line, and it is an error.
func TestAttackRevokeFailedDoesNotJoinAStaleLine(t *testing.T) {
	t.Parallel()
	for _, stale := range []struct {
		text string
		err  bool
	}{{"PR #3 を作りました https://example.test (o でブラウザで開く)", false}, {"古いエラー", true}} {
		m := &Model{}
		m.status, m.isErr = stale.text, stale.err
		m.gotSend(sendMsg{res: readmodel.SendResult{RevokeFailed: 1}})
		want := "済んだ承認 1 件の取り消しを記録できませんでした。次に送るときに記録し直します"
		if m.status != want || !m.isErr {
			t.Errorf("stale %q: status %q (err %v), want the note alone as an error", stale.text, m.status, m.isErr)
		}
	}
}
