package tui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The Asana line of the confirmation screen and t (openspec/changes/archive/2026-12-05-asana-task-link
// design.md 6 章).
func TestPublishTaskLinkKey(t *testing.T) {
	t.Parallel()
	f := newPubFixture(t)
	if err := os.WriteFile(filepath.Join(f.repo.Dir, ".asana.json"), []byte(`{"task": "1203455468597469"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	r := start(t, f.options())
	r.waitFor("feat/x → main")
	r.key("enter")
	r.waitFor("P PR を出す")
	r.key("P")
	r.waitFor("[x] https://app.asana.com/0/0/1203455468597469")
	r.waitFor(".asana.json から")
	r.waitFor("Asana のタスク: https://app.asana.com/0/0/1203455468597469")
	r.waitFor("y 承認して送る") // (t Asana is in ?: openspec key-hints design-screens.md 2.6)
	r.key("t")
	r.waitFor("[ ] 外しました")
	if strings.Contains(r.screen(), "Asana のタスク: https://") {
		t.Fatalf("the link is still in the body:\n%s", r.screen())
	}
	r.key("t")
	r.waitFor("[x] https://app.asana.com/0/0/1203455468597469")
	r.key("y")
	r.waitFor("PR #1 を作りました")
	if cs := f.pulls.Creates(); len(cs) != 1 || !strings.Contains(cs[0].Body, "Asana のタスク: https://app.asana.com/0/0/1203455468597469\n\n<!-- yugao:op=") {
		t.Errorf("creates = %+v", cs)
	}
}

// Left out with t and approved: no link is sent.
func TestPublishTaskLinkLeftOut(t *testing.T) {
	t.Parallel()
	f := newPubFixture(t)
	if err := os.WriteFile(filepath.Join(f.repo.Dir, ".asana.json"), []byte(`{"task": "12"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	r := start(t, f.options())
	r.waitFor("feat/x → main")
	r.key("enter")
	r.waitFor("P PR を出す")
	r.key("P")
	r.waitFor("[x] https://app.asana.com/0/0/12")
	r.key("t")
	r.waitFor("[ ] 外しました")
	r.key("y")
	r.waitFor("PR #1 を作りました")
	if cs := f.pulls.Creates(); len(cs) != 1 || strings.Contains(cs[0].Body, "asana") {
		t.Errorf("creates = %+v", cs)
	}
}

// A file that may not be used: its words, and no t.
func TestPublishTaskLinkNote(t *testing.T) {
	t.Parallel()
	f := newPubFixture(t)
	if err := os.WriteFile(filepath.Join(f.repo.Dir, ".asana.json"), []byte("{\"task\": \"\x1b]52;c;aGk=\x07\"}"), 0o600); err != nil {
		t.Fatal(err)
	}
	r := start(t, f.options())
	r.waitFor("feat/x → main")
	r.key("enter")
	r.waitFor("P PR を出す")
	r.key("P")
	// Raw control characters are no JSON: the file's form is wrong, and none of it shows.
	r.waitFor(".asana.json を読めません: 形が違います")
	if s := r.screen(); strings.Contains(s, "t Asana") || strings.Contains(s, "52;c") {
		t.Errorf("t is offered:\n%s", r.screen())
	}
}
