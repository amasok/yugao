package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/readmodel"
	"github.com/spf13/cobra"
)

// `yugao repos migrate --all` (#377, openspec/changes/archive/2026-12-25-store-auto-migrate design.md 6 章):
// who may start it (the settings or a terminal's y, never a flag), what it prints and how
// it ends.

// migStores are a registration of four: two stores of an older yugao, one current, and a
// bare repository's older store.
func migStores() []readmodel.StoreMigration {
	return []readmodel.StoreMigration{
		{Key: "/r/api", Scope: "acme/api", Name: "api", Result: readmodel.StoreOlder, From: 34, Old: true},
		{Key: "/r/web", Scope: "acme/web", Name: "web", Result: readmodel.StoreCurrent},
		{Key: "/r/legacy", Scope: "acme/web-legacy", Name: "web-legacy", Result: readmodel.StoreOlder, From: 34, Old: true},
		{Key: "/r/notes", Scope: "acme/notes", Name: "notes", Result: readmodel.StoreNotMigrated, From: 34, Reason: "bare",
			Detail: "bare は worktree を選んで TUI から移します", Old: true},
	}
}

// busyLegacy makes the migration of /r/legacy end as busy.
func busyLegacy() map[string]readmodel.StoreMigration {
	return map[string]readmodel.StoreMigration{"/r/legacy": {Result: readmodel.StoreNotMigrated, From: 34, Reason: "busy",
		Detail: "ほかの yugao が使っています", Old: true}}
}

type migRun struct {
	out, errOut string
	err         error
	opened      bool
	// asked are the --json the terminal was asked about, in order.
	asked []bool
}

// runMigrate runs yugao repos args on f: auto and refused are what the settings say,
// terminal whether a question can be asked, in what is typed.
func runMigrate(t *testing.T, f *fakeRepos, auto bool, refused string, terminal bool, in string, args ...string) migRun {
	t.Helper()
	var r migRun
	root := &cobra.Command{Use: "yugao", SilenceUsage: true, SilenceErrors: true}
	gate := StoreMigrateGate{
		Auto:     func(context.Context) (bool, string) { return auto, refused },
		Terminal: func(asJSON bool) bool { r.asked = append(r.asked, asJSON); return terminal },
	}
	root.AddCommand(ReposCommand(func(context.Context) (Repos, error) { r.opened = true; return f, nil }, func() bool { return terminal }, gate))
	var out, errOut bytes.Buffer
	root.SetOut(&out)
	root.SetErr(&errOut)
	root.SetIn(strings.NewReader(in))
	root.SetArgs(append([]string{"repos"}, args...))
	r.err = root.Execute()
	r.out, r.errOut = out.String(), errOut.String()
	return r
}

// The settings and the terminal, the four ways: unasked with the setting, asked on a
// terminal without it, and nothing at all with neither.
func TestReposMigrateWhoMayStart(t *testing.T) {
	for name, tc := range map[string]struct {
		auto, terminal bool
		in             string
		asked          bool
		migrated       int
		code           int
	}{
		"setting, no terminal":          {auto: true, migrated: 2, code: 1},
		"setting, terminal":             {auto: true, terminal: true, migrated: 2, code: 1},
		"no setting, terminal, y":       {terminal: true, in: "y\n", asked: true, migrated: 2, code: 1},
		"no setting, terminal, n":       {terminal: true, in: "n\n", asked: true, code: 1},
		"no setting, terminal, nothing": {terminal: true, asked: true, code: 1},
		"no setting, no terminal":       {code: ExitUsage},
		"no setting, no terminal, y":    {in: "y\n", code: ExitUsage},
	} {
		t.Run(name, func(t *testing.T) {
			f := &fakeRepos{stores: migStores()}
			r := runMigrate(t, f, tc.auto, "", tc.terminal, tc.in, "migrate", "--all")
			if got := ExitCode(r.err); got != tc.code {
				t.Errorf("exit %d, want %d (%v)", got, tc.code, r.err)
			}
			if len(f.migrated) != tc.migrated {
				t.Errorf("migrated %v, want %d", f.migrated, tc.migrated)
			}
			if asked := strings.Contains(r.out, "(y/n)"); asked != tc.asked {
				t.Errorf("asked %v, want %v:\n%s", asked, tc.asked, r.out)
			}
			if tc.code == ExitUsage && (r.opened || r.out != "") {
				t.Errorf("refused, yet opened %v and printed %q", r.opened, r.out)
			}
		})
	}
}

