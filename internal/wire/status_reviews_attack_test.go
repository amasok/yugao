package wire

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/approvalkey"
	"github.com/amasok/yugao/internal/github"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/testsupport/fakegithub"
)

// Attacks on the status's reviews through wire (openspec/changes/archive/2026-12-08-status-reviews design.md
// 2・3・4・7・9 章). The tests' names have "Status" so that the one folders.toml is not
// shared by two of them at once.

type reviewsFx struct {
	f      *pubFixture
	others *fakegithub.Others
	folder string
}

// newReviewsFx is a fixture whose "repo" is registered as octo/hello, with the pull
// requests of others (alice's #7 asks the viewer, bob's #8 asks nobody).
func newReviewsFx(t *testing.T) *reviewsFx {
	t.Helper()
	f := published(t)
	others := f.fake.ServeOthers("me")
	others.Repo("octo", "hello",
		fakegithub.OtherPR{Number: 7, Title: "見て", Author: "alice", Users: []string{"me"}, UpdatedAt: time.Now()},
		fakegithub.OtherPR{Number: 8, Title: "no ask", Author: "bob", UpdatedAt: time.Now().Add(-time.Hour)})
	// The folder's entry is taken out of the shared folders.toml when the test ends.
	f.folderRegistered(t, "repo")
	return &reviewsFx{f: f, others: others, folder: filepath.Dir(f.repo.Dir)}
}

func (x *reviewsFx) opts(state string, extra ...Option) []Option {
	return append([]Option{WithGitHubClient(func(context.Context) (*github.Client, error) {
		return github.New("gho_test", github.WithEndpoint(x.f.fake.URL+"/graphql"), github.WithHTTPClient(x.f.fake.Client()))
	}), func(o *options) { o.stateDir = state }}, extra...)
}

func (x *reviewsFx) state(t *testing.T) string {
	t.Helper()
	return filepath.Join(t.TempDir(), "yugao")
}

