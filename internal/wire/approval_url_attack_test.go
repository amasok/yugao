package wire

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/workspace"
	"github.com/amasok/yugao/internal/xdg"
)

// recorded.ops[].url through the wire (hub-feed design.md 1・4 章, #214): the owner/name is
// the registration's, whichever way the reader is opened, and nothing asks GitHub.

var urlPlaceRE = regexp.MustCompile(`^https://github\.com/acme/api/pull/1#(discussion_r|issuecomment-|pullrequestreview-)[0-9]+$`)

// sentOnce is a fixture that sent a reply and a comment (respond_pr), its store closed.
func sentOnce(t *testing.T) *pubFixture {
	t.Helper()
	f, _, _ := fixed(t)
	f.approveRespond(t, false)
	if res := f.send(t); len(res.Responded) == 0 {
		t.Fatalf("send = %+v (%s)", res, f.states(t))
	}
	f.quiesce(t)
	return f
}

func recordedURLs(r *readmodel.ApprovalRecorded) []string {
	var out []string
	if r == nil {
		return nil
	}
	for _, o := range r.Ops {
		if o.URL != "" {
			out = append(out, o.URL)
		}
	}
	return out
}

func (f *pubFixture) cliRecorded(t *testing.T) *readmodel.ApprovalRecorded {
	t.Helper()
	return showApproval(t, f.repo.Dir, f.change).Recorded
}

func (f *pubFixture) mcpRecorded(t *testing.T) *readmodel.ApprovalRecorded {
	t.Helper()
	s := f.openMCP(t)
	a, err := s.Approval.Show(ctx, f.change)
	if err != nil {
		t.Fatal(err)
	}
	return a.Recorded
}

// Both entrances read the registered owner/name, not the store's, and never ask GitHub.
func TestAttackApprovalURLRegisteredThroughWire(t *testing.T) {
	t.Parallel()
	f := sentOnce(t)
	f.exec(t, `UPDATE repo_meta SET owner = 'evil', name = 'other'`)
	f.exec(t, `UPDATE outbox SET payload = json_set(payload, '$.owner', 'evil', '$.name', 'other')`)
	f.register(t, "acme/api")
	from := len(f.fake.Queries())
	for name, get := range map[string]func(*testing.T) *readmodel.ApprovalRecorded{"cli": f.cliRecorded, "mcp": f.mcpRecorded} {
		urls := recordedURLs(get(t))
		if len(urls) != 1 {
			t.Errorf("%s: urls = %v", name, urls)
		}
		for _, u := range urls {
			if !urlPlaceRE.MatchString(u) {
				t.Errorf("%s: %q", name, u)
			}
		}
	}
	if ops, _ := queriesOf(f, from); len(ops) != 0 {
		t.Errorf("GitHub was asked: %v", ops)
	}
}

// Not registered: no url (the store's names are not used).
func TestAttackApprovalURLNotRegistered(t *testing.T) {
	t.Parallel()
	f := sentOnce(t)
	for name, get := range map[string]func(*testing.T) *readmodel.ApprovalRecorded{"cli": f.cliRecorded, "mcp": f.mcpRecorded} {
		r := get(t)
		if r == nil || len(r.Ops) == 0 {
			t.Fatalf("%s: no record", name)
		}
		if urls := recordedURLs(r); len(urls) != 0 {
			t.Errorf("%s: urls without a registration: %v", name, urls)
		}
	}
}

