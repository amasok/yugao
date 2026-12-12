package tui

import (
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/readmodel"
)

// The cross-repo view's filters (openspec/changes/archive/2026-12-10-cross-organize/design.md 2 章).

// moveTo puts the cursor on the row of key.
func moveTo(t *testing.T, c *CrossModel, key string) {
	t.Helper()
	items, _ := c.layout(max(c.width, 20))
	for i, it := range items {
		if it.key() == key {
			c.cursor, c.selKey, c.picked = i, key, true
			return
		}
	}
	t.Fatalf("no row %q:\n%s", key, crossScreen(c))
}

func typeFilter(c *CrossModel, s string) {
	crossPress(c, "/")
	for _, r := range s {
		crossPress(c, string(r))
	}
	crossPress(c, "enter")
}

func TestCrossFilterRepoOnNoChangesRow(t *testing.T) {
	t.Parallel()
	c := sectionsModel(CrossOptions{})
	moveTo(t, c, "s\x00infra")
	crossPress(c, "r")
	s := crossScreen(c)
	if !strings.Contains(s, "絞り込み: リポジトリ infra (acme/infra)    r・u・esc で戻す") {
		t.Errorf("no filter line:\n%s", s)
	}
	if !strings.Contains(s, "▾ リポジトリの状態 1 / 1") {
		t.Errorf("no count of the matches:\n%s", s)
	}
	// The sections with no row of infra are not shown.
	for _, no := range []string{"自分の変更", "ほかの人の PR", "feat/login"} {
		if strings.Contains(s, no) {
			t.Errorf("%q shows:\n%s", no, s)
		}
	}
	if k := cursorKey(t, c); k != "s\x00infra" {
		t.Errorf("cursor on %q", k)
	}
	// r again, on any row, takes it off.
	crossPress(c, "r")
	if s := crossScreen(c); strings.Contains(s, "絞り込み:") || !strings.Contains(s, "▾ 自分の変更 2") {
		t.Errorf("r twice:\n%s", s)
	}
	if k := cursorKey(t, c); k != "c\x00api\x00c1" {
		t.Errorf("cursor on %q after the filter went", k)
	}
}

func TestCrossFilterRepoCounts(t *testing.T) {
	t.Parallel()
	c := sectionsModel(CrossOptions{})
	crossPress(c, "r") // on api's first change
	s := crossScreen(c)
	for _, want := range []string{"▾ 自分の変更 2 / 2", "▾ あなたに依頼 1 / 1", "▾ チームに依頼 1 / 1", "▸ 指定なし・見るだけ 1 / 1"} {
		if !strings.Contains(s, want) {
			t.Errorf("no %q:\n%s", want, s)
		}
	}
	if strings.Contains(s, "リポジトリの状態") {
		t.Errorf("infra's section shows:\n%s", s)
	}
	// r on a heading, with no filter, asks for a row.
	crossPress(c, "r", "k", "r")
	if !strings.Contains(crossScreen(c), "行の上で押してください") {
		t.Errorf("r on a heading:\n%s", crossScreen(c))
	}
}

func TestCrossFilterAuthor(t *testing.T) {
	t.Parallel()
	// u on the viewer's own row: the own rows only.
	c := sectionsModel(CrossOptions{})
	crossPress(c, "u")
	s := crossScreen(c)
	if !strings.Contains(s, "作者 自分") || !strings.Contains(s, "▾ 自分の変更 2 / 2") {
		t.Errorf("u on an own row:\n%s", s)
	}
	for _, no := range []string{"リポジトリの状態", "ほかの人の PR"} {
		if strings.Contains(s, no) {
			t.Errorf("%q shows:\n%s", no, s)
		}
	}

	// u on another's row: that login only.
	c = sectionsModel(CrossOptions{})
	moveTo(t, c, "o\x00api\x0052")
	crossPress(c, "u")
	s = crossScreen(c)
	if !strings.Contains(s, "作者 @alice") || !strings.Contains(s, "▾ あなたに依頼 1 / 1") {
		t.Errorf("u on alice's row:\n%s", s)
	}
	for _, no := range []string{"自分の変更", "リポジトリの状態", "チームに依頼", "Tune pool size"} {
		if strings.Contains(s, no) {
			t.Errorf("%q shows:\n%s", no, s)
		}
	}
	if k := cursorKey(t, c); k != "o\x00api\x0052" {
		t.Errorf("cursor on %q", k)
	}

	// An author gone ("?") is refused.
	c = sectionsModel(CrossOptions{})
	c.others.PRs[0].Author = "?"
	moveTo(t, c, "o\x00api\x0052")
	crossPress(c, "u")
	if s := crossScreen(c); !strings.Contains(s, "作者の分からない PR です") || strings.Contains(s, "絞り込み:") {
		t.Errorf("u on ?:\n%s", s)
	}
	// A row with no author is refused too.
	moveTo(t, c, "s\x00infra")
	crossPress(c, "u")
	if s := crossScreen(c); !strings.Contains(s, "この行には作者がありません") || strings.Contains(s, "絞り込み:") {
		t.Errorf("u on a repository's row:\n%s", s)
	}
}

