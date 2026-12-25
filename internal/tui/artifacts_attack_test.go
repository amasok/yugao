package tui

import (
	"slices"
	"strings"
	"testing"
	"unicode"

	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// Attacks on the artifacts' screens (openspec/changes/archive/2026-12-25-pr-artifacts design-tui.md).

const artNasty = "\x1b[2J\x1b]52;c;aGk=\x07\r\n\t\u200b\u202e\u2066\u009b31m\x7f"

func checkArtScreen(t *testing.T, m *Model, w int, what string) {
	t.Helper()
	raw := m.render()
	for _, bad := range []string{"\x1b]52", "\x1b[2J", "\x07", "\r", "\u202e", "\u2066", "\u200b", "\u009b"} {
		if strings.Contains(raw, bad) {
			t.Fatalf("%s: the screen has %q", what, bad)
		}
	}
	screen := ansi.Strip(raw)
	for _, r := range screen {
		if r != '\n' && unicode.IsControl(r) {
			t.Fatalf("%s: a control %U on the screen", what, r)
		}
	}
	for _, line := range strings.Split(screen, "\n") {
		if cellWidth(line) > w {
			t.Fatalf("%s: a line of %d cells: %q", what, cellWidth(line), line)
		}
		if strings.HasPrefix(line, "│") && !strings.HasSuffix(line, "│") {
			t.Fatalf("%s: the frame is broken: %q", what, line)
		}
	}
}

func TestAttackArtifactScreensHostileAndTiny(t *testing.T) {
	t.Parallel()
	long := strings.Repeat("x", 64*1024)
	wide := strings.Repeat("漢👨‍👩‍👧e\u0301", 3000)
	for _, typ := range []string{review.ArtifactMarkdown, review.ArtifactHTML, review.ArtifactOther} {
		for _, body := range []string{long, wide, "# " + artNasty + "\n[a" + artNasty + "](https://x.example/" + artNasty + ")\n```\n\t\t" + artNasty + "\n```\n", strings.Repeat("\t", 500), ""} {
			evil := artItem(201, 1<<31-1, artNasty+strings.Repeat("名", 231), typ, body, len(body), "mallory"+artNasty+strings.Repeat("l", 200))
			evil.Updater = termsafe.TextOf("upd" + artNasty + strings.Repeat("u", 200))
			evil.CommitOID, evil.BodyTruncated = artOld, true
			for _, size := range [][2]int{{20, 6}, {20, 50}, {24, 8}, {39, 12}, {80, 24}, {90, 6}, {200, 50}} {
				for _, lang := range []i18n.Lang{i18n.Ja, i18n.En} {
					m, c, _ := artFixture(t, size[0], size[1], lang, evil)
					c.arts.Outcome, c.arts.Reason = "failed", termsafe.TextOf("boom"+artNasty+long[:500])
					c.arts.More, c.arts.Skipped = true, 3
					what := typ + " " + lang.String()
					artKeys(m, "a")
					checkArtScreen(t, m, size[0], what+" list")
					artKeys(m, "n", "enter")
					drawMD(m)
					if !onTop[*artifactView](m) {
						t.Fatalf("%s: enter opened %T", what, m.top())
					}
					checkArtScreen(t, m, size[0], what+" body")
					for _, k := range []string{"j", "ctrl+d", "G", "j", "ctrl+u", "k", "home", "m", "G", "n"} {
						artKeys(m, k)
						drawMD(m)
						checkArtScreen(t, m, size[0], what+" body after "+k)
					}
					if typ != review.ArtifactMarkdown && m.showsMD() {
						t.Fatalf("%s is given to the Markdown drawer", typ)
					}
					artKeys(m, "?")
					checkArtScreen(t, m, size[0], what+" help")
				}
			}
		}
	}
}

// Who wrote it is the columns': one's own that another changed is not "you", whatever the
// name says.
func TestAttackArtifactWriterFromColumns(t *testing.T) {
	t.Parallel()
	a := review.Artifact{GHID: 9, Number: 1, Name: "● あなた", Type: review.ArtifactMarkdown, Body: "● あなた\n", Creator: "me", CreatorID: 5, Updater: "mallory", UpdaterID: 6}
	got := readmodel.FromArtifact(a, artHead, 5, true)
	if got.Mine {
		t.Fatal("one's own that another changed is mine")
	}
	m, _, _ := artFixture(t, 120, 24, i18n.Ja, got)
	artKeys(m, "a")
	wantOnScreen(t, screenOf(m), "○ github:mallory")
	artKeys(m, "enter")
	drawMD(m)
	wantOnScreen(t, screenOf(m), "│ ○ github:mallory", "agent には渡していません")
}

// An answer asked for by a list since closed is not taken by the list opened after it.
func TestAttackArtifactsAnswerOfClosedList(t *testing.T) {
	t.Parallel()
	m, c, _ := artFixture(t, 120, 24, i18n.Ja)
	stale := msgsOf(m.openArtifacts()) // asked, not yet answered
	m.pop()
	m.opt.Query.(*fakeQuery).write(c.ov.ID, func(c *fakeChange) { c.arts.Items[2].Name = "coverage-new" })
	artKeys(m, "a")
	wantOnScreen(t, screenOf(m), "#3 coverage-new")
	hand(m, stale)
	wantOnScreen(t, screenOf(m), "#3 coverage-new")
}

// n twice before the first write ends never takes back what it just handed, nor hands
// with another mark.
func TestAttackArtifactHandTwice(t *testing.T) {
	t.Parallel()
	m, c, h := artFixture(t, 120, 24, i18n.Ja)
	artKeys(m, "a")
	_, first := m.Update(keyMsg("n"))
	_, second := m.Update(keyMsg("n"))
	settle(m, first)
	settle(m, second)
	want := "user:tui 103 " + c.arts.Items[2].Mark + " true"
	for _, call := range h.calls {
		if call != want {
			t.Errorf("calls = %q", h.calls)
		}
	}
}

// Back on the list (esc from the change), no change is open: no sync reads artifacts.
func TestAttackArtifactsSyncAfterLeavingTheChange(t *testing.T) {
	t.Parallel()
	m, c, _ := artFixture(t, 120, 24, i18n.Ja)
	rec := &recSync{}
	m.opt.Sync = rec
	item := readmodel.BoardItem{GH: &readmodel.GHBoard{}}
	item.ID, item.State = c.ov.ID, "published"
	m.board = []readmodel.BoardItem{item}
	artKeys(m, "a", "esc", "esc")
	if !onTop[*listView](m) {
		t.Fatalf("top = %T", m.top())
	}
	rec.opts = nil
	settle(m, m.syncAll())
	if got := rec.opts[c.ov.ID]; len(got) != 1 || !got[0].NoArtifacts {
		t.Errorf("syncs from the list = %+v", got)
	}
}

// o opens nothing that is not the checked repository's pull request.
func TestAttackArtifactOpenBadURL(t *testing.T) {
	t.Parallel()
	for _, u := range []string{"https://evil.example/acme/api/pull/42", "https://github.com/acme/api/pull/42/../../evil", "https://github.com/acme/api/pull/43", "file:///etc/passwd", ""} {
		m, c, _ := artFixture(t, 120, 24, i18n.Ja)
		c.ov.PRURL = termsafe.TextOf(u)
		settle(m, m.loadOverview())
		var opened []string
		m.opt.OpenURL = func(u string) error { opened = append(opened, u); return nil }
		artKeys(m, "a", "o", "enter", "o")
		if len(slices.Compact(opened)) != 0 {
			t.Errorf("%q: opened %q", u, opened)
		}
	}
}
