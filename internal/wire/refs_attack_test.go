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

// change-refs (#216) stage 2 through the entry points: `yugao status --json` (read from the
// store alone), and `yugao agent wait|requests|take|finish --json`.

func refsPtr(s string) *string { return &s }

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
	if len(rows) != 1 || rows[0]["prj"] != nil || rows[0]["asagao"] != nil {
		t.Fatalf("no refs: %+v", rows)
	}
	if _, err := f.s.Review.SetRefs(ctx, user, f.change, review.RefsInput{Prj: refsPtr("prj-sec")}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.s.Review.SetRefs(ctx, agent, f.change, review.RefsInput{Asagao: refsPtr("desk:3f9a")}); err != nil {
		t.Fatal(err)
	}
	raw := statusJSON(t, f.repo.Dir)
	rows = rowsOfStatus(t, raw)
	if len(rows) != 1 || rows[0]["prj"] != "prj-sec" || rows[0]["asagao"] != "desk:3f9a" || strings.Contains(raw, "prj_by") || strings.Contains(raw, "asagao_by") {
		t.Fatalf("with refs: %s", raw)
	}
	// An agent in the sandbox rewrites the store.
	for _, set := range []string{
		`prj = 'x' || char(27) || '[2J', asagao = '1' || char(10) || '2'`,
		`prj = 'UP', prj_by = 'agent', asagao = 'desk:' || char(8238) || 'a', asagao_by = 'root'`,
		`prj = '` + strings.Repeat("a", 500) + `', prj_by = 'agent', asagao = '` + strings.Repeat("1", 500) + `'`,
		`prj = 'ok', prj_by = 'agent:cli', asagao = 'desk:ok', asagao_by = 'USER'`,
	} {
		f.quiesce(t)
		db := f.rawDB(t)
		db.SetMaxOpenConns(1)
		for _, q := range []string{`PRAGMA ignore_check_constraints = ON`, `UPDATE changes SET ` + set + ` WHERE id = '` + string(f.change) + `'`} {
			if _, err := db.Exec(q); err != nil {
				t.Fatalf("%s: %v", q, err)
			}
		}
		db.Close()
		raw = statusJSON(t, f.repo.Dir)
		rows = rowsOfStatus(t, raw)
		if len(rows) != 1 {
			t.Fatalf("%s: %s", set, raw)
		}
		if strings.ContainsAny(raw, "\x1b\x00") || strings.Contains(raw, `\u001b`) || strings.Contains(raw, `‮`) || strings.Contains(raw, "prj_by") || strings.Contains(raw, "asagao_by") {
			t.Errorf("%s: %s", set, raw)
		}
		if p, _ := rows[0]["prj"].(string); p != "" && !review.ValidPrj(p) {
			t.Errorf("%s: prj %q", set, p)
		}
		if a, _ := rows[0]["asagao"].(string); a != "" && !review.ValidAsagao(a) {
			t.Errorf("%s: asagao %q", set, a)
		}
	}
}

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
	if _, err := f.s.Review.SetRefs(ctx, user, f.change, review.RefsInput{Prj: refsPtr("prj-x"), Asagao: refsPtr("1209876543210987")}); err != nil {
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
		if r["prj"] != "prj-x" || r["asagao"] != "1209876543210987" {
			t.Errorf("%s: %v", what, r)
		}
		for k := range r {
			if k == "prj_by" || k == "asagao_by" {
				t.Errorf("%s: shows %s", what, k)
			}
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
	if strings.Contains(string(raw), `"prj"`) || strings.Contains(string(raw), `"asagao"`) {
		t.Errorf("finish shows the refs: %s", raw)
	}
}
