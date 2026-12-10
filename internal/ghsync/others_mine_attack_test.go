package ghsync

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"testing"
	"unicode/utf8"

	"github.com/amasok/yugao/internal/termsafe"
	"github.com/amasok/yugao/internal/testsupport/fakegithub"
)

// Attacks on reading the viewer's own open PRs in ghsync
// (openspec/changes/archive/2026-12-10-cross-organize/design-read.md 2.1, 3, 6, 7).

func TestAttackOthersMineRefSanitizationAndTitleClipping(t *testing.T) {
	badRefs := []string{
		"",
		"feat\x1b[2J",
		"feat\x00x",
		"feat\x07x",
		"feat\x7fx",
		"feat\u009bx",
		"feat\nx",
		"feat\rx",
		"feat\tx",
		"feat x",
		"feat\u200bx",
		"feat\u00adx",
		"feat\ufeffx",
		"feat\u2060x",
		"feat\u202ex",
		"feat\u2066x",
		"feat\U000E0041x",
		"feat\u2028x",
		"feat\u2029x",
		"feat..bar",
		"feat@{0}",
		"feat//bar",
		"feat.lock",
		"-feat",
		"/feat",
		"feat/",
		"feat.",
		"@",
		"feat~1",
		"feat^1",
		"feat:bar",
		"feat?bar",
		"feat*bar",
		"feat[bar",
		`feat\bar`,
		strings.Repeat("a", 256),
	}

	var prs []fakegithub.OtherPR
	num := 1
	for _, ref := range badRefs {
		// Invalid headRefName with valid baseRefName.
		prs = append(prs, fakegithub.OtherPR{
			Number: num, Title: "bad head", Author: "me", Head: ref, Base: "main", UpdatedAt: ago(1),
		})
		num++
		// Valid headRefName with invalid baseRefName.
		prs = append(prs, fakegithub.OtherPR{
			Number: num, Title: "bad base", Author: "me", Head: fmt.Sprintf("good-%d", num), Base: ref, UpdatedAt: ago(1),
		})
		num++
	}
	// head == base (dropped) vs case difference (kept) vs 255-byte ref (kept).
	prs = append(prs,
		fakegithub.OtherPR{Number: 9001, Title: "same", Author: "me", Head: "main", Base: "main", UpdatedAt: ago(1)},
		fakegithub.OtherPR{Number: 9002, Title: "case diff", Author: "ME", Head: "Main", Base: "main", UpdatedAt: ago(2)},
		fakegithub.OtherPR{
			Number:    9003,
			Title:     "t\x1b]52;c;aGk=\x07\x1b[2J\u200b\u00ad\ufeff\u202e\u2066\U000E0041\u2028\r\n\t" + strings.Repeat("𠮷", 400),
			Author:    "me",
			Head:      strings.Repeat("b", 255),
			Base:      "main",
			Draft:     true,
			UpdatedAt: ago(0),
		},
	)

	imp, _, o := othersImporter(t)
	o.Repo("acme", "api", prs...)
	read, _, err := imp.OthersPRs(context.Background(), []string{"acme/api"}, true)
	if err != nil {
		t.Fatal(err)
	}
	if len(read.Mine) != 2 {
		t.Fatalf("mine len = %d, want 2: %+v", len(read.Mine), read.Mine)
	}
	if read.Mine[0].Number != 9003 || read.Mine[1].Number != 9002 {
		t.Fatalf("mine numbers = [%d, %d]", read.Mine[0].Number, read.Mine[1].Number)
	}
	got := read.Mine[0]
	if len(got.Head) != 255 || !got.Draft {
		t.Errorf("got head len=%d draft=%v", len(got.Head), got.Draft)
	}
	if unsafeText(got.Title) || !termsafe.Safe(got.Title) {
		t.Errorf("unsafe title %q", got.Title)
	}
	if strings.ContainsAny(got.Title, "\r\n\t") {
		t.Errorf("title kept line breaks/tabs: %q", got.Title)
	}
	if n := utf8.RuneCountInString(got.Title); n > maxOtherTitle {
		t.Errorf("title runes = %d, want <= %d", n, maxOtherTitle)
	}
	if read.Viewer != "me" {
		t.Errorf("viewer = %q", read.Viewer)
	}
	if len(read.PRs) != 0 {
		t.Errorf("viewer's own PRs leaked into read.PRs: %+v", read.PRs)
	}
}