// read is ReadWithReviews of dir with the reviews' reader.
func (x *reviewsFx) read(t *testing.T, dir, state string) readmodel.StatusReviews {
	t.Helper()
	s, err := OpenStatus(ctx, dir, append([]Option{WithEnv(tenv(t))}, x.opts(state, WithStatusReviews())...)...)
	if err != nil {
		t.Fatal(err)
	}
	st, err := s.ReadWithReviews(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if st.Reviews == nil {
		t.Fatal("no reviews")
	}
	return *st.Reviews
}

func (x *reviewsFx) asked() int { return len(x.f.fake.Queries()) }

func gateFile(state string) string { return filepath.Join(state, approvalkey.OthersReadFile) }

// hostile is whether s has what a terminal may not be given.
func hostile(s string) bool {
	for _, r := range s {
		switch {
		case unicode.IsControl(r), r >= 0xE0000 && r <= 0xE007F, r >= 0x202A && r <= 0x202E, r >= 0x2066 && r <= 0x2069, r == 0x200E, r == 0x200F:
			return true
		}
	}
	return false
}

// A folder read twice: the first is ok, the second waits and GitHub is asked once.
func TestAttackStatusReviewsFolderOnceThenWait(t *testing.T) {
	t.Parallel()
	x := newReviewsFx(t)
	state := x.state(t)
	n0 := x.asked()
	r := x.read(t, x.folder, state)
	if r.State != readmodel.ReviewsOK || len(r.PRs) != 2 || r.PRs[0].Number != 7 || r.PRs[0].Ask != "direct" || r.Counts.Direct != 1 || r.Counts.None != 1 || !r.External {
		t.Fatalf("first = %+v", r)
	}
	n1 := x.asked()
	if n1 == n0 {
		t.Fatal("GitHub was not asked")
	}
	r = x.read(t, x.folder, state)
	if r.State != readmodel.ReviewsWait || r.RetryAfterSec < 1 || r.RetryAfterSec > 60 || len(r.PRs) != 0 {
		t.Fatalf("second = %+v", r)
	}
	if x.asked() != n1 {
		t.Errorf("GitHub was asked again: %d", x.asked()-n1)
	}
	// The file keeps no pull request, title, login or name.
	b, err := os.ReadFile(gateFile(state))
	if err != nil {
		t.Fatal(err)
	}
	for _, w := range []string{"alice", "見て", "octo", "hello", "repo"} {
		if strings.Contains(string(b), w) {
			t.Errorf("others-read.json has %q: %s", w, b)
		}
	}
	if fi, _ := os.Stat(gateFile(state)); fi.Mode().Perm() != 0o600 {
		t.Errorf("mode = %v", fi.Mode())
	}
}

// Without WithStatusReviews, or with Read only, GitHub hears nothing and no file is made.
func TestAttackStatusReviewsNotAskedWithoutAsking(t *testing.T) {
	t.Parallel()
	x := newReviewsFx(t)
	state := x.state(t)
	n0 := x.asked()
	// Read, with the option.
	s, err := OpenStatus(ctx, x.folder, append([]Option{WithEnv(tenv(t))}, x.opts(state, WithStatusReviews())...)...)
	if err != nil {
		t.Fatal(err)
	}
	st, err := s.Read(ctx)
	if err != nil || st.Reviews != nil {
		t.Fatalf("Read = %+v, %v", st.Reviews, err)
	}
	// ReadWithReviews, without the option.
	s, err = OpenStatus(ctx, x.folder, append([]Option{WithEnv(tenv(t))}, x.opts(state)...)...)
	if err != nil {
		t.Fatal(err)
	}
	st, err = s.ReadWithReviews(ctx)
	if err != nil || st.Reviews == nil || st.Reviews.State != readmodel.ReviewsUnavailable {
		t.Fatalf("ReadWithReviews without the option = %+v, %v", st.Reviews, err)
	}
	// And in the repository.
	s, err = OpenStatus(ctx, x.f.repo.Dir, append([]Option{WithEnv(tenv(t))}, x.opts(state)...)...)
	if err != nil {
		t.Fatal(err)
	}
	if st, err = s.ReadWithReviews(ctx); err != nil || st.Reviews == nil || st.Reviews.State != readmodel.ReviewsUnavailable {
		t.Fatalf("repo without the option = %+v, %v", st.Reviews, err)
	}
	if x.asked() != n0 {
		t.Errorf("GitHub was asked %d times", x.asked()-n0)
	}
	if _, err := os.Lstat(gateFile(state)); !os.IsNotExist(err) {
		t.Errorf("others-read.json: %v", err)
	}
}

// A repository that is not registered, or has no owner/name, is unavailable.
func TestAttackStatusReviewsRepoNotRegistered(t *testing.T) {
	t.Parallel()
	f := published(t)
	f.fake.ServeOthers("me").Repo("octo", "hello", fakegithub.OtherPR{Number: 7, Author: "alice", Users: []string{"me"}})
	x := &reviewsFx{f: f, folder: filepath.Dir(f.repo.Dir)}
	state := x.state(t)
	n0 := x.asked()
	r := x.read(t, f.repo.Dir, state)
	if r.State != readmodel.ReviewsUnavailable || r.Reason == "" || len(r.PRs) != 0 {
		t.Fatalf("reviews = %+v", r)
	}
	// Registered without a GitHub name.
	cs := f.openCross(t)
	if err := cs.Cross.Register(ctx, user, []app.RegisteredRepo{{Name: "repo"}}); err != nil {
		t.Fatal(err)
	}
	r = x.read(t, f.repo.Dir, state)
	if r.State != readmodel.ReviewsUnavailable {
		t.Fatalf("no owner/name: %+v", r)
	}
	r = x.read(t, x.folder, state)
	if r.State != readmodel.ReviewsUnavailable {
		t.Fatalf("folder with no owner/name: %+v", r)
	}
	if x.asked() != n0 {
		t.Errorf("GitHub was asked %d times", x.asked()-n0)
	}
	if _, err := os.Lstat(gateFile(state)); !os.IsNotExist(err) {
		t.Errorf("others-read.json: %v", err)
	}
}

// Rewriting .git/config's remote does not change who is asked.
func TestAttackStatusReviewsRemoteRewriteIsNotUsed(t *testing.T) {
	t.Parallel()
	x := newReviewsFx(t)
	x.f.repo.Git("remote", "set-url", "origin", "https://github.com/evil/other.git")
	n0 := x.asked()
	r := x.read(t, x.f.repo.Dir, x.state(t))
	if r.State != readmodel.ReviewsOK || len(r.PRs) == 0 {
		t.Fatalf("reviews = %+v", r)
	}
	qs := x.f.fake.Queries()[n0:]
	seen := false
	for _, q := range qs {
		doc := fmt.Sprintf("%v %s", q.Variables, q.Query)
		if strings.Contains(doc, "evil") || strings.Contains(doc, "other") {
			t.Errorf("a query names the rewritten remote: %s %v", q.Operation, q.Variables)
		}
		if q.Operation == "OthersPRs" {
			seen = true
			if q.Variables["o0"] != "octo" || q.Variables["n0"] != "hello" {
				t.Errorf("OthersPRs asks %v/%v", q.Variables["o0"], q.Variables["n0"])
			}
		}
	}
	if !seen {
		t.Error("no OthersPRs query")
	}
}

// The MCP server asks of the registered repository only.
func TestAttackStatusReviewsMCPNotRegistered(t *testing.T) {
	t.Parallel()
	f := published(t)
	f.fake.ServeOthers("me").Repo("octo", "hello", fakegithub.OtherPR{Number: 7, Author: "alice", Users: []string{"me"}})
	s := f.openMCP(t)
	n0 := len(f.fake.Queries())
	st, err := s.Status.ReadWithReviews(ctx)
	if err != nil || st.Reviews == nil || st.Reviews.State != readmodel.ReviewsUnavailable {
		t.Fatalf("reviews = %+v, %v", st.Reviews, err)
	}
	if len(f.fake.Queries()) != n0 {
		t.Error("GitHub was asked")
	}
	if _, err := os.Lstat(gateFile(f.stateDir)); !os.IsNotExist(err) {
		t.Errorf("others-read.json: %v", err)
	}
	if _, err := os.Lstat(filepath.Join(f.stateDir, approvalkey.AgentSyncFile)); !os.IsNotExist(err) {
		t.Errorf("agent-sync.json: %v", err)
	}
}

func writeAgentSyncs(t *testing.T, dir string, n int, age time.Duration) []byte {
	t.Helper()
	var times []time.Time
	for i := 0; i < n; i++ {
		times = append(times, time.Now().Add(-age))
	}
	b, _ := json.Marshal(map[string]any{"times": times})
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, approvalkey.AgentSyncFile), b, 0o600); err != nil {
		t.Fatal(err)
	}
	return b
}

