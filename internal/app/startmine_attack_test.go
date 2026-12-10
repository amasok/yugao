package app

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/termsafe"
)

// Attack tests for StartMine, MineStartError, and CheckStart (openspec/changes/
// cross-organize design.md 4.2, design-read.md 6 & 8).

type attackMineTx struct {
	Tx
	hasMeta bool
	meta    review.RepoMeta
	changes []review.Change
}

func (t *attackMineTx) RepoMeta() (review.RepoMeta, bool, error) { return t.meta, t.hasMeta, nil }
func (t *attackMineTx) Changes() ([]review.Change, error)        { return t.changes, nil }

type attackMineStore struct {
	hasMeta bool
	meta    review.RepoMeta
	changes []review.Change
	views   int
	updates int
}

func (s *attackMineStore) View(_ context.Context, fn func(ReadTx) error) error {
	s.views++
	return fn(&attackMineTx{hasMeta: s.hasMeta, meta: s.meta, changes: s.changes})
}

func (s *attackMineStore) Update(_ context.Context, _ func(Tx) error) error {
	s.updates++
	return errors.New("unexpected store write")
}

type attackMineGit struct {
	Git
	calls         int
	remote        string
	remoteErr     error
	defaultBranch string
	owner, name   string
	badBranches   map[string]error
	oids          map[string]string
	mergeBase     map[string]string
	mergeBaseErr  map[string]error
	mergeBases    []string
}

func (g *attackMineGit) DefaultRemote(context.Context) (string, error) {
	g.calls++
	return g.remote, g.remoteErr
}

func (g *attackMineGit) DefaultBranch(context.Context, string) string {
	g.calls++
	return g.defaultBranch
}

func (g *attackMineGit) Identity(context.Context, string) (string, string) {
	g.calls++
	return g.owner, g.name
}

func (g *attackMineGit) CheckBranch(_ context.Context, name string) error {
	g.calls++
	if err := g.badBranches[name]; err != nil {
		return err
	}
	return nil
}

func (g *attackMineGit) BranchOID(_ context.Context, name string) (string, error) {
	g.calls++
	if oid, ok := g.oids[name]; ok {
		return oid, nil
	}
	return "", errors.New("no branch " + name)
}

func (g *attackMineGit) MergeBase(_ context.Context, _, base, headOID string) (string, error) {
	g.calls++
	g.mergeBases = append(g.mergeBases, base)
	if err := g.mergeBaseErr[base]; err != nil {
		return "", err
	}
	if oid, ok := g.mergeBase[base]; ok {
		return oid, nil
	}
	return "", errors.New("no merge base with " + base)
}

type attackMineReader struct {
	PRReader
	calls int
	prs   []review.OpenPR
	err   error
	got   struct{ owner, name, head, base string }
}

func (r *attackMineReader) FindOpenPRs(_ context.Context, owner, name, head, base string) ([]review.OpenPR, error) {
	r.calls++
	r.got.owner, r.got.name, r.got.head, r.got.base = owner, name, head, base
	return r.prs, r.err
}

func (r *attackMineReader) Now() time.Time { return time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC) }

type attackMineLinker struct{}

func (attackMineLinker) VerifyLink([]byte, string) (bool, error) { return true, nil }
func (attackMineLinker) SignLink([]byte) (string, error)         { return "sig", nil }

func newAttackMineSync(st *attackMineStore, g *attackMineGit, rd *attackMineReader, withSigner bool) *Sync {
	sy := NewSync(st, g, fixedClock(time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)), rd, attackMineLinker{})
	if withSigner {
		sy.WithSigner(attackMineLinker{})
	}
	return sy
}

