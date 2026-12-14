package readmodel

import (
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/termsafe"
	"github.com/amasok/yugao/internal/textfit"
)

// Attacks on UnlinkedMine, ApplyMinePlanned, and ReviewsWithMine
// (openspec/changes/archive/2026-12-10-cross-organize/design-read.md 2.2, 2.3, 6).

func hasUnsafeRunes(s string) bool {
	for _, r := range s {
		switch {
		case r == '\n' || r == '\t':
			continue
		case unicode.IsControl(r), r >= 0xE0000 && r <= 0xE007F, r >= 0x202A && r <= 0x202E, r >= 0x2066 && r <= 0x2069, r == 0x200B, r == 0xFEFF, r == 0x00AD:
			return true
		}
	}
	return false
}

func TestAttackMinePROfAndSafeMinePRSanitization(t *testing.T) {
	evil := "x\x1b]52;c;aGk=\x07\x1b[2J\u200b\u00ad\ufeff\u202e\u2066\U000E0041\r\x00" + strings.Repeat("𠮷", 400)
	m := MinePROf(evil, review.MinePR{
		Repo:   evil,
		Number: 42,
		Title:  evil,
		Head:   evil,
		Base:   evil,
		Draft:  true,
	})
	for name, val := range map[string]string{"repo": m.Repo, "title": string(m.Title), "head": string(m.Head), "base": string(m.Base)} {
		if hasUnsafeRunes(val) || !termsafe.Safe(val) {
			t.Errorf("%s unsafe: %q", name, val)
		}
		if n := utf8.RuneCountInString(val); n > 256 {
			t.Errorf("%s runes = %d, want <= 256", name, n)
		}
	}
	if bad := MinePROf("api", review.MinePR{Number: 1 << 31}); bad.Number != 0 {
		t.Errorf("number overflow = %d", bad.Number)
	}
	if bad := MinePROf("api", review.MinePR{Number: -5}); bad.Number != 0 {
		t.Errorf("negative number = %d", bad.Number)
	}

	// ReviewsWithMine also sanitizes MinePR and MineNotes passed directly without MinePROf.
	r := ReviewsWithMine(
		Others{ReadAt: time.Now(), Notes: []RepoNote{{Repo: evil, Text: termsafe.Text(evil)}}},
		[]CrossRepo{{Name: "api", Status: CrossOK}},
		[]MinePR{{Repo: evil, Number: 7, Title: termsafe.Text(evil), Head: termsafe.Text(evil), Base: termsafe.Text(evil), Worktree: termsafe.Text(evil)}},
		[]RepoNote{{Repo: evil, Text: termsafe.Text(evil)}},
	)
	b, err := json.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	if hasUnsafeRunes(string(b)) {
		t.Errorf("unsafe JSON: %s", b)
	}
	got := r.Mine[0]
	for name, val := range map[string]string{"repo": got.Repo, "title": string(got.Title), "head": string(got.Head), "base": string(got.Base), "worktree": string(got.Worktree)} {
		if n := utf8.RuneCountInString(val); n > 256 {
			t.Errorf("direct %s runes = %d", name, n)
		}
	}
	if utf8.RuneCountInString(r.MineNotes[0].Repo) > 256 || utf8.RuneCountInString(r.MineNotes[0].Text.String()) > 512 {
		t.Errorf("mine_notes clipping failed: %+v", r.MineNotes[0])
	}
}

