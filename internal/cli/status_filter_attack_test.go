package cli

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/readmodel"
)

// Attacks on --repo and --author (openspec/changes/archive/2026-12-10-cross-organize/design.md 6 章).

func TestStatusAttackRefusedValues(t *testing.T) {
	for _, args := range [][]string{
		{"--repo", "api\x1b[31m"}, {"--repo", "API"}, {"--repo", "api "}, {"--repo", strings.Repeat("a", 101)},
		{"--author", strings.Repeat("a", 40)}, {"--author", "x[bot]"}, {"--author", "@alice"}, {"--author", "a\nb"},
		{"--author", "\x1b[31m"}, {"--author", "-"}, {"--author", " "},
	} {
		for _, extra := range [][]string{nil, {"--json"}, {"--json", "--reviews", "--planned"}} {
			out, code, peeks := runStatusFilter(t, readmodel.StatusFolder, append(append([]string{}, args...), extra...)...)
			if code != ExitUsage || peeks != 0 || out != "" {
				t.Errorf("%q %v: code %d, peeks %d, out %q", args, extra, code, peeks, out)
			}
		}
	}
}

// In a repository only --repo stops; --author works and an empty --repo is none.
func TestStatusAttackInRepository(t *testing.T) {
	out, code, _ := runStatusFilter(t, readmodel.StatusRepo, "--author", "@ME", "--json")
	if code != 0 {
		t.Fatalf("code %d: %s", code, out)
	}
	var st readmodel.Status
	if err := json.Unmarshal([]byte(out), &st); err != nil {
		t.Fatal(err)
	}
	if st.Filter == nil || st.Filter.Author != "@me" || st.Filter.Repo != "" {
		t.Errorf("filter %+v", st.Filter)
	}
	if out, code, _ = runStatusFilter(t, readmodel.StatusRepo, "--repo", ""); code != 0 || strings.Contains(out, "絞り込み") {
		t.Errorf("empty --repo: code %d, %q", code, out)
	}
	// The repository's own bad author is also a usage error, and --repo comes first.
	if _, code, peeks := runStatusFilter(t, readmodel.StatusRepo, "--author", "x[bot]"); code != ExitUsage || peeks != 0 {
		t.Errorf("code %d peeks %d", code, peeks)
	}
}

func TestStatusAttackAnotherAuthorLine(t *testing.T) {
	out, code, _ := runStatusFilter(t, readmodel.StatusFolder, "--author=Alice")
	if code != 0 || !strings.HasPrefix(out, "絞り込み: 作者 @Alice\n") || strings.Contains(out, "fix-") {
		t.Errorf("code %d: %q", code, out)
	}
	out, _, _ = runStatusFilter(t, readmodel.StatusFolder, "--repo", "api")
	if !strings.HasPrefix(out, "絞り込み: リポジトリ api\n") || strings.Contains(out, "fix-web") {
		t.Errorf("repo only: %q", out)
	}
}

func TestStatusAttackJSONShapeOfAnotherAuthor(t *testing.T) {
	out, code, _ := runStatusFilter(t, readmodel.StatusFolder, "--author", "alice", "--json")
	if code != 0 || strings.Contains(out, "null") {
		t.Fatalf("code %d: %s", code, out)
	}
	var st readmodel.Status
	if err := json.Unmarshal([]byte(out), &st); err != nil {
		t.Fatal(err)
	}
	if len(st.Repos) != 0 || st.Totals.Changes != 0 || st.Totals.NeedsYou != 0 {
		t.Errorf("status %+v", st)
	}
}

// Without a filter the JSON has no filter key.
func TestStatusAttackNoFilterKey(t *testing.T) {
	out, _, _ := runStatusFilter(t, readmodel.StatusFolder, "--json")
	if strings.Contains(out, `"filter"`) {
		t.Errorf("filter in %s", out)
	}
}