func TestAttackOthersMineInvalidViewerAndNumberBounds(t *testing.T) {
	t.Run("invalid viewer login is refused or never gets org", func(t *testing.T) {
		for _, login := range []string{"evil\x1b[2J", strings.Repeat("a", 40)} {
			lj, _ := json.Marshal(login)
			imp, _ := rawImporter(t, map[string]string{
				"Viewer":       fmt.Sprintf(`{"data":{"viewer":{"id":"U_x","login":%s},`+rateJSON+`}}`, lj),
				"OthersPRs":    `{"data":{"r0":{"nameWithOwner":"acme/api","pullRequests":{"totalCount":0,"nodes":[]}},` + rateJSON + `}}`,
				"OthersSearch": `{"data":{"direct":{"issueCount":0,"nodes":[]},"any":{"issueCount":0,"nodes":[]},"mine":{"issueCount":0,"nodes":[]},` + rateJSON + `}}`,
			})
			read, _, err := imp.OthersPRs(context.Background(), []string{"acme/api"}, true)
			if err == nil || read.Viewer != "" {
				t.Errorf("login %q: read.Viewer=%q err=%v", login, read.Viewer, err)
			}
		}
		// Bot viewer succeeds without sending org query.
		imp, asked := rawImporter(t, map[string]string{
			"Viewer":       `{"data":{"viewer":{"id":"U_bot","login":"app[bot]"},` + rateJSON + `}}`,
			"OthersPRs":    `{"data":{"r0":{"nameWithOwner":"acme/api","pullRequests":{"totalCount":0,"nodes":[]}},` + rateJSON + `}}`,
			"OthersSearch": `{"data":{"direct":{"issueCount":0,"nodes":[]},"any":{"issueCount":0,"nodes":[]},"mine":{"issueCount":0,"nodes":[]},` + rateJSON + `}}`,
		})
		if _, _, err := imp.OthersPRs(context.Background(), []string{"acme/api"}, true); err != nil {
			t.Fatal(err)
		}
		for _, q := range asked() {
			if strings.Contains(q, "org:") {
				t.Errorf("bot viewer sent org query: %s", q)
			}
		}
	})

	t.Run("number bounds 0, negative, 1<<31 dropped; 1 and 1<<31-1 kept", func(t *testing.T) {
		imp, _ := rawImporter(t, map[string]string{
			"OthersPRs": `{"data":{"r0":{"nameWithOwner":"acme/api","pullRequests":{"totalCount":5,"nodes":[
				{"number":0,"title":"zero","headRefName":"b0","baseRefName":"main","author":{"login":"me"}},
				{"number":-1,"title":"neg","headRefName":"bneg","baseRefName":"main","author":{"login":"me"}},
				{"number":2147483648,"title":"over","headRefName":"bo","baseRefName":"main","author":{"login":"me"}},
				{"number":1,"title":"min","headRefName":"b1","baseRefName":"main","author":{"login":"me"}},
				{"number":2147483647,"title":"max","headRefName":"bmax","baseRefName":"main","author":{"login":"me"}}
			]}},` + rateJSON + `}}`,
			"OthersSearch": `{"data":{"direct":{"issueCount":0,"nodes":[]},"any":{"issueCount":0,"nodes":[]},"mine":{"issueCount":0,"nodes":[]},` + rateJSON + `}}`,
		})
		read, _, err := imp.OthersPRs(context.Background(), []string{"acme/api"}, false)
		if err != nil {
			t.Fatal(err)
		}
		if len(read.Mine) != 2 {
			t.Fatalf("mine = %+v", read.Mine)
		}
		got := map[int]bool{}
		for _, m := range read.Mine {
			got[m.Number] = true
		}
		if !got[1] || !got[2147483647] {
			t.Errorf("got numbers = %+v", got)
		}
	})
}

