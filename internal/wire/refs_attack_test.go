package wire

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/spf13/cobra"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/cli"
	"github.com/amasok/yugao/internal/domain/review"
)

// change-refs (#216) through the entry points: `yugao status --json` (read from the
// store alone), and `yugao agent wait|requests|take|finish --json`.

// statusJSON runs `yugao status --json` in dir the way main does (wire.OpenStatus).
func statusJSON(t *testing.T, dir string) string {
	t.Helper()
	cmd := cli.StatusCommand(func(c context.Context, _ app.StatusAsk) (*app.Status, error) {
		return OpenStatus(c, dir, WithEnv(tenv(t)))
	})
	var out bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetErr(&bytes.Buffer{})
	cmd.SetArgs([]string{"--json"})
	if err := cmd.ExecuteContext(ctx); err != nil {
		t.Fatal(err)
	}
	return out.String()
}

// rowsOfStatus are the change rows of every repository of a status's JSON.
func rowsOfStatus(t *testing.T, raw string) []map[string]any {
	t.Helper()
	var top struct {
		Repos []struct {
			Rows []map[string]any `json:"rows"`
		} `json:"repos"`
	}
	if err := json.Unmarshal([]byte(raw), &top); err != nil {
		t.Fatalf("%v\n%s", err, raw)
	}
	var rows []map[string]any
	for _, r := range top.Repos {
		rows = append(rows, r.Rows...)
	}
	return rows
}

// The status row has the values and never the writers; a store rewritten after is washed
// again; none is no key.
func TestAttackStatusJSONCarriesRefs(t *testing.T) {
	t.Parallel()
	f := newPubFixture(t)
	rows := rowsOfStatus(t, statusJSON(t, f.repo.Dir))
	if len(rows) != 1 || rows[0]["refs"] != nil {
		t.Fatalf("no refs: %+v", rows)
	}
	if _, err := f.s.Review.SetRefs(ctx, user, f.change, review.RefsInput{refSet("prj", "prj-sec"), {Key: "jira", Op: review.RefUnset}}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.s.Review.SetRefs(ctx, agent, f.change, review.RefsInput{refSet("asana", "desk:3f9a")}); err != nil {
		t.Fatal(err)
	}
	raw := statusJSON(t, f.repo.Dir)
	rows = rowsOfStatus(t, raw)
	refs := func(i int) map[string]any { m, _ := rows[i]["refs"].(map[string]any); return m }
	if len(rows) != 1 || len(refs(0)) != 2 || refs(0)["prj"] != "prj-sec" || refs(0)["asana"] != "desk:3f9a" ||
		strings.Contains(raw, "refs_by") || strings.Contains(raw, "jira") || !strings.Contains(raw, `"schema_version": 1,`) {
		t.Fatalf("with refs: %s", raw)
	}
	// An agent in the sandbox rewrites the store.
	for _, value := range []string{
		`'x' || char(27) || '[2J'`,
		`'1' || char(10) || '2'`,
		`'desk:' || char(8238) || 'a'`,
		`'` + strings.Repeat("a", 500) + `'`,
		`'` + strings.Repeat("a", 200) + `' || char(27) || 'b'`,
		`'a' || char(0) || 'b'`,
	} {
		f.quiesce(t)
		db := f.rawDB(t)
		db.SetMaxOpenConns(1)
		for _, q := range []string{`PRAGMA ignore_check_constraints = ON`,
			`UPDATE change_refs SET value = ` + value + ` WHERE change_id = '` + string(f.change) + `' AND key = 'asana'`} {
			if _, err := db.Exec(q); err != nil {
				t.Fatalf("%s: %v", q, err)
			}
		}
		db.Close()
		raw = statusJSON(t, f.repo.Dir)
		rows = rowsOfStatus(t, raw)
		if len(rows) != 1 {
			t.Fatalf("%s: %s", value, raw)
		}
		if strings.ContainsAny(raw, "\x1b\x00") || strings.Contains(raw, `\u001b`) || strings.Contains(raw, `‮`) || strings.Contains(raw, "refs_by") {
			t.Errorf("%s: %s", value, raw)
		}
		if len(refs(0)) != 1 || refs(0)["prj"] != "prj-sec" {
			t.Errorf("%s: refs %v", value, refs(0))
		}
	}
}

func refSet(k, v string) review.RefEdit { return review.RefEdit{Key: k, Op: review.RefSet, Value: v} }

// agentJSON runs `yugao agent <args> --json` as agent:cli on f's services.
func (f *pubFixture) agentJSON(t *testing.T, args ...string) map[string]any {
	t.Helper()
	root := &cobra.Command{Use: "yugao", SilenceUsage: true, SilenceErrors: true}
	root.AddCommand(cli.Commands(func(context.Context) (*cli.Services, error) {
		return &cli.Services{Review: f.s.Review, Query: f.s.Query, Close: func() error { return nil }}, nil
	})...)
	var out bytes.Buffer
	root.SetOut(&out)
	root.SetErr(&bytes.Buffer{})
	root.SetArgs(append([]string{"agent"}, append(args, "--json")...))
	if err := root.ExecuteContext(ctx); err != nil {
		t.Fatalf("%v: %v\n%s", args, err, out.String())
	}
	var m map[string]any
	if err := json.Unmarshal(out.Bytes(), &m); err != nil {
		t.Fatalf("%v: %v\n%s", args, err, out.String())
	}
	return m
}

// The refs are on wait, requests and take, as values only, and not on finish: the result
// of finish names the request, as it did.
func TestAttackAgentRequestJSONRefs(t *testing.T) {
	t.Parallel()
	f := handedOffMine(t)
	line := f.lineThread(t)
	req, err := f.s.Review.Request(ctx, user, app.RequestInput{Change: f.change, Kind: "reply", Threads: []string{line.ID}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.s.Review.SetRefs(ctx, user, f.change, review.RefsInput{refSet("prj", "prj-x"), refSet("asana", "1209876543210987")}); err != nil {
		t.Fatal(err)
	}
	first := func(m map[string]any) map[string]any {
		t.Helper()
		rs, _ := m["requests"].([]any)
		if len(rs) != 1 {
			t.Fatalf("requests = %v", m)
		}
		return rs[0].(map[string]any)
	}
	has := func(what string, r map[string]any) {
		t.Helper()
		refs, _ := r["refs"].(map[string]any)
		if len(refs) != 2 || refs["prj"] != "prj-x" || refs["asana"] != "1209876543210987" {
			t.Errorf("%s: %v", what, r)
		}
		if _, ok := r["refs_by"]; ok {
			t.Errorf("%s: shows refs_by", what)
		}
	}
	has("requests", first(f.agentJSON(t, "requests")))
	has("wait", first(f.agentJSON(t, "wait", "--timeout", "1")))
	took := f.agentJSON(t, "take", req.ID)
	r, _ := took["request"].(map[string]any)
	if r == nil {
		// RequestTaken may embed the request's fields at the top.
		r = took
	}
	has("take", r)

	fin := f.agentJSON(t, "finish", req.ID, "--result", "done", "--note", "ok")
	raw, _ := json.Marshal(fin)
	if strings.Contains(string(raw), `"refs"`) {
		t.Errorf("finish shows the refs: %s", raw)
	}
}