// What is asked names the repositories to migrate with their versions, that an older
// yugao cannot open them afterwards, and where the copies go; the bare one and the
// current one are not among them.
func TestReposMigrateAsks(t *testing.T) {
	f := &fakeRepos{stores: migStores()}
	r := runMigrate(t, f, false, "", true, "n\n", "migrate", "--all")
	asked, _, _ := strings.Cut(r.out, "(y/n)")
	for _, want := range []string{"acme/api         34 → 35", "acme/web-legacy  34 → 35", "古い yugao では開けなくなります", "backups/"} {
		if !strings.Contains(asked, want) {
			t.Errorf("the question lacks %q:\n%s", want, asked)
		}
	}
	for _, not := range []string{"acme/notes", "acme/web  "} {
		if strings.Contains(asked, not) {
			t.Errorf("the question names %q:\n%s", not, asked)
		}
	}
	if !strings.Contains(r.out, "やめました") || len(f.migrated) != 0 {
		t.Errorf("n: migrated %v\n%s", f.migrated, r.out)
	}
}

// The lines of design.md 6 章, in the registration's order, and the sum.
func TestReposMigratePrints(t *testing.T) {
	f := &fakeRepos{stores: migStores(), ended: busyLegacy()}
	r := runMigrate(t, f, true, "", false, "", "migrate", "--all")
	want := `acme/api         移しました (34 → 35)  写し: copy-/r/api
acme/web         もう新しい版です
acme/web-legacy  移せません: ほかの yugao が使っています
acme/notes       移せません: bare は worktree を選んで TUI から移します
2 個のうち 1 個を移しました。1 個は移せませんでした
`
	if r.out != want {
		t.Errorf("printed:\n%s\nwant:\n%s", r.out, want)
	}
	if ExitCode(r.err) != 1 || r.err == nil || !strings.Contains(r.err.Error(), "2 個残っています") {
		t.Errorf("ended with %v", r.err)
	}
	if got := strings.Join(f.migrated, " "); got != "/r/api /r/legacy" {
		t.Errorf("migrated %q", got)
	}
}

// The exit code: 0 when no store of an older yugao is left (none to migrate, or all
// migrated, or one another yugao migrated meanwhile; a registration with no store or not
// here is none), 1 when one is.
func TestReposMigrateExitCodes(t *testing.T) {
	old := func(key string) readmodel.StoreMigration {
		return readmodel.StoreMigration{Key: key, Name: key, Result: readmodel.StoreOlder, From: 34, Old: true}
	}
	for name, tc := range map[string]struct {
		stores []readmodel.StoreMigration
		ended  map[string]readmodel.StoreMigration
		code   int
		says   string
	}{
		"nothing registered": {nil, nil, 0, "移す store はありません"},
		"all current":        {[]readmodel.StoreMigration{{Key: "a", Name: "a", Result: readmodel.StoreCurrent}}, nil, 0, "移す store はありません"},
		"all migrated":       {[]readmodel.StoreMigration{old("a"), old("b")}, nil, 0, "2 個のうち 2 個を移しました\n"},
		"migrated by another meanwhile": {[]readmodel.StoreMigration{old("a")},
			map[string]readmodel.StoreMigration{"a": {Result: readmodel.StoreCurrent}}, 0, "a  もう新しい版です\n1 個のうち 0 個を移しました\n"},
		"no store, and not here": {[]readmodel.StoreMigration{
			{Key: "a", Name: "a", Result: readmodel.StoreNotMigrated, Reason: "no_store", Detail: "データなし"},
			{Key: "b", Name: "b", Result: readmodel.StoreNotMigrated, Reason: "missing", Detail: "手元にありません"}}, nil, 0, "a  データなし\nb  手元にありません\n"},
		"one left": {[]readmodel.StoreMigration{old("a"), old("b")},
			map[string]readmodel.StoreMigration{"b": {Result: readmodel.StoreNotMigrated, From: 34, Reason: "backup_exists", Detail: "写しがあります", Old: true}}, 1,
			"2 個のうち 1 個を移しました。1 個は移せませんでした"},
		"one that could not be read": {[]readmodel.StoreMigration{
			{Key: "a", Name: "a", Result: readmodel.StoreNotMigrated, Reason: "refused", Detail: "読めません", Old: true}}, nil, 1, "a  移せません: 読めません"},
	} {
		t.Run(name, func(t *testing.T) {
			f := &fakeRepos{stores: tc.stores, ended: tc.ended}
			r := runMigrate(t, f, true, "", false, "", "migrate", "--all")
			if got := ExitCode(r.err); got != tc.code {
				t.Errorf("exit %d, want %d (%v)", got, tc.code, r.err)
			}
			if !strings.Contains(r.out, tc.says) {
				t.Errorf("printed:\n%s\nwant %q", r.out, tc.says)
			}
		})
	}
}