func TestAttackOthersMineForkDedupAndListPrecedence(t *testing.T) {
	// Fork PR #5 appears in BOTH OpenPullsOf and mine search -> MineFork counted once.
	// PR #6 appears in list (Title "from list", Cross: false) and search (Title "from search", Cross: true) -> list wins!
	// Unregistered repo acme/secret in mine search -> ignored (neither Mine nor MineFork).
	// Case-insensitive repo name ACME/API registered matches acme/api in search.
	imp, _ := rawImporter(t, map[string]string{
		"OthersPRs": `{"data":{"r0":{"nameWithOwner":"acme/api","pullRequests":{"totalCount":3,"nodes":[
			{"number":5,"title":"fork main->main","headRefName":"main","baseRefName":"main","isCrossRepository":true,"author":{"login":"me"},"updatedAt":"2026-12-01T00:00:00Z"},
			{"number":6,"title":"from list","headRefName":"feat/list","baseRefName":"main","isCrossRepository":false,"author":{"login":"me"},"updatedAt":"2026-12-01T00:00:00Z"},
			{"number":7,"title":"fork bad ref","headRefName":"bad..ref","baseRefName":"main","isCrossRepository":true,"author":{"login":"me"},"updatedAt":"2026-12-01T00:00:00Z"}
		]}},` + rateJSON + `}}`,
		"OthersSearch": `{"data":{
			"direct":{"issueCount":0,"nodes":[]},
			"any":{"issueCount":0,"nodes":[]},
			"mine":{"issueCount":4,"nodes":[
				{"number":5,"title":"fork dup","headRefName":"main","baseRefName":"main","isCrossRepository":true,"author":{"login":"me"},"repository":{"nameWithOwner":"acme/api"},"updatedAt":"2026-12-01T00:00:00Z"},
				{"number":6,"title":"from search","headRefName":"feat/search","baseRefName":"main","isCrossRepository":true,"author":{"login":"me"},"repository":{"nameWithOwner":"acme/api"},"updatedAt":"2026-12-01T00:00:00Z"},
				{"number":8,"title":"unregistered","headRefName":"feat/u","baseRefName":"main","isCrossRepository":false,"author":{"login":"me"},"repository":{"nameWithOwner":"acme/secret"},"updatedAt":"2026-12-01T00:00:00Z"},
				{"number":9,"title":"fork unregistered","headRefName":"feat/u2","baseRefName":"main","isCrossRepository":true,"author":{"login":"me"},"repository":{"nameWithOwner":"acme/secret"},"updatedAt":"2026-12-01T00:00:00Z"}
			]},` + rateJSON + `}}`,
	})
	read, _, err := imp.OthersPRs(context.Background(), []string{"ACME/API"}, false)
	if err != nil {
		t.Fatal(err)
	}
	if read.MineFork["ACME/API"] != 2 {
		t.Errorf("MineFork = %+v, want ACME/API:2 (no double count, no secret repo)", read.MineFork)
	}
	if len(read.Mine) != 1 || read.Mine[0].Number != 6 || read.Mine[0].Title != "from list" || read.Mine[0].Repo != "ACME/API" {
		t.Errorf("mine = %+v", read.Mine)
	}
}

