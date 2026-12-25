package main

import (
	"database/sql"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/testsupport/gitfixture"
)

// The settings' [github] artifacts = false (#387) reaches `yugao approval show` and
// `yugao approval list`: neither tells of a proposal of an artifact. Settings that cannot
// be read may have turned them off: the same.
func TestApprovalCommandsWithoutArtifacts(t *testing.T) {
	r := gitfixture.New(t)
	r.Write("a.go", "1\n")
	r.Commit("base")
	r.Feature("feat/x", "a.go", "2\n")
	t.Chdir(r.Dir)
	var started struct{ Change struct{ ID string } }
	cliJSON(t, "", &started, "review", "start", "--title", "T")
	db, err := sql.Open("sqlite", "file:"+filepath.Join(r.Dir, ".git", "yugao", "yugao.db")+"?_pragma=busy_timeout(5000)")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	for _, q := range []string{
		`UPDATE changes SET state = 'published', pr_number = 1, pr_node_id = 'PR_1'`,
		`INSERT INTO artifact_drafts (change_id, name, body, proposed_by, created_at, updated_at)
  SELECT id, 'report', '# R', 'agent:cli', '2026-12-25T01:00:00Z', '2026-12-25T01:00:00Z' FROM changes`,
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range []struct {
		config string
		shown  bool
	}{
		{"", true},
		{"[github]\nartifacts = true\n", true},
		{"[github]\nartifacts = false\n", false},
		{"[github\n", false},
	} {
		langEnv(t, tc.config)
		for _, cmd := range []string{"show", "list"} {
			out, err := runCLI("approval", cmd, "--json")
			if err != nil {
				t.Errorf("approval %s with %q: %v", cmd, tc.config, err)
			}
			if strings.Contains(out, readmodel.ScreenArtifact) != tc.shown || !strings.Contains(out, readmodel.ScreenRespond) {
				t.Errorf("approval %s with %q: %s", cmd, tc.config, out)
			}
		}
	}
}
