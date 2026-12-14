package readmodel

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/review"
)

func TestOwnerReposOf(t *testing.T) {
	at := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	r := review.OwnerRepos{Owner: "ac\x1bme", Total: 5, Read: 4, More: 1, Hidden: 1, Repos: []review.OwnerRepo{
		{GitHub: "acme/api", Private: true, Visibility: "PRIVATE", DiskKiB: 7, PushedAt: at, DefaultBranch: "ma\x1b[2Jin"},
		{GitHub: "acme/old", Archived: true},
		{GitHub: "acme/web", DiskKiB: -1},
	}}
	got := OwnerReposOf(r, at, false)
	if len(got.Repos) != 2 || got.HiddenArchived != 1 || got.Hidden != 1 || got.More != 1 {
		t.Fatalf("got %+v", got)
	}
	if strings.ContainsRune(string(got.Owner), 0x1b) || strings.ContainsRune(string(got.Repos[0].DefaultBranch), 0x1b) {
		t.Errorf("not made safe: %q %q", got.Owner, got.Repos[0].DefaultBranch)
	}
	if got.Repos[1].DiskKiB != 0 || got.Repos[1].PushedAt != nil {
		t.Errorf("web %+v", got.Repos[1])
	}
	b, err := json.Marshal(got)
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{`"owner":`, `"total":5`, `"read":4`, `"more":1`, `"hidden_archived":1`, `"github":"acme/api"`,
		`"private":true`, `"visibility":"PRIVATE"`, `"archived":false`, `"fork":false`, `"disk_kib":7`, `"pushed_at":`, `"default_branch":`} {
		if !strings.Contains(string(b), key) {
			t.Errorf("no %s in %s", key, b)
		}
	}
	if all := OwnerReposOf(r, at, true); len(all.Repos) != 3 || all.HiddenArchived != 0 {
		t.Errorf("with archived: %+v", all)
	}
}