// --json: the standard output is the JSON alone, of the keys of design.md 6 章 (no key or
// path of this computer); what is asked goes to the standard error.
func TestReposMigrateJSON(t *testing.T) {
	f := &fakeRepos{stores: migStores(), ended: busyLegacy()}
	r := runMigrate(t, f, false, "", true, "y\n", "migrate", "--all", "--json")
	if ExitCode(r.err) != 1 {
		t.Errorf("ended with %v", r.err)
	}
	if !strings.Contains(r.errOut, "(y/n)") || !strings.Contains(r.errOut, "acme/api") {
		t.Errorf("the question is not on the standard error:\n%s", r.errOut)
	}
	var got struct {
		SchemaVersion int              `json:"schema_version"`
		Version       int              `json:"version"`
		Repos         []map[string]any `json:"repos"`
	}
	dec := json.NewDecoder(strings.NewReader(r.out))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&got); err != nil {
		t.Fatalf("%v:\n%s", err, r.out)
	}
	if got.SchemaVersion != 1 || got.Version != 35 || len(got.Repos) != 4 {
		t.Fatalf("%+v", got)
	}
	want := []map[string]any{
		{"scope": "acme/api", "name": "api", "result": "migrated", "from": 34.0, "backup": "copy-/r/api"},
		{"scope": "acme/web", "name": "web", "result": "current"},
		{"scope": "acme/web-legacy", "name": "web-legacy", "result": "not_migrated", "from": 34.0, "reason": "busy", "detail": "ほかの yugao が使っています"},
		{"scope": "acme/notes", "name": "notes", "result": "not_migrated", "from": 34.0, "reason": "bare", "detail": "bare は worktree を選んで TUI から移します"},
	}
	for i, w := range want {
		g := got.Repos[i]
		if len(g) != len(w) {
			t.Errorf("repos[%d] = %v, want %v", i, g, w)
		}
		for k, v := range w {
			if g[k] != v {
				t.Errorf("repos[%d].%s = %v, want %v", i, k, g[k], v)
			}
		}
	}
	// Cancelled: no JSON, and nothing migrated.
	f = &fakeRepos{stores: migStores()}
	r = runMigrate(t, f, false, "", true, "n\n", "migrate", "--all", "--json")
	if r.out != "" || len(f.migrated) != 0 || ExitCode(r.err) != 1 {
		t.Errorf("cancelled: out %q, migrated %v, %v", r.out, f.migrated, r.err)
	}
}

// No flag skips the question, and nothing but --all is taken: each is refused before
// anything is opened, with the setting or without.
func TestAttackReposMigrateNoFlagSkipsTheQuestion(t *testing.T) {
	for _, args := range [][]string{
		{"migrate", "--all", "--yes"}, {"migrate", "--all", "-y"}, {"migrate", "--all", "--force"}, {"migrate", "--all", "--no-confirm"},
		{"migrate", "--all", "--auto"}, {"migrate", "--all", "acme/api"}, {"migrate", "--yes"},
	} {
		for _, auto := range []bool{false, true} {
			f := &fakeRepos{stores: migStores()}
			r := runMigrate(t, f, auto, "", false, "y\n", args...)
			if r.err == nil || r.opened || len(f.migrated) != 0 {
				t.Errorf("%v (setting %v): err %v, opened %v, migrated %v", args, auto, r.err, r.opened, f.migrated)
			}
		}
	}
	// Without --all it is a mistake of the command line, on a terminal too.
	f := &fakeRepos{stores: migStores()}
	for _, auto := range []bool{false, true} {
		r := runMigrate(t, f, auto, "", true, "y\n", "migrate")
		if ExitCode(r.err) != ExitUsage || r.opened {
			t.Errorf("no --all (setting %v): %v, opened %v", auto, r.err, r.opened)
		}
	}
	if cmd, _, err := ReposCommand(nil, nil, StoreMigrateGate{}).Find([]string{"migrate"}); err != nil || cmd.Flags().Lookup("yes") != nil {
		t.Errorf("migrate has --yes (%v)", err)
	}
}