func TestAttackUnlinkedMineCloneUnionAndMixedStores(t *testing.T) {
	now := time.Now().UTC()
	mine := []MinePR{
		{Repo: "clone-a", Number: 1, Title: "linked in a", Head: "f1", Base: "main", UpdatedAt: now},
		{Repo: "clone-a", Number: 2, Title: "linked in b", Head: "f2", Base: "main", UpdatedAt: now},
		{Repo: "clone-a", Number: 3, Title: "unlinked", Head: "f3", Base: "main", UpdatedAt: now},
		{Repo: "other", Number: 4, Title: "other unlinked", Head: "f4", Base: "main", UpdatedAt: now},
		{Repo: "ghost", Number: 5, Title: "not in repos", Head: "f5", Base: "main", UpdatedAt: now},
	}

	t.Run("case-insensitive GitHub union across ok and nodata", func(t *testing.T) {
		repos := []CrossRepo{
			{Name: "clone-a", Status: CrossOK, GitHub: "Octo/Hello", Linked: map[int]bool{1: true}},
			{Name: "clone-b", Status: CrossOK, GitHub: "octo/hello", Linked: map[int]bool{2: true}},
			{Name: "clone-c", Status: CrossNoData, GitHub: "OCTO/HELLO"},
			{Name: "other", Status: CrossNoData, GitHub: "octo/other"},
		}
		got, notes := UnlinkedMine(Others{Mine: mine}, repos)
		if len(got) != 2 || got[0].Number != 3 || got[1].Number != 4 {
			t.Fatalf("got = %+v", got)
		}
		if len(notes) != 1 || notes[0].Repo != "ghost" {
			t.Fatalf("notes = %+v", notes)
		}
	})

	for _, badStatus := range []struct {
		name string
		repo CrossRepo
	}{
		{"older", CrossRepo{Name: "clone-b", Status: CrossOlder, GitHub: "octo/hello"}},
		{"newer", CrossRepo{Name: "clone-b", Status: CrossNewer, GitHub: "octo/hello"}},
		{"missing", CrossRepo{Name: "clone-b", Status: CrossMissing, GitHub: "octo/hello"}},
		{"unreadable", CrossRepo{Name: "clone-b", Status: CrossUnreadable, GitHub: "octo/hello"}},
		{"linked_full", CrossRepo{Name: "clone-b", Status: CrossOK, GitHub: "octo/hello", LinkedFull: true}},
	} {
		t.Run("mixed with "+badStatus.name+" makes whole clone group unconfirmed", func(t *testing.T) {
			repos := []CrossRepo{
				{Name: "clone-a", Status: CrossOK, GitHub: "octo/hello", Linked: map[int]bool{1: true}},
				badStatus.repo,
				{Name: "other", Status: CrossOK, GitHub: "octo/other"},
			}
			got, notes := UnlinkedMine(Others{Mine: mine[:4]}, repos)
			// Only "other" (#4) is confirmed; all 3 of clone-a/clone-b become unconfirmed.
			if len(got) != 1 || got[0].Number != 4 {
				t.Fatalf("got = %+v, want [#4]", got)
			}
			if len(notes) != 1 || notes[0].Repo != "clone-a" || !strings.Contains(notes[0].Text.String(), "3") {
				t.Fatalf("notes = %+v", notes)
			}
		})
	}

	t.Run("MineFork zero ignored, positive sorted, hostile repo sanitized", func(t *testing.T) {
		_, notes := UnlinkedMine(Others{
			MineFork:    map[string]int{"zero": 0, "z-repo": 1, "a\x1b[2J": 2},
			MinePartial: true,
			MineNote:    "err\x1b[31m\u202e",
		}, nil)
		if len(notes) != 4 {
			t.Fatalf("notes = %+v", notes)
		}
		if hasUnsafeRunes(notes[0].Repo) || !strings.HasPrefix(notes[0].Repo, "a[2J") || notes[1].Repo != "z-repo" {
			t.Errorf("fork order/sanitization: %+v", notes)
		}
		if hasUnsafeRunes(notes[3].Text.String()) {
			t.Errorf("unsafe mine note: %+v", notes[3])
		}
	})
}

