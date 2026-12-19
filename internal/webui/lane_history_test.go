package webui

import (
	"strings"
	"testing"
)

// #224 の 6: 承認を送っている間の「戻る」で、同じパスの履歴を 1 つ増やさない。移った先が
// 戻すパスと同じなら replaceState、違うときだけ pushState。
func TestPopstateWhileApprovingAddsNoSamePath(t *testing.T) {
	t.Parallel()
	b, err := assets.ReadFile("assets/app.js")
	if err != nil {
		t.Fatal(err)
	}
	js := string(b)
	start := strings.Index(js, `addEventListener("popstate"`)
	if start < 0 {
		t.Fatal("app.js has no popstate handler")
	}
	rest := js[start:]
	i := strings.Index(rest, "if (approving) {")
	if i < 0 {
		t.Fatal("the popstate handler has no approving branch")
	}
	j := strings.Index(rest[i:], "return;")
	if j < 0 {
		t.Fatal("the approving branch does not return")
	}
	branch := rest[i : i+j]
	for _, want := range []string{
		`const back = (current && screenPath(current)) || lanePathOf(lane);`,
		`if (location.pathname === back) history.replaceState({ lane: lane }, "", back);`,
		`else history.pushState({ lane: lane }, "", back);`,
	} {
		if !strings.Contains(branch, want) {
			t.Errorf("the approving branch has no %s:\n%s", want, branch)
		}
	}
	// pushState only in the else: not before the same-path check.
	if p, r := strings.Index(branch, "pushState"), strings.Index(branch, "replaceState"); p < 0 || r < 0 || p < r ||
		strings.Count(branch, "pushState") != 1 {
		t.Errorf("pushState is not only the else of the same-path check:\n%s", branch)
	}
}