func TestCrossFilterAllAndEsc(t *testing.T) {
	t.Parallel()
	c := sectionsModel(CrossOptions{})
	c.others.PRs = append(c.others.PRs, readmodel.OtherPR{Repo: "infra", Number: 9, Title: "Add cache", Author: "alice", Ask: "direct"})
	moveTo(t, c, "o\x00api\x0052")
	c.width = 120
	crossPress(c, "r")
	// The filter moved the cursor to the first row: back to alice's.
	moveTo(t, c, "o\x00api\x0052")
	crossPress(c, "u")
	typeFilter(c, "rate")
	s := crossScreen(c)
	if !strings.Contains(s, `絞り込み: リポジトリ api (acme/api) ・ 作者 @alice ・ 文字 "rate"`) {
		t.Errorf("no filter line:\n%s", s)
	}
	if !strings.Contains(s, "▾ あなたに依頼 1 / 2") || strings.Contains(s, "Add cache") {
		t.Errorf("r+u+/:\n%s", s)
	}
	// A text no row has: the line that says so.
	c.filter = "zzz"
	c.refilter()
	if s := crossScreen(c); !strings.Contains(s, "絞り込みに合う行はありません (esc で戻す)") {
		t.Errorf("no match:\n%s", s)
	}

	// esc takes them all off; the folded sections stay.
	c.folded[secTeam] = true
	crossPress(c, "esc")
	s = crossScreen(c)
	if strings.Contains(s, "絞り込み:") || c.filter != "" || c.fRepo != "" || c.fAuthor != "" {
		t.Errorf("esc left a filter:\n%s", s)
	}
	if !strings.Contains(s, "▸ チームに依頼 1") || !strings.Contains(s, "▸ 指定なし・見るだけ 1") {
		t.Errorf("esc changed the folds:\n%s", s)
	}
}

func TestCrossFilterRepoGoneWithItsRegistration(t *testing.T) {
	t.Parallel()
	c := sectionsModel(CrossOptions{})
	moveTo(t, c, "s\x00infra")
	crossPress(c, "r")
	c.Update(regMsg{gen: c.gen, reg: app.Registration{Repos: []app.RegisteredRepo{{Name: "api", GitHub: "acme/api"}}}})
	s := crossScreen(c)
	if c.fRepo != "" || strings.Contains(s, "絞り込み:") {
		t.Errorf("the filter stayed:\n%s", s)
	}
	if !strings.Contains(s, "infra の登録がなくなったので、絞り込みを戻しました") {
		t.Errorf("no note:\n%s", s)
	}
	if k := cursorKey(t, c); k != "c\x00api\x00c1" {
		t.Errorf("cursor on %q", k)
	}
}

func TestCrossFilterLoginPrefix(t *testing.T) {
	t.Parallel()
	c := sectionsModel(CrossOptions{})
	c.folded = map[string]bool{}
	c.others.PRs = append(c.others.PRs, readmodel.OtherPR{Repo: "api", Number: 60, Title: "ALIas fix", Author: "bob", Ask: "none"})
	typeFilter(c, "@ALI")
	s := crossScreen(c)
	if !strings.Contains(s, "#52") || strings.Contains(s, "ALIas fix") || strings.Contains(s, "Tune pool size") {
		t.Errorf("/@ALI:\n%s", s)
	}
	if strings.Contains(s, "自分の変更") || strings.Contains(s, "リポジトリの状態") {
		t.Errorf("/@ALI showed rows with no such author:\n%s", s)
	}

	// /@<the viewer's login> is the own rows, once the viewer is known.
	c.filter = "@KAI"
	c.refilter()
	if s := crossScreen(c); strings.Contains(s, "自分の変更") {
		t.Errorf("/@KAI before the viewer is known:\n%s", s)
	}
	c.others.Viewer = "kai"
	c.refilter()
	if s := crossScreen(c); !strings.Contains(s, "▾ 自分の変更 2 / 2") || strings.Contains(s, "#52") {
		t.Errorf("/@KAI:\n%s", s)
	}
	c.filter = "@me"
	c.others.Viewer = ""
	c.refilter()
	if s := crossScreen(c); !strings.Contains(s, "▾ 自分の変更 2 / 2") {
		t.Errorf("/@me:\n%s", s)
	}
}