func TestAttackApplyMinePlannedBoundaries(t *testing.T) {
	now := time.Now().UTC()

	t.Run("case sensitivity, base vs head, non-default base, cross-repo isolation", func(t *testing.T) {
		mine := []MinePR{
			{Repo: "api", Number: 1, Head: "feat/x", Base: "develop", UpdatedAt: now},
			{Repo: "api", Number: 2, Head: "feat/y", Base: "release", UpdatedAt: now},
		}
		orig := append([]MinePR(nil), mine...)
		p := StatusPlannedOf([]PlannedRepo{
			{Name: "api", Rows: []PlannedRow{
				{Branch: "Feat/X", Worktree: ".worktrees/upper"},  // wrong case
				{Branch: "develop", Worktree: ".worktrees/base"},  // matches Base, NOT Head
				{Branch: "feat/y", Worktree: ".worktrees/feat-y"}, // matches Head (even with non-main Base "release")
			}},
			{Name: "web", Rows: []PlannedRow{
				{Branch: "feat/x", Worktree: ".worktrees/web-x"}, // wrong repo
			}},
		})
		gotMine, gotPlanned := ApplyMinePlanned(mine, p)
		// Input slice must not be mutated.
		if mine[1].Worktree != orig[1].Worktree {
			t.Errorf("input mine mutated: %+v", mine)
		}
		if gotMine[0].Worktree != "" {
			t.Errorf("PR #1 falsely matched: %+v", gotMine[0])
		}
		if gotMine[1].Worktree != ".worktrees/feat-y" {
			t.Errorf("PR #2 worktree = %q", gotMine[1].Worktree)
		}
		if len(gotPlanned.Rows) != 3 {
			t.Fatalf("planned rows = %+v", gotPlanned.Rows)
		}
		for _, r := range gotPlanned.Rows {
			if r.Repo == "api" && r.Branch == "feat/y" {
				t.Errorf("matched planned row not removed: %+v", r)
			}
		}
	})

	t.Run("long branch over MaxPlannedBranch (128) and beyond MaxPlannedRows (200)", func(t *testing.T) {
		longBranch := termsafe.Text("feat/" + strings.Repeat("x", 195)) // 200 chars > MaxPlannedBranch (128)
		var rows []PlannedRow
		for i := range MaxPlannedRows + 5 {
			rows = append(rows, PlannedRow{Branch: termsafe.Text(fmt.Sprintf("b-%03d", i)), Worktree: termsafe.Text(fmt.Sprintf(".worktrees/b-%03d", i))})
		}
		rows[MaxPlannedRows+3] = PlannedRow{Branch: longBranch, Worktree: ".worktrees/long"}

		mine := []MinePR{{Repo: "api", Number: 99, Head: longBranch, Base: "main", UpdatedAt: now}}
		p := StatusPlannedOf([]PlannedRepo{{Name: "api", Rows: rows}})
		if p.More != 5 {
			t.Fatalf("initial more = %d, want 5", p.More)
		}
		gotMine, gotPlanned := ApplyMinePlanned(mine, p)
		if gotMine[0].Worktree != ".worktrees/long" {
			t.Errorf("long branch beyond MaxPlannedRows did not match: %+v", gotMine[0])
		}
		if gotPlanned.More != 4 {
			t.Errorf("planned.More = %d, want 4", gotPlanned.More)
		}

		// Also verify fallback when p.src is nil (using PlannedRow.Head).
		noSrc := StatusPlanned{
			State: PlannedOK,
			Rows: []PlannedRow{{
				Repo:     "api",
				Branch:   termsafe.Text(textfit.Clip(string(longBranch), MaxPlannedBranch)),
				Worktree: ".worktrees/long",
				Head:     longBranch,
			}},
		}
		gotMine2, gotPlanned2 := ApplyMinePlanned(mine, noSrc)
		if gotMine2[0].Worktree != ".worktrees/long" || len(gotPlanned2.Rows) != 0 {
			t.Errorf("noSrc match failed: mine=%+v planned=%+v", gotMine2, gotPlanned2)
		}
	})

	t.Run("planned unavailable leaves everything untouched", func(t *testing.T) {
		mine := []MinePR{{Repo: "api", Number: 1, Head: "feat/x", Base: "main"}}
		gotMine, gotPlanned := ApplyMinePlanned(mine, PlannedNotRead("no place"))
		if gotMine[0].Worktree != "" || gotPlanned.State != PlannedUnavailable {
			t.Fatalf("got mine=%+v planned=%+v", gotMine, gotPlanned)
		}
	})
}