func TestAttackOthersMinePartialBoundaries(t *testing.T) {
	t.Run("exact 100 mine PRs does not set MinePartial", func(t *testing.T) {
		imp, _, o := othersImporter(t)
		var prs []fakegithub.OtherPR
		for i := 1; i <= 100; i++ {
			prs = append(prs, fakegithub.OtherPR{
				Number: i, Title: fmt.Sprintf("m%d", i), Author: "me",
				Head: fmt.Sprintf("b%d", i), Base: "main", UpdatedAt: ago(i),
			})
		}
		o.Repo("acme", "api", prs...)
		read, _, err := imp.OthersPRs(context.Background(), []string{"acme/api"}, false)
		if err != nil {
			t.Fatal(err)
		}
		if len(read.Mine) != 100 || read.MinePartial {
			t.Fatalf("len=%d partial=%v", len(read.Mine), read.MinePartial)
		}
	})

	t.Run("101 mine PRs across two owners caps at 100 newest and sets MinePartial", func(t *testing.T) {
		imp, _, o := othersImporter(t)
		var acmePRs, betaPRs []fakegithub.OtherPR
		for i := 0; i < 60; i++ {
			acmePRs = append(acmePRs, fakegithub.OtherPR{
				Number: 1000 + i, Title: fmt.Sprintf("a%d", i), Author: "me",
				Head: fmt.Sprintf("a%d", i), Base: "main", UpdatedAt: ago(i * 2),
			})
		}
		for i := 0; i < 41; i++ {
			betaPRs = append(betaPRs, fakegithub.OtherPR{
				Number: 2000 + i, Title: fmt.Sprintf("b%d", i), Author: "me",
				Head: fmt.Sprintf("b%d", i), Base: "main", UpdatedAt: ago(i*2 + 1),
			})
		}
		o.Repo("acme", "api", acmePRs...)
		o.Repo("beta", "web", betaPRs...)
		read, _, err := imp.OthersPRs(context.Background(), []string{"acme/api", "beta/web"}, false)
		if err != nil {
			t.Fatal(err)
		}
		if len(read.Mine) != maxMine || !read.MinePartial {
			t.Fatalf("len=%d partial=%v", len(read.Mine), read.MinePartial)
		}
		// Verify descending UpdatedAt order and that oldest (#1059 at ago(118)) was dropped.
		for i := 1; i < len(read.Mine); i++ {
			if read.Mine[i].UpdatedAt.After(read.Mine[i-1].UpdatedAt) {
				t.Fatalf("mine[%d] after mine[%d]", i, i-1)
			}
		}
		for _, m := range read.Mine {
			if m.Number == 1059 {
				t.Errorf("oldest PR #1059 was not truncated")
			}
		}
	})

	t.Run("search issueCount exceeding nodes sets MinePartial even under 100", func(t *testing.T) {
		imp, _ := rawImporter(t, map[string]string{
			"OthersPRs": `{"data":{"r0":{"nameWithOwner":"acme/api","pullRequests":{"totalCount":0,"nodes":[]}},` + rateJSON + `}}`,
			"OthersSearch": `{"data":{
				"direct":{"issueCount":0,"nodes":[]},
				"any":{"issueCount":0,"nodes":[]},
				"mine":{"issueCount":5,"nodes":[
					{"number":1,"title":"one","headRefName":"b1","baseRefName":"main","author":{"login":"me"},"repository":{"nameWithOwner":"acme/api"}}
				]},` + rateJSON + `}}`,
		})
		read, _, err := imp.OthersPRs(context.Background(), []string{"acme/api"}, false)
		if err != nil {
			t.Fatal(err)
		}
		if len(read.Mine) != 1 || !read.MinePartial {
			t.Fatalf("len=%d partial=%v", len(read.Mine), read.MinePartial)
		}
	})
}

