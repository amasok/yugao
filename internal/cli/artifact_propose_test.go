package cli

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
)

// yugao artifact propose, and the proposals in list and show (openspec/changes/archive/2026-12-25-pr-artifacts
// design-write.md 3.3).

// runArtifact runs yugao artifact with args and no store: opened tells whether it got as
// far as opening one.
func runArtifact(t *testing.T, stdin string, args ...string) (err error, opened bool) {
	t.Helper()
	for _, c := range Commands(func(context.Context) (*Services, error) {
		opened = true
		return nil, errors.New("opened")
	}) {
		if c.Name() != "artifact" {
			continue
		}
		c.SetArgs(args)
		c.SetIn(strings.NewReader(stdin))
		c.SetOut(io.Discard)
		c.SetErr(io.Discard)
		c.SilenceUsage, c.SilenceErrors = true, true
		return c.ExecuteContext(context.Background()), opened
	}
	t.Fatal("no artifact command")
	return nil, false
}

// What cannot be a call is refused before anything is opened or read.
func TestArtifactProposeUsage(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	file := filepath.Join(dir, "body.md")
	if err := os.WriteFile(file, []byte("# b\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for name, args := range map[string][]string{
		"no name":             {"propose", "feat/x", "--body-file", file},
		"no body":             {"propose", "feat/x", "--name", "notes"},
		"withdraw and a body": {"propose", "feat/x", "--name", "notes", "--withdraw", "--body-file", file},
		"two changes":         {"propose", "feat/x", "feat/y", "--name", "notes", "--body-file", file},
		"show: both":          {"show", "feat/x", "2", "--draft", "notes"},
		"show: neither":       {"show", "feat/x"},
	} {
		err, opened := runArtifact(t, "", args...)
		var exit *ExitError
		if err == nil || opened || (errors.As(err, &exit) && exit.Code != ExitUsage) {
			t.Errorf("%s: err %v, opened %v", name, err, opened)
		}
	}
	// A file that is not there, and one over what a body may be read as, are refused before
	// the store is opened.
	big := filepath.Join(dir, "big.md")
	if err := os.WriteFile(big, []byte(strings.Repeat("a", maxBodyInput+1)), 0o600); err != nil {
		t.Fatal(err)
	}
	if err, opened := runArtifact(t, "", "propose", "feat/x", "--name", "notes", "--body-file", filepath.Join(dir, "none.md")); err == nil || opened {
		t.Errorf("a file not there: err %v, opened %v", err, opened)
	}
	if err, opened := runArtifact(t, "", "propose", "feat/x", "--name", "notes", "--body-file", big); !errors.Is(err, errBodyTooLong) || opened {
		t.Errorf("a file too long: err %v, opened %v", err, opened)
	}
	if err, opened := runArtifact(t, strings.Repeat("a", maxBodyInput+1), "propose", "feat/x", "--name", "notes", "--body-file", "-"); !errors.Is(err, errBodyTooLong) || opened {
		t.Errorf("a standard input too long: err %v, opened %v", err, opened)
	}
	// A call of the form gets as far as the store, with the file and with standard input.
	for _, args := range [][]string{
		{"propose", "feat/x", "--name", "notes", "--body-file", file},
		{"propose", "--name", "notes", "--body-file", "-"},
		{"propose", "feat/x", "--name", "notes", "--withdraw"},
		{"show", "feat/x", "--draft", "notes"},
	} {
		if err, opened := runArtifact(t, "# from stdin\n", args...); !opened || err == nil {
			t.Errorf("%v: err %v, opened %v", args, err, opened)
		}
	}
}

func sampleDrafts() []readmodel.ArtifactDraft {
	return []readmodel.ArtifactDraft{
		{Name: "notes", Type: "generic", BodyBytes: 12, ProposedBy: "user:tui", CreatedAt: "2031-05-05T11:00:00Z", UpdatedAt: "2031-05-05T11:30:00Z", ByUser: true},
		{Name: "test-report", Type: "generic", BodyBytes: 1204, ProposedBy: "agent:cli", CreatedAt: "2031-05-05T11:01:00Z", UpdatedAt: "2031-05-05T11:01:00Z", Replaces: 1},
	}
}

// The list has the proposals first, marked as not GitHub's; one shown has its body.
func TestWriteArtifactDrafts(t *testing.T) {
	t.Parallel()
	as := sampleArtifacts()
	as.Items, as.Stale, as.NotHanded = as.Items[:1], nil, 0
	as.Drafts = sampleDrafts()
	var b strings.Builder
	writeArtifacts(&b, i18n.Ja, as)
	want := "# 付ける案 (GitHub にはまだありません)\n" +
		"✎  notes  generic  12 バイト  案: user:tui  2031-05-05T11:30:00Z  新しく作る\n" +
		"✎  test-report  generic  1204 バイト  案: agent:cli  2031-05-05T11:01:00Z  #1 を置き換える\n" +
		"#1  test-report  generic  1204 バイト  @me  今の head  自分\n" +
		"# 読んだ時刻: 2031-05-05T12:00:00Z\n"
	if b.String() != want {
		t.Errorf("got:\n%s\nwant:\n%s", b.String(), want)
	}
	// Proposals alone, on a pull request whose artifacts were never read.
	b.Reset()
	writeArtifacts(&b, i18n.En, readmodel.Artifacts{Drafts: sampleDrafts()[1:]})
	if got := b.String(); !strings.HasPrefix(got, "# proposals (not on GitHub yet)\n✎  test-report  generic  1204 bytes  by agent:cli  2031-05-05T11:01:00Z  replaces #1\n") {
		t.Errorf("got:\n%s", got)
	}
	d := sampleDrafts()[1]
	d.Body = "# Report\n\nall green"
	b.Reset()
	writeArtifactDraft(&b, i18n.Ja, d)
	want = "# test-report  generic  1204 バイト  案: agent:cli  2031-05-05T11:01:00Z  #1 を置き換える\n" +
		"# 付ける案 (GitHub にはまだありません。送るのはユーザーの承認の後です)\n\n# Report\n\nall green\n"
	if b.String() != want {
		t.Errorf("got:\n%s\nwant:\n%s", b.String(), want)
	}
}

// --json: the list's drafts, one proposal under draft, and a list without proposals as it
// was (no key).
func TestArtifactDraftsJSON(t *testing.T) {
	t.Parallel()
	as := sampleArtifacts()
	as.Drafts, as.CanPropose = sampleDrafts(), true
	raw, err := json.Marshal(as)
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatal(err)
	}
	ds, _ := m["drafts"].([]any)
	if len(ds) != 2 || strings.Contains(string(raw), "can_propose") || strings.Contains(string(raw), "CanPropose") {
		t.Fatalf("list = %s", raw)
	}
	first, _ := ds[0].(map[string]any)
	if first["name"] != "notes" || first["by_user"] != true || first["proposed_by"] != "user:tui" || first["body_bytes"] != float64(12) {
		t.Errorf("a draft = %v", first)
	}
	if _, has := first["body"]; has {
		t.Errorf("a listed draft has a body: %v", first)
	}
	if plain, _ := json.Marshal(sampleArtifacts()); strings.Contains(string(plain), "drafts") {
		t.Errorf("a list without proposals = %s", plain)
	}
	d := sampleDrafts()[1]
	d.Body = "# Report\n"
	one, _ := json.Marshal(readmodel.ArtifactOne{Draft: &d})
	if string(one) != `{"draft":{"name":"test-report","type":"generic","body":"# Report\n","body_bytes":1204,"proposed_by":"agent:cli","created_at":"2031-05-05T11:01:00Z","updated_at":"2031-05-05T11:01:00Z","replaces":1}}` {
		t.Errorf("one = %s", one)
	}
	// An artifact read by its number is as it was: its own fields, no draft.
	a := sampleArtifacts().Items[0]
	byNumber, _ := json.Marshal(readmodel.ArtifactOne{Artifact: &a})
	plain, _ := json.Marshal(a)
	if string(byNumber) != string(plain) {
		t.Errorf("by number = %s\nwant %s", byNumber, plain)
	}
}