// Two entries of repos.toml for one common directory: no url.
func TestAttackApprovalURLTwoEntriesSameCommonDir(t *testing.T) {
	t.Parallel()
	f := sentOnce(t)
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(filepath.Dir(f.repo.Dir), link); err != nil {
		t.Fatal(err)
	}
	dup := filepath.Join(link, filepath.Base(f.repo.Dir))
	body := fmt.Sprintf("version = 1\n[[repo]]\ngithub = \"acme/api\"\npath = %q\n[[repo]]\ngithub = \"acme/other\"\npath = %q\n", f.repo.Dir, dup)
	if err := os.MkdirAll(xdg.ConfigDir(tenv(t)), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(xdg.ConfigDir(tenv(t)), workspace.ReposFile), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	for name, get := range map[string]func(*testing.T) *readmodel.ApprovalRecorded{"cli": f.cliRecorded, "mcp": f.mcpRecorded} {
		if urls := recordedURLs(get(t)); len(urls) != 0 {
			t.Errorf("%s: urls with a shared common dir: %v", name, urls)
		}
	}
}

// A repository of [mcp] repos goes through the same making (its own registration).
func TestAttackApprovalURLOfAnotherMCPRepo(t *testing.T) {
	t.Parallel()
	f := sentOnce(t)
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	home := filepath.Join(base, "home")
	mkRepo(t, home)
	registerMCP(t, workspace.Entry{GitHub: "acme/home", Path: home}, workspace.Entry{GitHub: "acme/api", Path: f.repo.Dir})
	writeMCPConfig(t, `"acme/api"`)
	hs, err := OpenMCP(ctx, home, WithEnv(tenv(t)), f.client())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { hs.Close() })
	m := NewMCPRepos(ctx, hs, WithEnv(tenv(t)), f.client())
	t.Cleanup(m.Close)
	from := len(f.fake.Queries())
	s, rel, err := m.Lookup(ctx, "acme/api", MCPTarget{}, false)
	if err != nil {
		t.Fatal(err)
	}
	defer rel()
	a, err := s.Approval.Show(ctx, f.change)
	if err != nil {
		t.Fatal(err)
	}
	urls := recordedURLs(a.Recorded)
	if len(urls) != 1 {
		t.Fatalf("urls = %v", urls)
	}
	for _, u := range urls {
		if !urlPlaceRE.MatchString(u) {
			t.Errorf("%q", u)
		}
	}
	if ops, _ := queriesOf(f, from); len(ops) != 0 {
		t.Errorf("GitHub was asked: %v", ops)
	}
	// Taken out of the registration: no url.
	registerMCPReplace(t, home)
	s2, rel2, err := m.Lookup(ctx, "acme/api", MCPTarget{}, false)
	if err == nil {
		defer rel2()
		if a, err := s2.Approval.Show(ctx, f.change); err == nil {
			if urls := recordedURLs(a.Recorded); len(urls) != 0 {
				t.Errorf("urls after the registration went: %v", urls)
			}
		}
	}
	_ = s2
}

// registerMCPReplace rewrites repos.toml to the home alone.
func registerMCPReplace(t *testing.T, home string) {
	t.Helper()
	body := fmt.Sprintf("version = 1\n[[repo]]\ngithub = \"acme/home\"\npath = %q\n", home)
	if err := os.WriteFile(filepath.Join(xdg.ConfigDir(tenv(t)), workspace.ReposFile), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

// What the store holds is rewritten every way: no url leaves the registered pull request's
// page, and what remains is made again.
func TestAttackApprovalURLHostileStore(t *testing.T) {
	t.Parallel()
	hostile := []string{
		"https://evil.example/acme/api/pull/1#discussion_r5",
		"https://github.com.evil.example/acme/api/pull/1#discussion_r5",
		"https://user:pw@github.com/acme/api/pull/1#discussion_r5",
		"https://github.com:8443/acme/api/pull/1#discussion_r5",
		"https://github.com/evil/other/pull/9#discussion_r5",
		"https://github.com/acme/api/pull/9#discussion_r5",
		"https://github.com/acme/api/pull/1?next=//evil.example#discussion_r5",
		"https://github.com/acme/api/pull/1#discussion_r5#x",
		"https://github.com/acme/api/pull/1#discussion_r5\x1b[31m",
		"javascript:alert(1)#discussion_r5",
		"https://github.com/acme/api/pull/1#../../evil",
		"//evil.example/#discussion_r5",
	}
	for i, h := range hostile {
		t.Run(fmt.Sprint(i), func(t *testing.T) {
			f := sentOnce(t)
			f.register(t, "acme/api")
			q := strings.ReplaceAll(h, "'", "''")
			f.exec(t, `UPDATE outbox SET result = json_set(result, '$.url', '`+q+`')`)
			f.exec(t, `UPDATE comments SET gh_url = '`+q+`'`)
			f.exec(t, `UPDATE gh_replies SET on_pending = 1`)
			for name, get := range map[string]func(*testing.T) *readmodel.ApprovalRecorded{"cli": f.cliRecorded, "mcp": f.mcpRecorded} {
				for _, u := range recordedURLs(get(t)) {
					if !urlPlaceRE.MatchString(u) {
						t.Errorf("%s: %q from %q", name, u, h)
					}
				}
			}
		})
	}
}
