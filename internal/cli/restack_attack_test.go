package cli

import (
	"bytes"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
)

// The lines that begin with # are pasted with the commands, and a shell that does not
// take # as a comment when typed at (zsh by default) reads what follows it. A branch's
// name may hold the shell's characters, so none may stand unquoted in such a line, and no
// line may leave a quote open over the next ones.
func TestAttackRestackCommentLinesAreInert(t *testing.T) {
	t.Parallel()
	const head, onto = "y;$(id)`id`", "x&&$(id)"
	under := strings.Repeat("a", 40)
	q := func(s string) string { return "'" + s + "'" }
	r := readmodel.Restack{
		Reason: review.StaleLowerAdded, Stack: &readmodel.Stack{Trunk: "main"}, Remote: "origin",
		Lower: &readmodel.RestackLower{Number: 364, Head: onto, To: under},
		Steps: []readmodel.RestackStep{{RestackLayer: readmodel.RestackLayer{Position: 2, Head: head, Onto: onto, UnderOID: under},
			Command: "git rebase --onto " + q(onto) + " " + q(under) + " " + q(head)}},
		Push: "git push 'origin' " + q(head),
	}
	r.Commands = []string{r.Steps[0].Command, r.Push}
	for _, l := range []i18n.Lang{i18n.Ja, i18n.En} {
		var b bytes.Buffer
		writeRestack(&b, l, r)
		for _, line := range strings.Split(b.String(), "\n") {
			if !strings.HasPrefix(line, "#") {
				continue
			}
			// What is inside single quotes is inert.
			parts := strings.Split(line, "'")
			if len(parts)%2 == 0 {
				t.Errorf("%v: a quote is left open: %q", l, line)
				continue
			}
			for i := 0; i < len(parts); i += 2 {
				if strings.Contains(parts[i], "$(") || strings.ContainsAny(parts[i], "`;&") {
					t.Errorf("%v: the shell's characters unquoted: %q", l, line)
					break
				}
			}
		}
	}
}
