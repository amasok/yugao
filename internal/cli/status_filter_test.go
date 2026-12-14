package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// --repo and --author (openspec/changes/archive/2026-12-10-cross-organize/design.md 6 章).

type filterRepos struct{ names []string }

func (f filterRepos) Load(context.Context) (app.Registration, error) {
	var reg app.Registration
	for _, n := range f.names {
		reg.Repos = append(reg.Repos, app.RegisteredRepo{Name: n})
	}
	return reg, nil
}

// filterPeeker counts the stores read.
type filterPeeker struct{ peeks *atomic.Int32 }

func (p filterPeeker) Peek(_ context.Context, name string) (readmodel.CrossRepo, error) {
	p.peeks.Add(1)
	return readmodel.CrossRepo{Name: name, Status: readmodel.CrossOK,
		Rows: []readmodel.CrossRow{{Repo: name, Head: termsafe.Text("fix-" + name), Mark: readmodel.MarkUser}}}, nil
}

func runStatusFilter(t *testing.T, mode string, args ...string) (string, int, int) {
	t.Helper()
	var peeks atomic.Int32
	cmd := StatusCommand(func(context.Context, app.StatusAsk) (*app.Status, error) {
		return app.NewStatus(mode, filterRepos{[]string{"api", "web"}}, filterPeeker{&peeks}, app.SystemClock{}), nil
	})
	cmd.SilenceUsage = true // as the root's
	var out bytes.Buffer
	cmd.SetArgs(args)
	cmd.SetOut(&out)
	cmd.SetErr(&bytes.Buffer{})
	err := cmd.Execute()
	return out.String(), ExitCode(err), int(peeks.Load())
}

func TestStatusRepoInRepositoryStops(t *testing.T) {
	for _, args := range [][]string{{"--repo", "api"}, {"--repo", "api", "--json", "--reviews"}} {
		out, code, peeks := runStatusFilter(t, readmodel.StatusRepo, args...)
		if code != ExitUsage || peeks != 0 || out != "" {
			t.Errorf("%v: code %d, peeks %d, out %q", args, code, peeks, out)
		}
	}
}

func TestStatusFilterRefusedExitsTwo(t *testing.T) {
	for _, args := range [][]string{{"--repo", "nope"}, {"--author", "-x"}, {"--author", "a/b"}} {
		out, code, peeks := runStatusFilter(t, readmodel.StatusFolder, args...)
		if code != ExitUsage || peeks != 0 || out != "" {
			t.Errorf("%v: code %d, peeks %d, out %q", args, code, peeks, out)
		}
	}
}

func TestStatusFilterJSONAndLines(t *testing.T) {
	out, code, _ := runStatusFilter(t, readmodel.StatusFolder, "--repo", "web", "--json")
	if code != 0 {
		t.Fatalf("code %d: %s", code, out)
	}
	var st readmodel.Status
	if err := json.Unmarshal([]byte(out), &st); err != nil {
		t.Fatal(err)
	}
	if st.Filter == nil || st.Filter.Repo != "web" || st.Filter.Before != nil || len(st.Repos) != 1 || st.Totals.Changes != 1 {
		t.Fatalf("status %s", out)
	}
	var keys struct {
		Filter map[string]any `json:"filter"`
	}
	_ = json.Unmarshal([]byte(out), &keys)
	if len(keys.Filter) != 2 || keys.Filter["repo"] != "web" || keys.Filter["author"] != "" {
		t.Errorf("filter's keys: %s", out)
	}

	lines, code, _ := runStatusFilter(t, readmodel.StatusFolder, "--repo", "web", "--author", "@me")
	if code != 0 || !strings.HasPrefix(lines, "絞り込み: リポジトリ web ・ 作者 自分\n") || strings.Contains(lines, "fix-api") ||
		!strings.Contains(lines, "fix-web") {
		t.Errorf("lines %q", lines)
	}
	var en bytes.Buffer
	writeFilter(&en, i18n.En, readmodel.Status{Filter: &readmodel.StatusFilter{Repo: "web", Author: "alice"}})
	if en.String() != "filter: repository web · author @alice\n\n" {
		t.Errorf("en %q", en.String())
	}
	plain, _, _ := runStatusFilter(t, readmodel.StatusFolder)
	if strings.Contains(plain, "絞り込み") || !strings.Contains(plain, "fix-api") {
		t.Errorf("no filter: %q", plain)
	}
}