// The agents' 30 readings used up: wait, nothing written, nothing asked.
func TestAttackStatusReviewsMCPAgentLimit(t *testing.T) {
	t.Parallel()
	x := newReviewsFx(t)
	f := x.f
	gate := gateFile(f.stateDir)
	// An earlier reading of another scope is in the gap's file.
	rec := []byte(`{"version":1,"reads":{"` + strings.Repeat("a", 64) + `":"2026-12-08T10:00:00Z"}}`)
	if err := os.MkdirAll(f.stateDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(gate, rec, 0o600); err != nil {
		t.Fatal(err)
	}
	syncs := writeAgentSyncs(t, f.stateDir, approvalkey.AgentSyncsPerHour, time.Minute)
	fi0, _ := os.Stat(gate)
	s := f.openMCP(t)
	n0 := len(f.fake.Queries())
	st, err := s.Status.ReadWithReviews(ctx)
	if err != nil || st.Reviews == nil {
		t.Fatalf("%+v %v", st.Reviews, err)
	}
	if st.Reviews.State != readmodel.ReviewsWait || st.Reviews.RetryAfterSec < 1 {
		t.Fatalf("reviews = %+v", st.Reviews)
	}
	if len(f.fake.Queries()) != n0 {
		t.Error("GitHub was asked")
	}
	if after, _ := os.ReadFile(gate); string(after) != string(rec) {
		t.Errorf("others-read.json changed: %s", after)
	}
	if fi1, _ := os.Stat(gate); !fi1.ModTime().Equal(fi0.ModTime()) {
		t.Error("others-read.json's time changed")
	}
	if after, _ := os.ReadFile(filepath.Join(f.stateDir, approvalkey.AgentSyncFile)); string(after) != string(syncs) {
		t.Errorf("agent-sync.json changed: %s", after)
	}
}

// 29 used: the reading is the 30th and is counted once; the limit is then reached.
func TestAttackStatusReviewsMCPCountsOnlyAReading(t *testing.T) {
	t.Parallel()
	x := newReviewsFx(t)
	f := x.f
	writeAgentSyncs(t, f.stateDir, approvalkey.AgentSyncsPerHour-1, time.Minute)
	s := f.openMCP(t)
	st, err := s.Status.ReadWithReviews(ctx)
	if err != nil || st.Reviews.State != readmodel.ReviewsOK {
		t.Fatalf("%+v %v", st.Reviews, err)
	}
	count := func() int {
		b, _ := os.ReadFile(filepath.Join(f.stateDir, approvalkey.AgentSyncFile))
		var d struct{ Times []time.Time }
		_ = json.Unmarshal(b, &d)
		return len(d.Times)
	}
	if count() != approvalkey.AgentSyncsPerHour {
		t.Fatalf("count = %d", count())
	}
	// The gap now (a minute) comes before the count: wait, and the count stays.
	st, _ = s.Status.ReadWithReviews(ctx)
	if st.Reviews.State != readmodel.ReviewsWait || count() != approvalkey.AgentSyncsPerHour {
		t.Errorf("again = %+v, count %d", st.Reviews, count())
	}
}

// The CLI and the MCP server have their own gap: both are ok one after the other.
func TestAttackStatusReviewsCLIAndMCPHaveTheirOwnGap(t *testing.T) {
	t.Parallel()
	x := newReviewsFx(t)
	f := x.f
	cli := x.read(t, f.repo.Dir, f.stateDir)
	if cli.State != readmodel.ReviewsOK {
		t.Fatalf("cli = %+v", cli)
	}
	s := f.openMCP(t)
	st, err := s.Status.ReadWithReviews(ctx)
	if err != nil || st.Reviews.State != readmodel.ReviewsOK {
		t.Fatalf("mcp = %+v %v", st.Reviews, err)
	}
	if st.Reviews.External != true {
		t.Error("not external")
	}
	// Each is within its gap now.
	if again := x.read(t, f.repo.Dir, f.stateDir); again.State != readmodel.ReviewsWait {
		t.Errorf("cli again = %+v", again)
	}
	if st, _ = s.Status.ReadWithReviews(ctx); st.Reviews.State != readmodel.ReviewsWait {
		t.Errorf("mcp again = %+v", st.Reviews)
	}
}

// The gap's file that may not be used: GitHub is not asked.
func TestAttackStatusReviewsGateFileRefused(t *testing.T) {
	t.Parallel()
	cases := map[string]func(t *testing.T, x *reviewsFx, state string){
		"symlink": func(t *testing.T, x *reviewsFx, state string) {
			target := filepath.Join(t.TempDir(), "target.json")
			if err := os.WriteFile(target, []byte(`{"version":1}`), 0o600); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(target, gateFile(state)); err != nil {
				t.Fatal(err)
			}
		},
		"huge": func(t *testing.T, x *reviewsFx, state string) {
			b := []byte(`{"version":1,"reads":{},"pad":"` + strings.Repeat("x", 70<<10) + `"}`)
			if err := os.WriteFile(gateFile(state), b, 0o600); err != nil {
				t.Fatal(err)
			}
		},
		"others may read": func(t *testing.T, x *reviewsFx, state string) {
			if err := os.WriteFile(gateFile(state), []byte(`{"version":1}`), 0o644); err != nil {
				t.Fatal(err)
			}
			_ = os.Chmod(gateFile(state), 0o644)
		},
	}
	for name, setup := range cases {
		t.Run(name, func(t *testing.T) {
			x := newReviewsFx(t)
			state := x.state(t)
			if err := os.MkdirAll(state, 0o700); err != nil {
				t.Fatal(err)
			}
			setup(t, x, state)
			n0 := x.asked()
			r := x.read(t, x.folder, state)
			if r.State != readmodel.ReviewsUnavailable || r.Reason == "" {
				t.Fatalf("reviews = %+v", r)
			}
			if x.asked() != n0 {
				t.Error("GitHub was asked")
			}
		})
	}
}

// The symlink's target is not written.
func TestAttackStatusReviewsSymlinkTargetUntouched(t *testing.T) {
	t.Parallel()
	x := newReviewsFx(t)
	state := x.state(t)
	os.MkdirAll(state, 0o700)
	target := filepath.Join(t.TempDir(), "victim")
	if err := os.WriteFile(target, []byte("keep"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, gateFile(state)); err != nil {
		t.Fatal(err)
	}
	x.read(t, x.folder, state)
	if b, _ := os.ReadFile(target); string(b) != "keep" {
		t.Errorf("target = %q", b)
	}
}

// A state folder inside the repository: not used.
func TestAttackStatusReviewsGateFileInsideTheRepository(t *testing.T) {
	t.Parallel()
	for _, sub := range []string{"state", ".git/state"} {
		t.Run(sub, func(t *testing.T) {
			x := newReviewsFx(t)
			state := filepath.Join(x.f.repo.Dir, sub)
			n0 := x.asked()
			r := x.read(t, x.f.repo.Dir, state)
			if r.State != readmodel.ReviewsUnavailable {
				t.Fatalf("reviews = %+v", r)
			}
			if x.asked() != n0 {
				t.Error("GitHub was asked")
			}
			if _, err := os.Lstat(gateFile(state)); !os.IsNotExist(err) {
				t.Errorf("a file was made inside the repository: %v", err)
			}
		})
	}
}

// A broken file is unavailable once, then replaced and used.
func TestAttackStatusReviewsBrokenGateFileMends(t *testing.T) {
	t.Parallel()
	for name, body := range map[string]string{"not json": "{{{", "empty": "", "huge": `{"pad":"` + strings.Repeat("y", 70<<10) + `"}`} {
		t.Run(name, func(t *testing.T) {
			x := newReviewsFx(t)
			state := x.state(t)
			os.MkdirAll(state, 0o700)
			if err := os.WriteFile(gateFile(state), []byte(body), 0o600); err != nil {
				t.Fatal(err)
			}
			n0 := x.asked()
			r := x.read(t, x.folder, state)
			if r.State == readmodel.ReviewsOK || x.asked() != n0 {
				if name == "empty" && r.State == readmodel.ReviewsOK {
					return // an empty file is not broken: used at once
				}
				t.Fatalf("first = %+v, asked %d", r, x.asked()-n0)
			}
			r = x.read(t, x.folder, state)
			if r.State != readmodel.ReviewsOK {
				t.Errorf("next = %+v", r)
			}
		})
	}
}

// Several at once: GitHub is asked one reading's worth, one is ok and the others wait.
func TestAttackStatusReviewsConcurrentReadingsAskOnce(t *testing.T) {
	t.Parallel()
	x := newReviewsFx(t)
	n0 := x.asked()
	x.read(t, x.folder, x.state(t))
	one := x.asked() - n0
	if one == 0 {
		t.Fatal("a reading asks nothing")
	}
	state := x.state(t)
	n1 := x.asked()
	const procs = 8
	states := make([]string, procs)
	var wg sync.WaitGroup
	for i := 0; i < procs; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			s, err := OpenStatus(ctx, x.folder, append([]Option{WithEnv(tenv(t))}, x.opts(state, WithStatusReviews())...)...)
			if err != nil {
				states[i] = err.Error()
				return
			}
			st, err := s.ReadWithReviews(ctx)
			if err != nil || st.Reviews == nil {
				states[i] = fmt.Sprint(err)
				return
			}
			states[i] = st.Reviews.State
		}()
	}
	wg.Wait()
	oks := 0
	for _, s := range states {
		if s == readmodel.ReviewsOK {
			oks++
		} else if s != readmodel.ReviewsWait {
			t.Errorf("state = %q", s)
		}
	}
	if oks != 1 || x.asked()-n1 != one {
		t.Errorf("oks = %d, asked %d (one reading asks %d)", oks, x.asked()-n1, one)
	}
}

