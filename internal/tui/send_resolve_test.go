package tui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// The screen to send says which replies resolve their thread too, on the row and by the
// text: t is seen to turn it on and off, and a long path does not push it off the row.
func TestSendShowsResolveToo(t *testing.T) {
	t.Parallel()
	for _, l := range []i18n.Lang{i18n.Ja, i18n.En} {
		for _, w := range []int{60, 80, 120, 200} {
			for _, label := range []string{"filter.go:9 (you)", strings.Repeat("long/", 40) + "filter.go:9 (you)"} {
				m := theirsModel(w, 34, "body", sentThreads()...)
				m.lang = l
				m.stack = append(m.stack, reviewSend(readmodel.ReviewPreview{ChangeID: "chg_a", Repo: "acme/tasknote", Number: 42,
					HeadOID: strings.Repeat("a", 40), SendMode: readmodel.SendSubmit, Event: readmodel.ReviewComment,
					Replies: []readmodel.RespondItem{{ThreadID: "th_A", NodeID: "N", Kind: "reply_thread", Label: termsafe.Text(label), ReplyID: "rp_A",
						WrittenBy: "user:tui", AuthorKind: "user", Body: "ok", CanSend: true, Selected: true, CanResolve: true, Mine: true}}}))
				ss := reviewSendOf(m)
				row, after := tGhResolveToo.In(l), "送ったあと解決します"
				if l == i18n.En {
					after = "resolved once sent"
				}
				check := func(when string, want bool) {
					t.Helper()
					got := ansi.Strip(m.renderView(ss))
					onRow := false
					for _, s := range strings.Split(got, "\n") {
						onRow = onRow || strings.Contains(s, "[✓]") && strings.Contains(s, row)
					}
					if onRow != want {
						t.Errorf("%v width %d, %s: on the row %v, want %v\n%s", l, w, when, onRow, want, got)
					}
					if w >= 120 && strings.Contains(got, after) != want {
						t.Errorf("%v width %d, %s: by the text %v, want %v\n%s", l, w, when, !want, want, got)
					}
				}
				check("at first", false)
				ss.key(m, "t")
				check("after t", true)
				ss.key(m, "t")
				check("after t again", false)
			}
		}
	}
}