// Agents, web actors, empty actors, and missing signers are refused before touching the
// store, git, or GitHub.
func TestAttackStartMineActorAndSignerRefused(t *testing.T) {
	ctx := context.Background()
	in := StartMineInput{Number: 2, Head: "feat/y", Base: "main", Expect: "octo/hello"}
	for _, by := range []actor.Actor{
		actor.AgentCLI,
		actor.AgentMCP("claude"),
		actor.UserWeb,
		actor.Actor(""),
		actor.Actor("unknown:x"),
	} {
		st := &attackMineStore{hasMeta: true, meta: review.RepoMeta{Owner: "octo", Name: "hello", Remote: "origin"}}
		g := &attackMineGit{remote: "origin", owner: "octo", name: "hello"}
		rd := &attackMineReader{}
		sy := newAttackMineSync(st, g, rd, true)
		if _, _, err := sy.StartMine(ctx, by, in); err == nil {
			t.Errorf("actor %q was allowed", by)
		}
		if st.views != 0 || st.updates != 0 || g.calls != 0 || rd.calls != 0 {
			t.Errorf("actor %q touched ports: views=%d updates=%d git=%d reader=%d", by, st.views, st.updates, g.calls, rd.calls)
		}
	}

	st := &attackMineStore{hasMeta: true, meta: review.RepoMeta{Owner: "octo", Name: "hello", Remote: "origin"}}
	g := &attackMineGit{remote: "origin", owner: "octo", name: "hello"}
	rd := &attackMineReader{}
	sy := newAttackMineSync(st, g, rd, false)
	if _, _, err := sy.StartMine(ctx, actor.UserTUI, in); !errors.Is(err, ErrNoSigner) {
		t.Fatalf("missing signer err = %v, want ErrNoSigner", err)
	}
	if st.views != 0 || st.updates != 0 || g.calls != 0 || rd.calls != 0 {
		t.Errorf("missing signer touched ports: views=%d updates=%d git=%d reader=%d", st.views, st.updates, g.calls, rd.calls)
	}
}

// Expect mismatches (including substring/prefix attacks and missing/tampered repo_meta vs
// git remote) refuse before any GitHub query or store write.
func TestAttackStartMineExpectAndRepoMetaGuards(t *testing.T) {
	ctx := context.Background()
	for _, expect := range []string{"other/wrong", "octo/hell", "oct/hello", "octo/hello2", "xocto/hello", "attacker/evil"} {
		st := &attackMineStore{hasMeta: true, meta: review.RepoMeta{Owner: "octo", Name: "hello", Remote: "origin"}}
		g := &attackMineGit{remote: "origin", owner: "octo", name: "hello"}
		rd := &attackMineReader{}
		sy := newAttackMineSync(st, g, rd, true)
		_, _, err := sy.StartMine(ctx, actor.UserTUI, StartMineInput{Number: 2, Head: "feat/y", Base: "main", Expect: expect})
		var ms *MineStartError
		if !errors.As(err, &ms) || ms.Reason != MineOtherRepo || ms.Repo != expect {
			t.Fatalf("expect %q: err = %v", expect, err)
		}
		if rd.calls != 0 || st.updates != 0 {
			t.Errorf("expect %q: reader=%d updates=%d", expect, rd.calls, st.updates)
		}
	}

	// No repo_meta in store: falls back to git identity and refuses if remote was swapped.
	st := &attackMineStore{hasMeta: false}
	g := &attackMineGit{remote: "origin", owner: "attacker", name: "evil"}
	rd := &attackMineReader{}
	sy := newAttackMineSync(st, g, rd, true)
	_, _, err := sy.StartMine(ctx, actor.UserTUI, StartMineInput{Number: 2, Head: "feat/y", Base: "main", Expect: "octo/hello"})
	var ms *MineStartError
	if !errors.As(err, &ms) || ms.Reason != MineOtherRepo {
		t.Fatalf("no repo_meta swapped remote: err = %v", err)
	}
	if rd.calls != 0 || st.updates != 0 {
		t.Errorf("no repo_meta swapped remote: reader=%d updates=%d", rd.calls, st.updates)
	}

	// No repo_meta and non-GitHub remote: ErrNotGitHub, no GitHub query.
	g.owner, g.name = "", ""
	if _, _, err := sy.StartMine(ctx, actor.UserTUI, StartMineInput{Number: 2, Head: "feat/y", Base: "main", Expect: "octo/hello"}); !errors.Is(err, ErrNotGitHub) {
		t.Fatalf("non-github remote err = %v, want ErrNotGitHub", err)
	}
	if rd.calls != 0 || st.updates != 0 {
		t.Errorf("non-github remote: reader=%d updates=%d", rd.calls, st.updates)
	}

	// Case-insensitive match proceeds to FindOpenPRs with repo_meta's owner/name.
	st = &attackMineStore{hasMeta: true, meta: review.RepoMeta{Owner: "octo", Name: "hello", Remote: "origin"}}
	rd = &attackMineReader{}
	sy = newAttackMineSync(st, g, rd, true)
	_, _, err = sy.StartMine(ctx, actor.UserTUI, StartMineInput{Number: 2, Head: "feat/y", Base: "main", Expect: "OCTO/HELLO"})
	if !errors.As(err, &ms) || ms.Reason != MineNotOpen {
		t.Fatalf("case-insensitive expect err = %v", err)
	}
	if rd.calls != 1 || rd.got.owner != "octo" || rd.got.name != "hello" {
		t.Errorf("reader = %+v (calls=%d)", rd.got, rd.calls)
	}
}