func TestAttackReviewsMineJSONSizeAndFilterBounds(t *testing.T) {
	now := time.Now().UTC()
	big := termsafe.Text(strings.Repeat("𠮷", 300)) // clipped to 256 runes = 1024 bytes each field
	var mine []MinePR
	for i := range 110 {
		repo := "api"
		if i%2 == 1 {
			repo = "web"
		}
		mine = append(mine, MinePR{
			Repo: repo, Number: i + 1, Title: big, Head: big, Base: big, Worktree: big, UpdatedAt: now,
		})
	}
	var prs []OtherPR
	for i := range 50 {
		prs = append(prs, OtherPR{Repo: "api", Number: 1000 + i, Title: big, Author: "alice", Ask: "direct"})
	}
	repos := []CrossRepo{{Name: "api", Status: CrossOK}, {Name: "web", Status: CrossOK}}

	r := ReviewsOf(Others{ReadAt: now, Viewer: "me", Mine: mine, PRs: prs}, repos)
	b, err := json.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	if len(b) > MaxReviewsJSON {
		t.Errorf("JSON size %d > MaxReviewsJSON %d", len(b), MaxReviewsJSON)
	}
	if r.Counts.Mine != len(r.Mine) {
		t.Errorf("Counts.Mine=%d != len(Mine)=%d", r.Counts.Mine, len(r.Mine))
	}

	// Filtering by viewer's login in different case ("ME") keeps Mine and MineNotes, drops others.
	others := Others{
		ReadAt:      now,
		Viewer:      "me",
		Mine:        mine,
		MineFork:    map[string]int{"api": 2, "web": 1},
		MinePartial: true,
		MineNote:    "partial note",
		PRs:         prs,
	}
	rme, bme := ReviewsFiltered(others, repos, FilterCross(CrossFilter{Repo: "api", Author: "ME"}, "me"))
	if bme.Mine != 110 || bme.Direct != 50 {
		t.Errorf("before = %+v", bme)
	}
	if len(rme.PRs) != 0 || rme.Counts.Direct != 0 {
		t.Errorf("other PRs leaked under @me: %+v", rme)
	}
	for _, m := range rme.Mine {
		if m.Repo != "api" {
			t.Errorf("repo web leaked: %+v", m)
		}
	}
	// MineNotes should keep api's fork note + global notes (MinePartial, MineNote), dropping web's fork note.
	if len(rme.MineNotes) != 3 {
		t.Errorf("mine_notes = %+v", rme.MineNotes)
	}

	// Filtering by another author ("alice") clears Mine and MineNotes to non-nil empty slices.
	ralice, balice := ReviewsFiltered(others, repos, FilterCross(CrossFilter{Author: "alice"}, "me"))
	if balice.Mine != 110 || len(ralice.Mine) != 0 || len(ralice.MineNotes) != 0 || ralice.Counts.Mine != 0 {
		t.Fatalf("alice filter: before=%+v ralice=%+v", balice, ralice)
	}
	raw, _ := json.Marshal(ralice)
	if strings.Contains(string(raw), `"mine":null`) || strings.Contains(string(raw), `"mine_notes":null`) {
		t.Errorf("null mine slice in %s", raw)
	}

	// ReviewsNotRead also initializes non-nil empty Mine and MineNotes.
	nr := ReviewsNotRead(ReviewsWait, "wait", 5*time.Second)
	nrb, _ := json.Marshal(nr)
	if strings.Contains(string(nrb), `"mine":null`) || strings.Contains(string(nrb), `"mine_notes":null`) {
		t.Errorf("null mine slice in ReviewsNotRead: %s", nrb)
	}
}

func TestAttackUnlinkedMineAndApplyPlannedConcurrentRace(t *testing.T) {
	now := time.Now().UTC()
	others := Others{
		ReadAt:      now,
		Viewer:      "me",
		Mine:        []MinePR{{Repo: "api", Number: 10, Title: "mine", Head: "feat/x", Base: "main", UpdatedAt: now}},
		MineFork:    map[string]int{"api": 1},
		MinePartial: true,
		PRs:         []OtherPR{{Repo: "api", Number: 20, Title: "other", Author: "alice", Ask: "direct", UpdatedAt: now}},
	}
	repos := []CrossRepo{{Name: "api", Status: CrossOK, GitHub: "octo/api", Linked: map[int]bool{1: true}}}
	planned := StatusPlannedOf([]PlannedRepo{{Name: "api", Rows: []PlannedRow{{Branch: "feat/x", Worktree: ".worktrees/x"}}}})

	var wg sync.WaitGroup
	errs := make(chan error, 12)
	for i := range 12 {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			mine, notes := UnlinkedMine(others, repos)
			m2, p2 := ApplyMinePlanned(mine, planned)
			if len(m2) != 1 || m2[0].Worktree != ".worktrees/x" || len(p2.Rows) != 0 {
				errs <- fmt.Errorf("goroutine %d: mine=%+v planned=%+v", idx, m2, p2)
				return
			}
			rv, before := ReviewsFilteredWithMine(others, repos, m2, notes, FilterCross(CrossFilter{Author: "@me"}, "me"))
			if before.Mine != 1 || len(rv.Mine) != 1 || len(rv.PRs) != 0 {
				errs <- fmt.Errorf("goroutine %d filter: before=%+v rv=%+v", idx, before, rv)
			}
		}(i)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Error(err)
	}
}
