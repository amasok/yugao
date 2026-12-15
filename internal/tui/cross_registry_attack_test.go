package tui

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/env"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
	"github.com/amasok/yugao/internal/testsupport/gitfixture"
	"github.com/amasok/yugao/internal/testsupport/testenv"
	"github.com/amasok/yugao/internal/wire"
	"github.com/amasok/yugao/internal/workspace"
	"github.com/amasok/yugao/internal/xdg"
)

var sgrSeqRe = regexp.MustCompile(`\x1b\[[0-9;]*m`)

func assertRegistrySafe80x24(t *testing.T, label, raw string) {
	t.Helper()
	assertSafe80x24(t, label, raw)
	// Strip valid SGR styling emitted by lipgloss; any other ESC/control/bidi/tag is a bug.
	noSGR := sgrSeqRe.ReplaceAllString(raw, "")
	for _, bad := range []string{
		"\x1b", "\x07", "\u009b", "\u0085", "\x00", "\r", "\t",
		"\u202e", "\u202a", "\u202b", "\u202c", "\u202d",
		"\u2066", "\u2067", "\u2068", "\u2069", "\u200f",
		"\U000e0041",
	} {
		if strings.Contains(noSGR, bad) {
			t.Errorf("%s: screen contains unsafe sequence %q in:\n%s", label, bad, ansi.Strip(raw))
		}
	}
}

