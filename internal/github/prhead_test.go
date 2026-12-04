package github

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/termsafe"
	"github.com/amasok/yugao/internal/testsupport/fakegithub"
)

const (
	oidA = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	oidB = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
)

func headAnswer(t *testing.T, mod func(pr map[string]any)) string {
	t.Helper()
	pr := map[string]any{
		"state": "OPEN", "headRefName": "feat/x", "headRefOid": oidB,
		"headRepository": map[string]any{"nameWithOwner": "Octo/Hello"},
		"commits": map[string]any{"totalCount": 2, "nodes": []any{
			map[string]any{"commit": map[string]any{"oid": oidA, "messageHeadline": "first", "author": nil}},
			map[string]any{"commit": map[string]any{"oid": oidB, "messageHeadline": "Apply suggestions",
				"author": map[string]any{"user": map[string]any{"login": "octocat"}}}},
		}},
	}
	if mod != nil {
		mod(pr)
	}
	b, err := json.Marshal(map[string]any{
		"rateLimit":  map[string]any{"remaining": 4999, "resetAt": "2030-01-01T00:00:00Z", "cost": 1},
		"repository": map[string]any{"pullRequest": pr},
	})
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func headClient(t *testing.T, answer string) (*fakegithub.Server, *Client) {
	t.Helper()
	f := fakegithub.New(t)
	f.Answer("FastForwardHead", answer)
	return f, newClient(t, f.URL+"/graphql", f.Client())
}

func TestPullRequestHead(t *testing.T) {
	f, c := headClient(t, headAnswer(t, nil))
	h, err := c.PullRequestHead(context.Background(), "octo", "hello", 7)
	if err != nil {
		t.Fatal(err)
	}
	if h.State != "OPEN" || h.HeadBranch != "feat/x" || h.HeadOID != oidB || h.Total != 2 || len(h.Commits) != 2 ||
		h.Commits[1].Author != "octocat" || h.Commits[0].Author != "" || h.Commits[1].Headline != "Apply suggestions" {
		t.Errorf("head = %+v", h)
	}
	q := f.Queries()
	if len(q) != 1 || q[0].Variables["num"] != float64(7) || q[0].Variables["o"] != "octo" {
		t.Errorf("queries = %+v", q)
	}
}

// What GitHub (or someone between) answers is checked: a fork's head, oids and branch
// names not of their form, too many commits; headlines and logins made safe.
func TestAttackPullRequestHead(t *testing.T) {
	for name, mod := range map[string]func(pr map[string]any){
		"fork":          func(pr map[string]any) { pr["headRepository"] = map[string]any{"nameWithOwner": "evil/hello"} },
		"no head repo":  func(pr map[string]any) { pr["headRepository"] = nil },
		"short oid":     func(pr map[string]any) { pr["headRefOid"] = "abc" },
		"upper oid":     func(pr map[string]any) { pr["headRefOid"] = strings.ToUpper(oidB) },
		"option branch": func(pr map[string]any) { pr["headRefName"] = "--upload-pack=x" },
		"state":         func(pr map[string]any) { pr["state"] = "DRAFT" },
		"commit oid": func(pr map[string]any) {
			pr["commits"].(map[string]any)["nodes"].([]any)[0].(map[string]any)["commit"].(map[string]any)["oid"] = "x"
		},
		"total below nodes": func(pr map[string]any) { pr["commits"].(map[string]any)["totalCount"] = 1 },
		"too many": func(pr map[string]any) {
			var nodes []any
			for range MaxHeadCommits + 1 {
				nodes = append(nodes, map[string]any{"commit": map[string]any{"oid": oidA, "messageHeadline": "x"}})
			}
			pr["commits"] = map[string]any{"totalCount": len(nodes), "nodes": nodes}
		},
	} {
		_, c := headClient(t, headAnswer(t, mod))
		if _, err := c.PullRequestHead(context.Background(), "octo", "hello", 1); err == nil {
			t.Errorf("%s: accepted", name)
		} else if !termsafe.Safe(err.Error()) {
			t.Errorf("%s: %q", name, err)
		}
	}
	_, c := headClient(t, headAnswer(t, func(pr map[string]any) {
		n := pr["commits"].(map[string]any)["nodes"].([]any)
		n[1].(map[string]any)["commit"].(map[string]any)["messageHeadline"] = "\x1b]52;c;ZXZpbA==\x07evil‮" + strings.Repeat("x", 300)
		n[1].(map[string]any)["commit"].(map[string]any)["author"] = map[string]any{"user": map[string]any{"login": "-bad login"}}
	}))
	h, err := c.PullRequestHead(context.Background(), "octo", "hello", 1)
	if err != nil {
		t.Fatal(err)
	}
	if hl := h.Commits[1].Headline; !termsafe.Safe(hl) || len([]rune(hl)) > maxHeadline || strings.Contains(hl, "\x1b") {
		t.Errorf("headline = %q", hl)
	}
	if h.Commits[1].Author != "" {
		t.Errorf("author = %q", h.Commits[1].Author)
	}
	if _, err := c.PullRequestHead(context.Background(), "-o", "hello", 1); !errors.Is(err, ErrInvalid) {
		t.Errorf("bad owner: %v", err)
	}
}