// Another folder (another scope) is read within the minute; the clock set back is not a gap.
func TestAttackStatusReviewsScopesAndClock(t *testing.T) {
	t.Parallel()
	x := newReviewsFx(t)
	state := x.state(t)
	x.read(t, x.folder, state)
	// The same scope, with its time set a day ahead (a clock set back): read again.
	b, _ := os.ReadFile(gateFile(state))
	var d map[string]any
	_ = json.Unmarshal(b, &d)
	reads := d["reads"].(map[string]any)
	for k := range reads {
		reads[k] = time.Now().Add(24 * time.Hour).UTC().Format(time.RFC3339)
	}
	nb, _ := json.Marshal(d)
	if err := os.WriteFile(gateFile(state), nb, 0o600); err != nil {
		t.Fatal(err)
	}
	if r := x.read(t, x.folder, state); r.State != readmodel.ReviewsOK {
		t.Errorf("a reading ahead of now is a gap: %+v", r)
	}
	// And the same scope 61 seconds later.
	d["reads"] = func() map[string]any {
		m := map[string]any{}
		for k := range reads {
			m[k] = time.Now().Add(-61 * time.Second).UTC().Format(time.RFC3339)
		}
		return m
	}()
	nb, _ = json.Marshal(d)
	_ = os.WriteFile(gateFile(state), nb, 0o600)
	if r := x.read(t, x.folder, state); r.State != readmodel.ReviewsOK {
		t.Errorf("61 seconds: %+v", r)
	}
}