func TestCrossRegistryAttackMissingAndBareEnterNoStore(t *testing.T) {
	// (serial for i18n.SetDefaultForTests: serialTests in internal/archtest/env_test.go)
	vars := testenv.Vars(t)
	e := env.Map(vars)
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	bare := gitfixture.NewBare(t, gitfixture.FormDotGit)
	launch := filepath.Join(base, "launch")
	if err := os.MkdirAll(launch, 0o755); err != nil {
		t.Fatal(err)
	}
	reg := workspace.NewRegistry(xdg.ConfigDir(e), vars["HOME"])
	if err := reg.Add(workspace.Entry{GitHub: "acme/bare", Path: bare.Dir}, false); err != nil {
		t.Fatal(err)
	}
	if err := reg.Add(workspace.Entry{GitHub: "acme/ghost"}, false); err != nil {
		t.Fatal(err)
	}
	cs, err := wire.OpenCross(context.Background(), launch, wire.WithEnv(e))
	if err != nil {
		t.Fatal(err)
	}

	var enterCalls, plannedCalls, mineCalls atomic.Int32
	enterFn := func(ctx context.Context, key string, migrate bool, from int) (Options, func() error, error) {
		enterCalls.Add(1)
		dir, common, err := cs.Repo(key)
		if err != nil {
			return Options{}, nil, errors.New(cs.EnterError(key, migrate, err))
		}
		s, err := wire.Open(ctx, dir, wire.WithEnv(e), wire.WithCommonDir(common), wire.WithoutMigrate())
		if err != nil {
			return Options{}, nil, errors.New(cs.EnterError(key, migrate, err))
		}
		return Options{Review: s.Review, Query: s.Query, DataVersion: s.DataVersion, Sync: s.Sync, Poll: -1, SyncPoll: -1}, s.Close, nil
	}
	plannedFn := func(context.Context, string, string, string, bool) (Options, func() error, error) {
		plannedCalls.Add(1)
		return Options{}, nil, errors.New("should not be called")
	}
	mineFn := func(context.Context, string, int, string, string) (Options, func() error, error) {
		mineCalls.Add(1)
		return Options{}, nil, errors.New("should not be called")
	}

	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)

	for _, tc := range []struct {
		name string
		lang i18n.Lang
	}{
		{"ja", i18n.Ja},
		{"en", i18n.En},
	} {
		lang := tc.lang
		t.Run(tc.name, func(t *testing.T) {
			enterCalls.Store(0)
			plannedCalls.Store(0)
			mineCalls.Store(0)
			i18n.SetDefaultForTests(t, lang)
			c := newCrossAll(context.Background(), CrossOptions{
				Lang:         lang,
				Cross:        cs.Cross,
				Folder:       cs.Folder,
				ConfigFile:   "~/repos.toml",
				Version:      wire.StoreVersion(),
				Enter:        enterFn,
				StartPlanned: plannedFn,
				StartMine:    mineFn,
				Now:          func() time.Time { return now },
				Poll:         -1,
				Auto:         -1,
				PlannedPoll:  -1,
			})

			c.width, c.height = 120, 40
			t.Cleanup(c.Close)
			pump(c, c.loadReg(), 5*time.Second)

			// 1. Missing status row enter: guidance only, no Enter call.
			moveTo(t, c, "s\x00acme/ghost")
			crossPress(c, "enter")
			if c.inner != nil || c.opening != "" || c.confirm != nil {
				t.Fatalf("missing enter opened screen/confirm")
			}
			wantMissing := "ghq get で取ってくる機能は次の版で入ります"
			if lang == i18n.En {
				wantMissing = "fetching with ghq get comes in the next version"
			}
			if !strings.Contains(crossScreen(c), wantMissing) {
				t.Errorf("missing enter guidance:\n%s", crossScreen(c))
			}

			// 2. Bare status row enter across all store statuses & worktree counts: without a
			// way to read its worktrees (CrossOptions.Worktrees), guidance only (stage 8).
			wantBare := "worktree を選べません。worktree の中で yugao を開いてください"
			if lang == i18n.En {
				wantBare = "cannot choose a worktree; open yugao inside a worktree"
			}
			for _, st := range []struct {
				status string
				wt     int
				note   string
			}{
				{readmodel.CrossNoData, 2, ""},
				{readmodel.CrossOK, 0, ""},
				{readmodel.CrossOlder, 1, ""},
				{readmodel.CrossNewer, 1, ""},
				{readmodel.CrossUnreadable, -1, "wt err"},
			} {
				c.repos[bare.Dir] = readmodel.CrossRepo{
					Key: bare.Dir, Name: "bare", GitHub: "acme/bare",
					Status: st.status, Version: wire.StoreVersion() - 1, Reason: "r",
					Bare: true, Worktrees: st.wt, WorktreeNote: st.note, ReadAt: now,
				}
				c.clamp()
				moveTo(t, c, "s\x00"+bare.Dir)
				crossPress(c, "enter")
				if c.inner != nil || c.mig != nil || c.opening != "" {
					t.Fatalf("bare (%s) enter opened screen/mig", st.status)
				}
				if !strings.Contains(crossScreen(c), wantBare) {
					t.Errorf("bare (%s) missing guidance:\n%s", st.status, crossScreen(c))
				}
			}

			// 3. Bare & Missing rows in Changes, More, Mine: enter shows guidance only (a planned
			// row has its worktree: it asks to start, stage 8).
			c.reg.Worktrees = ".worktrees"
			c.repos[bare.Dir] = readmodel.CrossRepo{
				Key: bare.Dir, Name: "bare", GitHub: "acme/bare",
				Status: readmodel.CrossOK, Bare: true, Worktrees: 2, More: 3, ReadAt: now,
				Rows: []readmodel.CrossRow{{
					Key: bare.Dir, Repo: "bare", ChangeID: "chg_1",
					Head: "feat/a", Base: "main", Title: "Bare change",
					Turn: "user", State: "open", Mark: readmodel.MarkUser, Updated: now,
				}},
			}
			c.planned = &readmodel.StatusPlanned{
				State: readmodel.PlannedOK,
				Rows: []readmodel.PlannedRow{{
					Key: bare.Dir, Repo: "bare", Branch: "feat/plan", Worktree: "plan", Head: "feat/plan",
				}},
			}
			c.others = &readmodel.Others{
				ReadAt: now,
				Viewer: "me",
				PRs: []readmodel.OtherPR{{
					Key: bare.Dir, Repo: "bare", Number: 55, Title: "Other PR", Author: "alice", Ask: "direct", UpdatedAt: now,
				}},
				Mine: []readmodel.MinePR{
					{Key: bare.Dir, Repo: "bare", Number: 10, Title: "Bare Mine", Head: "feat/m", Base: "main", UpdatedAt: now},
					{Key: "acme/ghost", Repo: "ghost", Number: 11, Title: "Missing Mine", Head: "feat/g", Base: "main", UpdatedAt: now},
				},
			}
			c.clamp()

			for _, key := range []string{
				"c\x00" + bare.Dir + "\x00chg_1",
				"m\x00" + bare.Dir,
				"n\x00" + bare.Dir + "\x0010",
			} {
				moveTo(t, c, key)
				crossPress(c, "enter")
				if c.inner != nil || c.planAsk != nil || c.mineAsk != nil {
					t.Fatalf("%s enter entered or asked", key)
				}
				if !strings.Contains(crossScreen(c), wantBare) {
					t.Errorf("%s did not show bare guidance:\n%s", key, crossScreen(c))
				}
			}

			// Missing repo's own PR is unconfirmed (not selectable as itemMine), and askMine on
			// a missing status also refuses without calling StartMine.
			wantUnconfirmed := "確かめられない自分の PR 1 件"
			if lang == i18n.En {
				wantUnconfirmed = "1 own pull request cannot be confirmed"
			}
			if !strings.Contains(crossScreen(c), wantUnconfirmed) {
				t.Errorf("missing unconfirmed note:\n%s", crossScreen(c))
			}
			_ = c.askMine(crossItem{kind: itemMine, repo: "acme/ghost", mine: &c.others.Mine[1]})
			if c.inner != nil || c.mineAsk != nil {
				t.Fatalf("missing mine enter opened confirmation")
			}

			if enterCalls.Load() != 0 || plannedCalls.Load() != 0 || mineCalls.Load() != 0 {
				t.Errorf("callbacks called unexpectedly: enter=%d planned=%d mine=%d",
					enterCalls.Load(), plannedCalls.Load(), mineCalls.Load())
			}

			// 4. Bare OtherPR confirm -> Enter fails safely via cs.Repo(ErrBare) and creates no store.
			moveTo(t, c, "o\x00"+bare.Dir+"\x0055")
			crossPress(c, "enter", "y")
			if c.inner != nil {
				t.Fatalf("bare OtherPR entered inner screen")
			}
			if _, err := os.Lstat(filepath.Join(bare.Common, "yugao")); !errors.Is(err, os.ErrNotExist) {
				t.Errorf("store created in bare repo: %v", err)
			}
		})
	}
}