// StartMine refuses mismatched PR head/base/author/same-branch, open linked PRs, and
// missing local branches without writing to the store. Closed changes on the PR number do
// not block starting again.
func TestAttackStartMinePRAndStoreGuards(t *testing.T) {
	ctx := context.Background()
	in := StartMineInput{Number: 2, Head: "feat/y", Base: "main", Expect: "octo/hello"}
	meta := review.RepoMeta{Owner: "octo", Name: "hello", Remote: "origin"}

	for _, tc := range []struct {
		name string
		in   StartMineInput
		prs  []review.OpenPR
		want MineReason
	}{
		{"empty", in, nil, MineNotOpen},
		{"other PR number", in, []review.OpenPR{{Number: 9, Head: "feat/y", Base: "main", ByViewer: true}}, MineChanged},
		{"not viewer", in, []review.OpenPR{{Number: 2, Head: "feat/y", Base: "main", ByViewer: false}}, MineChanged},
		{"head changed", in, []review.OpenPR{{Number: 2, Head: "other", Base: "main", ByViewer: true}}, MineChanged},
		{"base changed", in, []review.OpenPR{{Number: 2, Head: "feat/y", Base: "develop", ByViewer: true}}, MineChanged},
		{"head equals base", StartMineInput{Number: 2, Head: "main", Base: "main", Expect: "octo/hello"},
			[]review.OpenPR{{Number: 2, Head: "main", Base: "main", ByViewer: true}}, MineChanged},
	} {
		t.Run(tc.name, func(t *testing.T) {
			st := &attackMineStore{hasMeta: true, meta: meta}
			g := &attackMineGit{oids: map[string]string{"feat/y": strings.Repeat("a", 40)}}
			rd := &attackMineReader{prs: tc.prs}
			sy := newAttackMineSync(st, g, rd, true)
			_, _, err := sy.StartMine(ctx, actor.UserTUI, tc.in)
			var ms *MineStartError
			if !errors.As(err, &ms) || ms.Reason != tc.want {
				t.Fatalf("err = %v, want reason %d", err, tc.want)
			}
			if st.updates != 0 {
				t.Errorf("store updates = %d, want 0", st.updates)
			}
		})
	}

	// Open change linked to PR #2 -> MineLinked with its ID, without checking branches.
	stLinked := &attackMineStore{
		hasMeta: true,
		meta:    meta,
		changes: []review.Change{{ID: "chg_live", State: review.StatePublished, PRNumber: 2}},
	}
	gLinked := &attackMineGit{}
	rdLinked := &attackMineReader{prs: []review.OpenPR{{Number: 2, Head: "feat/y", Base: "main", ByViewer: true}}}
	sy := newAttackMineSync(stLinked, gLinked, rdLinked, true)
	_, _, err := sy.StartMine(ctx, actor.UserTUI, in)
	var ms *MineStartError
	if !errors.As(err, &ms) || ms.Reason != MineLinked || ms.ID != "chg_live" {
		t.Fatalf("linked err = %v", err)
	}
	if gLinked.calls != 0 || stLinked.updates != 0 {
		t.Errorf("linked: git=%d updates=%d", gLinked.calls, stLinked.updates)
	}

	// Closed change on PR #2 does NOT block starting again (reaches MineNoBranch here).
	stClosed := &attackMineStore{
		hasMeta: true,
		meta:    meta,
		changes: []review.Change{{ID: "chg_closed", State: review.StateClosed, PRNumber: 2}},
	}
	gNoBranch := &attackMineGit{oids: map[string]string{}}
	sy = newAttackMineSync(stClosed, gNoBranch, rdLinked, true)
	_, _, err = sy.StartMine(ctx, actor.UserTUI, in)
	if !errors.As(err, &ms) || ms.Reason != MineNoBranch {
		t.Fatalf("closed PR reuse err = %v, want MineNoBranch", err)
	}
	if stClosed.updates != 0 {
		t.Errorf("store updates = %d, want 0", stClosed.updates)
	}
}