// A pause written ten hours ahead waits at most 15 minutes.
func TestAttackStatusReviewsFarPauseIsCut(t *testing.T) {
	t.Parallel()
	x := newReviewsFx(t)
	state := x.state(t)
	os.MkdirAll(state, 0o700)
	until := time.Now().Add(10 * time.Hour).UTC().Format(time.RFC3339)
	if err := os.WriteFile(gateFile(state), []byte(`{"version":1,"until":"`+until+`","backoff_sec":900}`), 0o600); err != nil {
		t.Fatal(err)
	}
	n0 := x.asked()
	r := x.read(t, x.folder, state)
	if r.State != readmodel.ReviewsWait || r.RetryAfterSec > 15*60 || x.asked() != n0 {
		t.Errorf("reviews = %+v", r)
	}
}

// GitHub's rate limit writes the pause; the next reading waits; another one doubles it.
func TestAttackStatusReviewsRateLimitPause(t *testing.T) {
	t.Parallel()
	x := newReviewsFx(t)
	state := x.state(t)
	x.f.fake.Fail("OthersPRs", 429, "slow down")
	r := x.read(t, x.folder, state)
	if r.State != readmodel.ReviewsWait || r.RetryAfterSec < 55 || r.RetryAfterSec > 900 {
		t.Fatalf("first limit = %+v", r)
	}
	var d struct {
		Until      time.Time `json:"until"`
		BackoffSec int       `json:"backoff_sec"`
	}
	read := func() {
		b, err := os.ReadFile(gateFile(state))
		if err != nil {
			t.Fatal(err)
		}
		d.Until, d.BackoffSec = time.Time{}, 0
		if err := json.Unmarshal(b, &d); err != nil {
			t.Fatal(err)
		}
	}
	read()
	if !d.Until.After(time.Now()) || d.BackoffSec != 60 {
		t.Fatalf("file = %+v", d)
	}
	// Another process: still waiting, nothing is asked.
	n := x.asked()
	if r = x.read(t, x.folder, state); r.State != readmodel.ReviewsWait || x.asked() != n {
		t.Fatalf("during the pause = %+v", r)
	}
	// The pause ends (its length is kept); the next limit doubles it.
	end := time.Now().Add(-time.Second).UTC().Format(time.RFC3339)
	if err := os.WriteFile(gateFile(state), []byte(`{"version":1,"until":"`+end+`","backoff_sec":60}`), 0o600); err != nil {
		t.Fatal(err)
	}
	r = x.read(t, x.folder, state)
	if r.State != readmodel.ReviewsWait || r.RetryAfterSec < 115 || r.RetryAfterSec > 900 {
		t.Fatalf("second limit = %+v", r)
	}
	read()
	if d.BackoffSec != 120 {
		t.Errorf("backoff = %d", d.BackoffSec)
	}
}