func TestCrossRegistryAttackHostileStringsAnd80x24Bounds(t *testing.T) {
	t.Parallel() // (the view's own state: no environment, no wire)
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	long := strings.Repeat("あa", 2500)
	evil := "\x1b[2J\x1b]52;c;aGk=\x07\x1b]8;;https://evil.example\x07\u009b\u0085\x00\r\n\t\u202e\u2066\u200f\U000e0041"

	home := "/home/u\x1b[31mser\u202e"
	c := newCrossAll(context.Background(), CrossOptions{
		Home:       home,
		ConfigFile: home + "/.config/yugao/repos\x1b]0;pwn\x07.toml\u202e" + long,
		Now:        func() time.Time { return now },
		Poll:       -1,
		Auto:       -1,
	})

	c.width, c.height = 80, 24
	t.Cleanup(c.Close)

	k1 := "/tmp/evil1/" + evil + long
	k2 := "/tmp/evil2/" + evil + long
	k3 := "evil\x1b[31morg\u202e/repo" + long

	c.regOK = true
	c.reg = app.Registration{
		FromFolders: true,
		Unmovable:   app.Unmovable{Unusable: "bad \x1b]52;c;x\x07\u202e" + long, Over: 3},
		Repos: []app.RegisteredRepo{
			{Key: k1, Name: "dup" + evil + long, GitHub: "org" + evil + "/dup" + long, Path: home + "/work/" + evil + long, Form: app.FormNormal},
			{Key: k2, Name: "dup" + evil + long, GitHub: "org" + evil + "/dup" + long, Path: "/opt/" + evil + long, Form: app.FormBare},
			{Key: k3, Name: "miss" + evil + long, GitHub: "org" + evil + "/miss" + long, Form: app.FormMissing},
		},
	}
	chRow := readmodel.CrossRowOf(c.reg.Repos[0].Name, review.CrossChange{
		ID: "chg_1", Head: "feat/" + evil + long, Base: "main", Title: "T " + evil + long,
		Turn: "user", State: "open", UpdatedAt: now,
	})
	chRow.Key = k1
	c.repos[k1] = readmodel.CrossRepo{
		Key: k1, Name: c.reg.Repos[0].Name, GitHub: c.reg.Repos[0].GitHub,
		Status: readmodel.CrossOK, ReadAt: now, Worktrees: -1,
		Rows: []readmodel.CrossRow{chRow},
	}
	c.repos[k2] = readmodel.CrossRepo{
		Key: k2, Name: c.reg.Repos[1].Name, GitHub: c.reg.Repos[1].GitHub,
		Status: readmodel.CrossUnreadable, Reason: termsafe.Text("err " + long),
		Bare: true, Worktrees: -1, WorktreeNote: "wt " + evil + long, ReadAt: now,
	}
	c.repos[k3] = readmodel.CrossRepo{
		Key: k3, Name: c.reg.Repos[2].Name, GitHub: c.reg.Repos[2].GitHub,
		Status: readmodel.CrossMissing, Reason: termsafe.Text(tCrossMissing.In(i18n.Ja)), ReadAt: now, Worktrees: -1,
	}
	c.clamp()

	// Check initial view, moving cursor through every item, toggling r filter, and opening x confirm.
	assertRegistrySafe80x24(t, "initial", c.View().Content)
	for range 6 {
		crossPress(c, "j")
		assertRegistrySafe80x24(t, "move", c.View().Content)
	}
	moveTo(t, c, "s\x00"+k2)
	crossPress(c, "r")
	assertRegistrySafe80x24(t, "r-filter", c.View().Content)
	crossPress(c, "r")
	crossPress(c, "x")
	assertRegistrySafe80x24(t, "x-confirm", c.View().Content)
	crossPress(c, "n")
	moveTo(t, c, "s\x00"+k3)
	crossPress(c, "enter")
	assertRegistrySafe80x24(t, "missing-enter", c.View().Content)
}