// No gate at all (nothing says the settings allow it, nothing says there is a terminal)
// refuses.
func TestAttackReposMigrateWithoutGate(t *testing.T) {
	f := &fakeRepos{stores: migStores()}
	opened := false
	root := &cobra.Command{Use: "yugao", SilenceUsage: true, SilenceErrors: true}
	root.AddCommand(ReposCommand(func(context.Context) (Repos, error) { opened = true; return f, nil }, func() bool { return true }, StoreMigrateGate{}))
	root.SetIn(strings.NewReader("y\n"))
	root.SetArgs([]string{"repos", "migrate", "--all"})
	if err := root.Execute(); ExitCode(err) != ExitUsage || opened || len(f.migrated) != 0 {
		t.Errorf("%v, opened %v, migrated %v", err, opened, f.migrated)
	}
}

// Why the setting is not used is said on the standard error, and then the terminal is
// asked as without it (a build that is no release, a config.toml others can write).
func TestReposMigrateSaysWhyTheSettingIsNotUsed(t *testing.T) {
	const why = "[store] migrate を使いません: リリース版でないビルドです"
	f := &fakeRepos{stores: migStores()}
	r := runMigrate(t, f, false, why, false, "y\n", "migrate", "--all")
	if ExitCode(r.err) != ExitUsage || !strings.Contains(r.errOut, why) || len(f.migrated) != 0 {
		t.Errorf("no terminal: %v, %q, migrated %v", r.err, r.errOut, f.migrated)
	}
	r = runMigrate(t, f, false, why, true, "y\n", "migrate", "--all")
	if !strings.Contains(r.errOut, why) || !strings.Contains(r.out, "(y/n)") || len(f.migrated) != 2 {
		t.Errorf("terminal: %q, migrated %v\n%s", r.errOut, f.migrated, r.out)
	}
}

// Names and reasons with control characters never reach the terminal raw, asked, printed
// or as JSON.
func TestAttackReposMigratePrintsNoEscapes(t *testing.T) {
	const bad = "\x1b]0;t\x07\x1b[2J\r\u202e"
	stores := []readmodel.StoreMigration{
		{Key: "a", Scope: "acme/a" + bad, Name: "a" + bad, Result: readmodel.StoreOlder, From: 34, Old: true},
		{Key: "b", Name: "b" + bad, Result: readmodel.StoreOlder, From: 34, Old: true},
	}
	ended := map[string]readmodel.StoreMigration{
		"a": {Result: readmodel.StoreMigrated, From: 34, Backup: "yugao-v34" + bad + ".db"},
		"b": {Result: readmodel.StoreNotMigrated, From: 34, Reason: "refused", Detail: "x" + bad + "\ny", Old: true},
	}
	for _, args := range [][]string{{"migrate", "--all"}, {"migrate", "--all", "--json"}} {
		f := &fakeRepos{stores: stores, ended: ended}
		r := runMigrate(t, f, false, "why"+bad, true, "y\n", args...)
		if len(f.migrated) != 2 {
			t.Fatalf("%v: migrated %v (%v)", args, f.migrated, r.err)
		}
		if strings.ContainsAny(r.out+r.errOut, "\x1b\x07\r\u202e") {
			t.Errorf("%v printed control characters: %q %q", args, r.out, r.errOut)
		}
	}
	// A reason of two lines stays on its repository's line.
	f := &fakeRepos{stores: stores, ended: ended}
	r := runMigrate(t, f, true, "", false, "", "migrate", "--all")
	if n := strings.Count(r.out, "\n"); n != 3 {
		t.Errorf("%d lines:\n%s", n, r.out)
	}
}