// GitHub's points under a fifth: wait, not asked.
func TestAttackStatusReviewsLowPointsWait(t *testing.T) {
	t.Parallel()
	x := newReviewsFx(t)
	state := x.state(t)
	x.others.Remaining(500)
	if r := x.read(t, x.folder, state); r.State != readmodel.ReviewsOK {
		t.Fatalf("first = %+v", r)
	}
	// Another scope's reading (the minute is of the scope) is held by the points.
	os.WriteFile(gateFile(state), mustJSON(t, map[string]any{"version": 1, "rate": map[string]any{
		"remaining": 500, "limit": 5000, "reset_at": time.Now().Add(30 * time.Minute).UTC().Format(time.RFC3339)}}), 0o600)
	n := x.asked()
	r := x.read(t, x.folder, state)
	if r.State != readmodel.ReviewsWait || x.asked() != n {
		t.Errorf("low points = %+v", r)
	}
	// A reset far ahead is cut to an hour.
	os.WriteFile(gateFile(state), mustJSON(t, map[string]any{"version": 1, "rate": map[string]any{
		"remaining": 1, "limit": 5000, "reset_at": time.Now().Add(100 * time.Hour).UTC().Format(time.RFC3339)}}), 0o600)
	if r = x.read(t, x.folder, state); r.State != readmodel.ReviewsWait || r.RetryAfterSec > 3600+5 {
		t.Errorf("far reset = %+v", r)
	}
}