func TestCrossRegistryAttackFoldersMigrationNotices(t *testing.T) {
	t.Parallel() // (the view's own state: no environment, no wire)
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	c := newCrossAll(context.Background(), CrossOptions{
		ConfigFile: "~/.config/yugao/repos.toml",
		Now:        func() time.Time { return now },
		Poll:       -1,
		Auto:       -1,
	})

	c.width, c.height = 80, 24
	t.Cleanup(c.Close)

	c.regOK = true
	c.reg = app.Registration{
		FromFolders: true,
		Unmovable: app.Unmovable{
			Unusable: "cannot read \x1b]52;c;x\x07\u202e\nfile",
			Over:     5,
			Bad:      2,
			SamePath: 1,
		},
		Repos: []app.RegisteredRepo{
			{Key: "/work/api", Name: "api", GitHub: "acme/api", Path: "/work/api", Form: app.FormNormal},
		},
	}
	c.repos["/work/api"] = readmodel.CrossRepo{Key: "/work/api", Name: "api", Status: readmodel.CrossNoData, ReadAt: now, Worktrees: -1}
	c.clamp()

	raw := c.View().Content
	assertRegistrySafe80x24(t, "folders-unusable", raw)
	plain := ansi.Strip(raw)
	if !strings.Contains(plain, "folders.toml を使えません") {
		t.Errorf("missing unusable notice:\n%s", plain)
	}
	if !strings.Contains(plain, "folders.toml の 8 件を移せません") {
		t.Errorf("missing unmovable count notice:\n%s", plain)
	}

	// Usable folders.toml with unmovable entries shows both notices.
	c.reg.Unmovable.Unusable = ""
	plain = crossScreen(c)
	if !strings.Contains(plain, "folders.toml の登録 1 件を使っています") || !strings.Contains(plain, "folders.toml の 8 件を移せません") {
		t.Errorf("missing fromFolders + unmovable notices:\n%s", plain)
	}
}

