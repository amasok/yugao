package tui

import (
	"fmt"
	"testing"
)

// The + line is kept on the screen, even below many rows (the keys typed go to it, so the
// user cannot scroll to it).
func TestPublishReviewersPlusLineShown(t *testing.T) {
	t.Parallel()
	var names []string
	for i := range 45 {
		names = append(names, fmt.Sprintf("someone%d", i))
	}
	f := newRevFixture(t, names...)
	r := start(t, f.options())
	openPublish(r)
	r.waitFor("someone0")
	r.key("+")
	r.waitFor("名前 (octocat か org/team)")
	r.typeText("a/b/c")
	r.key("enter")
	r.waitFor("名前 (octocat か org/team): a/b/c")
}