func mustJSON(t *testing.T, v any) []byte {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// Titles, logins and teams come from GitHub: nothing a terminal obeys, and bounded.
func TestAttackStatusReviewsHostileTextIsClean(t *testing.T) {
	t.Parallel()
	x := newReviewsFx(t)
	long := strings.Repeat("あ", 1000)
	evil := "\x1b]8;;https://evil\x07t‮i⁦tle\U000E0041\x00\r\n" + long
	var teams []string
	for i := 0; i < 50; i++ {
		teams = append(teams, fmt.Sprintf("octo/t\x1b[31m%d‮%s", i, long))
	}
	x.others.Repo("octo", "hello", fakegithub.OtherPR{Number: 9, Title: evil, Author: "al\x1b[2Jice‮" + long,
		Users: []string{"me"}, Teams: teams, UpdatedAt: time.Now()})
	x.others.InTeams(teams...)
	r := x.read(t, x.folder, x.state(t))
	if r.State != readmodel.ReviewsOK || len(r.PRs) == 0 {
		t.Fatalf("reviews = %+v", r)
	}
	b, _ := json.Marshal(r)
	if hostile(string(b)) {
		t.Errorf("hostile text in %s", b)
	}
	for _, p := range r.PRs {
		if n := len([]rune(p.Title)); n > 256 {
			t.Errorf("title = %d runes", n)
		}
		if n := len([]rune(p.Author)); n > 64 {
			t.Errorf("login = %d runes", n)
		}
		if len(p.Teams) > readmodel.MaxReviewTeams {
			t.Errorf("teams = %d", len(p.Teams))
		}
		for _, tm := range p.Teams {
			if len([]rune(tm)) > 256 {
				t.Errorf("team = %d runes", len([]rune(tm)))
			}
		}
	}
	if len(b) > readmodel.MaxReviewsJSON {
		t.Errorf("%d bytes", len(b))
	}
}

// A hostile reviewing change and answered count (the store is writable from a sandbox).
func TestAttackStatusReviewsHostileReviewingChange(t *testing.T) {
	t.Parallel()
	long := strings.Repeat("c", 500)
	repos := []readmodel.CrossRepo{{Name: "repo",
		Theirs:         map[int]string{7: "\x1b[31mid‮" + long, 8: "", 9: "ok"},
		TheirsAwaiting: map[int]int{7: 1 << 40, 9: -5}}}
	o := readmodel.Others{ReadAt: time.Now(), PRs: []readmodel.OtherPR{
		{Repo: "repo", Number: 7, Title: "\x1b[31ma" + strings.Repeat("t", 1000), Author: "x‮" + long, Ask: "direct"},
		{Repo: "repo", Number: 8, Title: "b", Author: "y", Ask: "weird"},
		{Repo: "repo", Number: 9, Title: "c", Author: "z", Ask: "none"}}}
	r := readmodel.ReviewsOf(o, repos)
	b, _ := json.Marshal(r)
	if hostile(string(b)) {
		t.Errorf("hostile text in %s", b)
	}
	if got := r.PRs[0]; len([]rune(got.ReviewingChange)) > 64 || got.Answered != readmodel.MaxReviewAnswered {
		t.Errorf("row 0 = %+v", got)
	}
	if len([]rune(r.PRs[0].Title)) > 256 || len([]rune(r.PRs[0].Author)) > 64 {
		t.Errorf("row 0 not clipped: %d, %d", len([]rune(r.PRs[0].Title)), len([]rune(r.PRs[0].Author)))
	}
	if r.PRs[1].ReviewingChange != "" || r.PRs[1].Ask != "none" {
		t.Errorf("row 1 = %+v", r.PRs[1])
	}
	if r.PRs[2].Answered != 0 {
		t.Errorf("row 2 = %+v", r.PRs[2])
	}
}

// 600 pull requests of 4-byte letters: 200 rows and More, in 192 KiB.
func TestAttackStatusReviewsManyAndBigRows(t *testing.T) {
	t.Parallel()
	big := strings.Repeat("𠮷", 1000)
	var prs []readmodel.OtherPR
	for i := 0; i < 600; i++ {
		var teams []string
		for j := 0; j < 50; j++ {
			teams = append(teams, big)
		}
		prs = append(prs, readmodel.OtherPR{Repo: "repo", Number: i + 1, Title: big, Author: big, Ask: "team", Teams: teams})
	}
	r := readmodel.ReviewsOf(readmodel.Others{ReadAt: time.Now(), PRs: prs}, nil)
	b, _ := json.Marshal(r)
	if len(b) > readmodel.MaxReviewsJSON {
		t.Errorf("%d bytes", len(b))
	}
	if len(r.PRs) > readmodel.MaxReviewPRs || len(r.PRs)+r.More != 600 {
		t.Errorf("rows %d more %d", len(r.PRs), r.More)
	}
	var plain []readmodel.OtherPR
	for i := 0; i < 600; i++ {
		plain = append(plain, readmodel.OtherPR{Repo: "repo", Number: i + 1, Title: "t", Author: "a", Ask: "none"})
	}
	r = readmodel.ReviewsOf(readmodel.Others{PRs: plain}, nil)
	if len(r.PRs) != 200 || r.More != 400 || r.Counts.None != 200 {
		t.Errorf("rows %d more %d counts %+v", len(r.PRs), r.More, r.Counts)
	}
}