func TestCrossRegistryAttackDuplicateNamesAndRFilter(t *testing.T) {
	t.Parallel() // (the view's own state: no environment, no wire)
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	home := "/home/me"
	c := newCrossAll(context.Background(), CrossOptions{
		Home:       home,
		ConfigFile: "~/.config/yugao/repos.toml",
		Now:        func() time.Time { return now },
		Poll:       -1,
		Auto:       -1,
	})

	c.width, c.height = 140, 40
	t.Cleanup(c.Close)

	kAcmeGHQ := home + "/ghq/github.com/acme/api"
	kAcmeWork := home + "/work/api"
	kOtherAPI := "/opt/other/api"
	kNotesA := home + "/a/notes"
	kNotesB := home + "/b/notes"

	c.regOK = true
	c.reg = app.Registration{
		Worktrees: ".worktrees",
		Repos: []app.RegisteredRepo{
			{Key: kAcmeGHQ, Name: "api", GitHub: "acme/api", Path: kAcmeGHQ, Form: app.FormNormal},
			{Key: kAcmeWork, Name: "api", GitHub: "acme/api", Path: kAcmeWork, Form: app.FormNormal},
			{Key: kOtherAPI, Name: "api", GitHub: "other/api", Path: kOtherAPI, Form: app.FormNormal},
			{Key: kNotesA, Name: "notes", Path: kNotesA, Form: app.FormNormal},
			{Key: kNotesB, Name: "notes", Path: kNotesB, Form: app.FormNormal},
		},
	}
	c.repos[kAcmeGHQ] = readmodel.CrossRepo{
		Key: kAcmeGHQ, Name: "api", GitHub: "acme/api", Status: readmodel.CrossOK, ReadAt: now,
		Rows: []readmodel.CrossRow{{Key: kAcmeGHQ, Repo: "api", ChangeID: "chg_ghq", Head: "feat/ghq-only", Base: "main", Title: "GHQ", Turn: "user", State: "open", Mark: readmodel.MarkUser, Updated: now}},
	}
	c.repos[kAcmeWork] = readmodel.CrossRepo{
		Key: kAcmeWork, Name: "api", GitHub: "acme/api", Status: readmodel.CrossOK, ReadAt: now,
		Rows: []readmodel.CrossRow{{Key: kAcmeWork, Repo: "api", ChangeID: "chg_work", Head: "feat/work-only", Base: "main", Title: "WORK", Turn: "user", State: "open", Mark: readmodel.MarkUser, Updated: now}},
	}
	c.repos[kOtherAPI] = readmodel.CrossRepo{
		Key: kOtherAPI, Name: "api", GitHub: "other/api", Status: readmodel.CrossNoData, ReadAt: now,
	}
	c.repos[kNotesA] = readmodel.CrossRepo{Key: kNotesA, Name: "notes", Status: readmodel.CrossNoData, ReadAt: now}
	c.repos[kNotesB] = readmodel.CrossRepo{Key: kNotesB, Name: "notes", Status: readmodel.CrossNoData, ReadAt: now}

	c.planned = &readmodel.StatusPlanned{
		State: readmodel.PlannedOK,
		Rows: []readmodel.PlannedRow{
			{Key: kAcmeGHQ, Repo: "api", Branch: "plan-ghq", Worktree: "wt-ghq"},
			{Key: kAcmeWork, Repo: "api", Branch: "plan-work", Worktree: "wt-work"},
		},
	}
	c.others = &readmodel.Others{
		ReadAt: now,
		Viewer: "me",
		PRs: []readmodel.OtherPR{
			{Key: kAcmeGHQ, Repo: "api", Number: 101, Title: "OtherGHQ", Author: "alice", Ask: "direct", UpdatedAt: now},
			{Key: kAcmeWork, Repo: "api", Number: 102, Title: "OtherWork", Author: "alice", Ask: "direct", UpdatedAt: now},
		},
		Mine: []readmodel.MinePR{
			{Key: kAcmeGHQ, Repo: "api", Number: 201, Title: "MineGHQ", Head: "m1", Base: "main", UpdatedAt: now},
			{Key: kAcmeWork, Repo: "api", Number: 202, Title: "MineWork", Head: "m2", Base: "main", UpdatedAt: now},
		},
	}
	c.clamp()

	all := crossScreen(c)
	for _, want := range []string{
		"acme/api (~/ghq/github.com/acme/api)",
		"acme/api (~/work/api)",
		"other/api",
		"notes (~/a/notes)",
		"notes (~/b/notes)",
	} {
		if !strings.Contains(all, want) {
			t.Errorf("missing disambiguated label %q in:\n%s", want, all)
		}
	}

	// Filter by r on kAcmeWork's change row: only kAcmeWork rows remain across all sections.
	moveTo(t, c, "c\x00"+kAcmeWork+"\x00chg_work")
	crossPress(c, "r")
	filtered := crossScreen(c)
	for _, want := range []string{"feat/work-only", "plan-work", "OtherWork", "MineWork"} {
		if !strings.Contains(filtered, want) {
			t.Errorf("r filter missing %q in:\n%s", want, filtered)
		}
	}
	for _, forbid := range []string{"feat/ghq-only", "plan-ghq", "OtherGHQ", "MineGHQ", "other/api", "notes"} {
		if strings.Contains(filtered, forbid) {
			t.Errorf("r filter leaked %q in:\n%s", forbid, filtered)
		}
	}

	// Removing the filtered key via regMsg drops the filter and sets tRepoFilterGone.
	c.Update(regMsg{
		gen: c.gen,
		reg: app.Registration{Repos: []app.RegisteredRepo{
			{Key: kAcmeGHQ, Name: "api", GitHub: "acme/api", Path: kAcmeGHQ, Form: app.FormNormal},
		}},
	})
	if c.fRepo != "" {
		t.Errorf("fRepo = %q after key removed, want empty", c.fRepo)
	}
	if !strings.Contains(crossScreen(c), "の登録がなくなったので、絞り込みを戻しました") {
		t.Errorf("missing filter-gone status:\n%s", crossScreen(c))
	}
}

