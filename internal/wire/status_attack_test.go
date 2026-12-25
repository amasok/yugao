package wire

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/readmodel"
)

// Attacks on `yugao status` (openspec/changes/archive/2026-12-05-status-jsondesign.md 3・5 章): a store a
// sandbox swapped or filled with hostile content is read as the cross-repo view reads it,
// and nothing is written.

func TestAttackStatusSwapsRefused(t *testing.T) {
	t.Parallel()
	cases := map[string]func(t *testing.T, repo string){
		"db is a link": func(t *testing.T, repo string) {
			p := filepath.Join(repo, ".git", "yugao", "yugao.db")
			good := filepath.Join(t.TempDir(), "good.db")
			b, _ := os.ReadFile(p)
			os.WriteFile(good, b, 0o600)
			os.Remove(p)
			os.Remove(p + "-wal")
			os.Remove(p + "-shm")
			os.Symlink(good, p)
		},
		"db is a hard link": func(t *testing.T, repo string) {
			p := filepath.Join(repo, ".git", "yugao", "yugao.db")
			if err := os.Link(p, filepath.Join(t.TempDir(), "other.db")); err != nil {
				t.Skip(err)
			}
		},
		"db is a fifo": func(t *testing.T, repo string) {
			p := filepath.Join(repo, ".git", "yugao", "yugao.db")
			os.Remove(p)
			os.Remove(p + "-wal")
			os.Remove(p + "-shm")
			if err := exec.Command("mkfifo", p).Run(); err != nil {
				t.Skip(err)
			}
		},
		"db is world readable": func(t *testing.T, repo string) {
			os.Chmod(filepath.Join(repo, ".git", "yugao", "yugao.db"), 0o644)
		},
		"yugao dir is a link": func(t *testing.T, repo string) {
			moved := filepath.Join(t.TempDir(), "yugao")
			os.Rename(filepath.Join(repo, ".git", "yugao"), moved)
			os.Symlink(moved, filepath.Join(repo, ".git", "yugao"))
		},
	}
	for name, spoil := range cases {
		t.Run(name, func(t *testing.T) {
			f := published(t)
			f.quiesce(t)
			spoil(t, f.repo.Dir)
			from := len(f.fake.Queries())
			done := make(chan struct{})
			var st readmodel.Status
			go func() { st = readStatus(t, f.repo.Dir); close(done) }()
			select {
			case <-done:
			case <-time.After(20 * time.Second):
				t.Fatal("status blocked")
			}
			if len(st.Repos) != 1 || st.Repos[0].Status == readmodel.CrossOK || len(st.Repos[0].Rows) != 0 {
				t.Errorf("a swapped store was read: %+v", st)
			}
			if st.Totals.ReposUnread != 1 || st.Totals.Changes != 0 {
				t.Errorf("totals = %+v", st.Totals)
			}
			if ops, _ := queriesOf(f, from); len(ops) != 0 {
				t.Errorf("GitHub was asked: %v", ops)
			}
		})
	}
}

// The MCP server's status names no other repository, registered or not.
func TestAttackMCPStatusHidesOtherRepositories(t *testing.T) {
	t.Parallel()
	f := published(t)
	folder := filepath.Dir(f.repo.Dir)
	mkRepo(t, filepath.Join(folder, "secret-web"))
	f.folderRegistered(t, "secret-web", "repo")
	s := f.openMCP(t)
	got, err := s.Status.Read(ctx)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(got)
	if strings.Contains(string(b), "secret-web") || len(got.Repos) != 1 {
		t.Errorf("status = %s", b)
	}
}

func TestAttackStatusHostileStoreContent(t *testing.T) {
	t.Parallel()
	cases := map[string][]string{
		"control title":   {"UPDATE changes SET title = char(27) || ']52;c;aGk=' || char(7) || char(8238) || 'x' || char(0x2066) || char(0x85)"},
		"control branch":  {"UPDATE changes SET head_branch = char(27) || '[2J' || char(7), base_branch = char(155) || 'x'"},
		"unknown turn":    {`PRAGMA ignore_check_constraints = ON`, `UPDATE changes SET turn = 'root'`},
		"control turn":    {`PRAGMA ignore_check_constraints = ON`, "UPDATE changes SET turn = char(27) || '[2J'"},
		"round negative":  {`UPDATE changes SET round = -9223372036854775808`},
		"round huge":      {`UPDATE changes SET round = 9223372036854775807`},
		"pr_number neg":   {`UPDATE changes SET pr_number = -5`},
		"pr_number huge":  {`UPDATE changes SET pr_number = 9223372036854775807`},
		"future updated":  {`UPDATE changes SET updated_at = '9999-12-31T23:59:59Z'`},
		"year past JSON":  {`UPDATE changes SET created_at = '9999-12-31T23:00:00-05:00', updated_at = '9999-12-31T23:00:00-05:00'`},
		"year before 1":   {`UPDATE changes SET created_at = '0000-01-01T00:00:00+05:00', updated_at = '0000-01-01T00:00:00+05:00'`},
		"zone of a day":   {`UPDATE changes SET created_at = '2026-12-25T00:00:00+24:00', updated_at = '2026-12-25T00:00:00+24:00'`},
		"checks not json": {`UPDATE pr_snapshots SET checks = '{{{'`},
		"many changes": {`WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i+1 FROM n WHERE i < 3000)
INSERT INTO changes (id, role, base_branch, head_branch, start_oid, base_oid, head_oid, turn, round, state, title, created_by, created_at, updated_at)
SELECT 'x'||i, 'mine', 'main', 'b'||i, 'o','o','o','user',0,'open','t','agent:cli','x', '2026-01-01T00:00:00Z' FROM n`},
	}
	for name, stmts := range cases {
		t.Run(name, func(t *testing.T) {
			f := published(t)
			f.quiesce(t)
			db := f.rawDB(t)
			db.SetMaxOpenConns(1)
			for _, s := range stmts {
				if _, err := db.Exec(s); err != nil {
					t.Fatalf("%s: %v", s, err)
				}
			}
			db.Close()
			git := filepath.Join(f.repo.Dir, ".git")
			before := fileSums(t, git)
			st := readStatus(t, f.repo.Dir)
			b, err := json.Marshal(st)
			if err != nil {
				t.Errorf("status as JSON: %v", err)
			}
			for _, bad := range []string{`\u001b`, `\u0007`, `\u009b`, `\u0085`, "‮", "⁦", `\u0000`} {
				if strings.Contains(string(b), bad) {
					t.Errorf("status has %q: %.300s", bad, b)
				}
			}
			if len(b) > 512<<10 {
				t.Errorf("status is %d bytes", len(b))
			}
			tt := st.Totals
			if tt.NeedsYou != tt.User+tt.Held+tt.Failed {
				t.Errorf("needs_you = %d, user+held+failed = %d", tt.NeedsYou, tt.User+tt.Held+tt.Failed)
			}
			for _, v := range []int{tt.Changes, tt.NeedsYou, tt.User, tt.Agent, tt.Sending, tt.Held, tt.Failed, tt.PRClosed, tt.Awaiting, tt.More} {
				if v < 0 {
					t.Errorf("negative total: %+v", tt)
				}
			}
			for _, r := range st.Repos {
				for _, row := range r.Rows {
					if row.PRNumber < 0 || row.Round < 0 {
						t.Errorf("negative row: %+v", row)
					}
					switch row.Turn {
					case "user", "agent", "?", "":
					default:
						t.Errorf("turn = %q", row.Turn)
					}
				}
			}
			if fileSums(t, git) != before {
				t.Error(".git changed")
			}
		})
	}
}