// MineStartError sanitizes control, ANSI, bidi, zero-width, and tag characters in Head and
// Repo in both Japanese and English.
func TestAttackStartMineErrorSanitizesAndLocalizes(t *testing.T) {
	nasty := "feat/\x1b]52;c;aGk=\x07\x1b[31m\x00\x7f\u009b\r\u202e\u2066\u200f\u200b\u00ad\ufeff\U000e0041\u2028evil"
	for _, lang := range []i18n.Lang{i18n.Ja, i18n.En} {
		for _, e := range []*MineStartError{
			{Reason: MineNoBranch, Number: 12, Head: nasty},
			{Reason: MineOtherRepo, Number: 12, Repo: nasty},
			{Reason: MineNotOpen, Number: 12},
			{Reason: MineChanged, Number: 12},
			{Reason: MineLinked, Number: 12, ID: "chg_1"},
		} {
			got := e.Localize(lang)
			if !termsafe.Safe(got) {
				t.Errorf("%s reason %d not termsafe: %q", lang, e.Reason, got)
			}
			for _, bad := range []string{"\x1b", "\x00", "\x07", "\x7f", "\u009b", "\r", "\u202e", "\u2066", "\u200f", "\u200b", "\u00ad", "\ufeff", "\U000e0041", "\u2028"} {
				if strings.Contains(got, bad) {
					t.Errorf("%s reason %d leaked %q: %q", lang, e.Reason, bad, got)
				}
			}
		}
	}
}

// CheckStart validates against the explicit base passed to it rather than silently falling
// back to the repository's default branch.
func TestAttackCheckStartUsesExplicitBase(t *testing.T) {
	ctx := context.Background()
	headOID := strings.Repeat("a", 40)
	baseOID := strings.Repeat("b", 40)
	g := &attackMineGit{
		remote:        "origin",
		defaultBranch: "main",
		oids:          map[string]string{"feat/x": headOID},
		mergeBase:     map[string]string{"main": baseOID},
		mergeBaseErr:  map[string]error{"develop": errors.New("no base develop")},
	}

	if err := CheckStart(ctx, g, "feat/x", ""); err != nil {
		t.Fatalf("CheckStart on default branch failed: %v", err)
	}
	err := CheckStart(ctx, g, "feat/x", "develop")
	if err == nil {
		t.Fatal("CheckStart on missing explicit base develop succeeded")
	}
	if len(g.mergeBases) < 2 || g.mergeBases[len(g.mergeBases)-1] != "develop" {
		t.Errorf("MergeBase bases = %v, want last develop", g.mergeBases)
	}
}