func TestAttackOthersMineErrSanitizedAndOrgRefusalRetry(t *testing.T) {
	t.Run("hostile mine search error sanitized and clipped; direct/any and list mine stay", func(t *testing.T) {
		longMsg := "\x1b[31m\u202e\x07" + strings.Repeat("え", 300)
		mj, _ := json.Marshal(longMsg)
		imp, _ := rawImporter(t, map[string]string{
			"OthersPRs": `{"data":{"r0":{"nameWithOwner":"acme/api","pullRequests":{"totalCount":2,"nodes":[
				{"number":1,"title":"list mine","headRefName":"f1","baseRefName":"main","author":{"login":"me"}},
				{"number":2,"title":"other","author":{"login":"alice"},"reviewRequests":{"nodes":[{"requestedReviewer":{"__typename":"User","login":"me"}}]}}
			]}},` + rateJSON + `}}`,
			"OthersSearch": fmt.Sprintf(`{"data":{
				"direct":{"issueCount":1,"nodes":[{"number":2,"title":"other","author":{"login":"alice"},"repository":{"nameWithOwner":"acme/api"}}]},
				"any":{"issueCount":0,"nodes":[]},
				"mine":null,
				`+rateJSON+`},
				"errors":[{"type":"FORBIDDEN","path":["mine"],"message":%s}]}`, mj),
		})
		read, _, err := imp.OthersPRs(context.Background(), []string{"acme/api"}, false)
		if err != nil {
			t.Fatal(err)
		}
		if read.MineErr == "" || unsafeText(read.MineErr) || utf8.RuneCountInString(read.MineErr) > 200 {
			t.Errorf("MineErr = %q (runes=%d)", read.MineErr, utf8.RuneCountInString(read.MineErr))
		}
		if len(read.Mine) != 1 || read.Mine[0].Number != 1 {
			t.Errorf("list-collected mine lost: %+v", read.Mine)
		}
		if read.DirectErr != "" || read.TeamErr != "" || len(read.PRs) != 1 {
			t.Errorf("direct/any affected: PRs=%+v derr=%q terr=%q", read.PRs, read.DirectErr, read.TeamErr)
		}
	})

	t.Run("org refusal retry does not double-count MineFork", func(t *testing.T) {
		imp, fake, o := othersImporter(t)
		o.FailOrg("acme", fakegithub.OrgErrNullData, "INSUFFICIENT_SCOPES", 0)
		o.Repo("acme", "api",
			fakegithub.OtherPR{Number: 10, Title: "mine", Author: "me", Head: "f1", Base: "main", UpdatedAt: ago(1)},
			fakegithub.OtherPR{Number: 11, Title: "fork", Author: "me", Head: "main", Base: "main", Cross: true, UpdatedAt: ago(2)},
		)
		read, _, err := imp.OthersPRs(context.Background(), []string{"acme/api"}, true)
		if err != nil {
			t.Fatal(err)
		}
		if !read.OrgRefused || read.MineFork["acme/api"] != 1 || len(read.Mine) != 1 {
			t.Fatalf("read = %+v", read)
		}
		noMutation(t, fake)
	})
}

func TestAttackOthersMineConcurrentRace(t *testing.T) {
	imp, _, o := othersImporter(t)
	o.Repo("acme", "api",
		fakegithub.OtherPR{Number: 1, Title: "mine", Author: "me", Head: "f1", Base: "main", UpdatedAt: ago(1)},
		fakegithub.OtherPR{Number: 2, Title: "fork", Author: "me", Head: "main", Base: "main", Cross: true, UpdatedAt: ago(2)},
		fakegithub.OtherPR{Number: 3, Title: "other", Author: "alice", Users: []string{"me"}, UpdatedAt: ago(3)},
	)
	var wg sync.WaitGroup
	errs := make(chan error, 8)
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			r, _, err := imp.OthersPRs(context.Background(), []string{"acme/api"}, true)
			if err != nil {
				errs <- err
				return
			}
			if len(r.Mine) != 1 || r.MineFork["acme/api"] != 1 || len(r.PRs) != 1 {
				errs <- fmt.Errorf("unexpected read: %+v", r)
			}
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Error(err)
	}
}