func TestCrossRegistryAttackConcurrentRace(t *testing.T) {
	t.Parallel() // (the test's own environment: testenv.New, wire.WithEnv)
	e := testenv.New(t)
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	r1 := filepath.Join(base, "a", "api")
	r2 := filepath.Join(base, "b", "api")
	mkRepoTUI(t, r1)
	mkRepoTUI(t, r2)
	home, err := env.Home(e)
	if err != nil {
		t.Fatal(err)
	}
	reg := workspace.NewRegistry(xdg.ConfigDir(e), home)
	for _, en := range []workspace.Entry{
		{GitHub: "acme/api", Path: r1},
		{GitHub: "other/api", Path: r2},
		{GitHub: "acme/missing"},
	} {
		if err := reg.Add(en, false); err != nil {
			t.Fatal(err)
		}
	}
	cs, err := wire.OpenCross(context.Background(), base, wire.WithEnv(e))
	if err != nil {
		t.Fatal(err)
	}

	// Exercise wire/app cross reads concurrently under -race.
	var wg sync.WaitGroup
	for range 6 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for range 4 {
				if _, _, err := cs.Cross.Rows(context.Background()); err != nil {
					t.Errorf("Rows: %v", err)
				}
				if _, err := cs.Cross.Registration(context.Background()); err != nil {
					t.Errorf("Registration: %v", err)
				}
				_ = cs.Stamp(r1)
			}
		}()
	}
	wg.Wait()

	// Exercise CrossModel Update/View + background tea.Cmd execution under -race.
	c := newCrossAll(context.Background(), CrossOptions{
		Cross:      cs.Cross,
		Folder:     cs.Folder,
		Home:       base,
		ConfigFile: "~/repos.toml",
		Version:    wire.StoreVersion(),
		Stamp:      cs.Stamp,
		Poll:       -1,
		Auto:       -1,
	})

	c.width, c.height = 80, 24
	t.Cleanup(c.Close)

	var cmds []tea.Cmd
	cmds = append(cmds, c.loadReg())
	for len(cmds) > 0 {
		batch := cmds
		cmds = nil
		ch := make(chan tea.Msg, len(batch))
		for _, cmd := range batch {
			if cmd == nil {
				continue
			}
			go func(fn tea.Cmd) { ch <- fn() }(cmd)
		}
		for range cap(ch) {
			msg := <-ch
			if msg == nil {
				continue
			}
			if b, ok := msg.(tea.BatchMsg); ok {
				cmds = append(cmds, b...)
				continue
			}
			_, next := c.Update(msg)
			if next != nil {
				cmds = append(cmds, next)
			}
			_ = c.View()
		}
	}
	crossPress(c, "j", "r", "j", "enter", "r")
	assertRegistrySafe80x24(t, "race-final", c.View().Content)
}
