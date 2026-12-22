package tui

import (
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
)

// The input of a word the agent sees at once (c, C and r on one's own change) says so in
// its heading and its line of keys, whole on 80 columns, and never calls it a draft; on
// another person's pull request C's is still a draft.
func TestInputSaysWhoSeesIt(t *testing.T) {
	t.Parallel()
	const th = "th_talk0000001"
	open := map[string]func(t *testing.T, m *Model){
		"c": func(t *testing.T, m *Model) { onLine(t, m, "three"); keyCmd(m, "c") },
		"C": func(_ *testing.T, m *Model) { m.openWholeComment() },
		"r": func(t *testing.T, m *Model) { onHeading(t, m, th); keyCmd(m, "r") },
	}
	for name, do := range open {
		for _, state := range []string{"open", "published"} {
			for _, l := range []i18n.Lang{i18n.Ja, i18n.En} {
				m, _ := talkModel(talkThread(th, string(review.TalkOpen)))
				m.lang, m.ov.State, m.width = l, state, 80
				m.dview.built = ""
				do(t, m)
				if m.input == nil {
					t.Fatalf("%s %s: no input (%q)", name, state, m.status)
				}
				for _, preview := range []bool{false, true} {
					m.input.preview = preview
					s := screenOf(m)
					if strings.Contains(s, "下書き") || strings.Contains(s, "draft") {
						t.Errorf("%s %s %v: called a draft:\n%s", name, state, l, s)
					}
					if !strings.Contains(s, tInputKeySay.F(l, "ctrl+s")) || !strings.Contains(s, tInputKeyCancel.In(l)) {
						t.Errorf("%s %s %v: the line of keys:\n%s", name, state, l, s)
					}
					if !preview && !strings.Contains(s, tConvSayHead.In(l)) {
						t.Errorf("%s %s %v: the heading:\n%s", name, state, l, s)
					}
				}
			}
		}
	}

	m, _ := talkModel()
	m.ov.Role = string(review.RoleTheirs)
	m.openWholeComment()
	if s := screenOf(m); !strings.Contains(s, "下書きとして保存") || strings.Contains(s, "すぐ") {
		t.Errorf("another person's pull request:\n%s", s)
	}
}
