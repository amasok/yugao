package tui

import (
	"slices"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// Where the HTML comments are left out and told and the long URLs shortened, and where all of
// a text is drawn (#313, openspec/changes/archive/2026-12-24-overview-reading design.md 3 and 6.2).

const (
	placeBody = "見る\n\n所 <!-- agent: secret --> です\n\n<https://docs.example.com/aaaaaaaaaaaaaaaaaaaa-aaaaaaaa-MIDDLE-aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa>"
	placeLine = "隠れたコメント 1 件。m で原文"
)

// sentComment is a comment handed over, by the agent.
func sentComment(id, body string) readmodel.Comment {
	return readmodel.Comment{ID: id, Author: "agent:mcp:x", AuthorKind: "agent", Body: termsafe.TextOf(body)}
}

// onThread is m on the screen of its thread id.
func onThread(m *Model, id string) *Model {
	m.pop() // the overview
	m.openThread(id)
	return m
}

// threadScreen is th's own screen, w cells wide.
func threadScreen(w int, th readmodel.Thread) *Model {
	m := diffModel([]readmodel.DiffFile{sampleFile()}, th)
	m.width, m.height = w, 200
	return onThread(m, th.ID)
}

// lineSaid is a local thread with one comment handed over.
func lineSaid(body string) readmodel.Thread {
	return lineThread("th_place000001", "RIGHT", 3, 3, false, sentComment("cm_1", body))
}

// replyThread is GitHub's thread with r as its reply.
func replyThread(r readmodel.ReplyDraft, body string) readmodel.Thread {
	th := ghThread("th_place000001", 3, "3 に")
	r.ID, r.Body, r.WrittenBy = "rd_1", termsafe.TextOf(body), "claude"
	th.ReplyDraft = &r
	return th
}

// placesHiding are the screens that take m, on body.
func placesHiding(t *testing.T, w int, body string) map[string]*Model {
	t.Helper()
	overview := theirsModel(w, 200, body)
	summary := theirsModel(w, 200, "説明")
	summary.ov.LastRound, summary.ov.LastRoundMessage = 1, termsafe.TextOf(body)
	comments, _, _ := comModel(t, w, 200, lineSaid(body))
	diff := diffModel([]readmodel.DiffFile{sampleFile()}, lineSaid(body))
	diff.width, diff.height = w, 200
	sent := localDraftThread(&readmodel.ReplyDraft{ID: "rd_1", Body: termsafe.TextOf(body), AuthorKind: "user", State: "posted"})
	sent.Sent = true
	version := threadScreen(w, lineSaid("ほか"))
	version.versions = map[string][]readmodel.ProposalVersion{"th_place000001": {{Kind: kindPlan, Version: 1, Body: termsafe.TextOf(body), WrittenBy: "claude", AuthorKind: "agent"}}}
	version.verOpen = map[string]bool{"th_place000001\x00v:" + kindPlan + ":1": true}
	return map[string]*Model{
		"the overview's description": overview,
		"the agent's summary":        summary,
		"the comments' tab":          comments,
		"a thread":                   threadScreen(w, lineSaid(body)),
		"under the diff":             diff,
		"a response":                 threadScreen(w, ghThread("th_place000001", 3, body)),
		"a line comment sent":        threadScreen(w, sent),
		"a version before":           version,
		"a plan accepted":            threadScreen(w, planThread("th_place000001", planOf("accepted", 1, body))),
	}
}

// placesWhole are the screens and the texts drawn whole, on body.
func placesWhole(t *testing.T, w int, body string) map[string]*Model {
	t.Helper()
	draft := lineSaid(body)
	draft.Comments[0].Draft, draft.Comments[0].AuthorKind, draft.Comments[0].Author = true, "user", "user:tui"

	pub, _ := viewModel(t, nil)
	pv := pubPV("c1")
	pv.Body, pv.TaskLink = termsafe.TextOf(body), ""
	pub.pushView(&pubView{pv: pv})

	send, _, _ := sceneOpened(t, w, 200, i18n.Ja, theirsScene, func(f *fakeSend) {
		f.list.Review.Lines[1].Body = termsafe.TextOf(body)
	})
	onSendRow(t, send, "thread:th_b")
	typ(send, "enter", "m") // (raw as it opens)

	input := theirsModel(w, 200, "説明")
	input.openInput(inputState{title: "x", initial: body, preview: true})

	// The agent's tab asks for no drawing, but takes the ones there are.
	agent, _, _ := agentThreadsModel(t)
	for i := range agent.ov.Threads {
		if th := &agent.ov.Threads[i]; th.ID == "th_plan" {
			th.Comments[0].Body = termsafe.TextOf(body)
		}
	}
	for width := 10; width < w; width++ {
		for _, whole := range []bool{false, true} {
			agent.mdr.Render(t.Context(), body, width, agent.mdTheme(whole))
		}
	}

	about, _ := bodyModel(t, w, 200, "本文", aboutThread("th_place000001", review.PartBody, 1, 1, body))
	press(about, "c")
	theBody(t, about)

	file, _ := previewOf(t, body+"\n", readmodel.DiffFile{Path: "a.md", Status: "modified"})

	q, c := specFixture()
	f := c.specFiles["add-x/design.md"]
	f.Text = termsafe.TextOf(body)
	c.specFiles["add-x/design.md"] = f
	spec, _ := navModel(t, q)
	spec.width, spec.height = w, 200
	typ(spec, "enter", "4", "enter")

	peek := theirsModel(w, 200, body)
	peek.peeking = true

	out := map[string]*Model{
		"the PR's confirmation":  pub,
		"what to send":           send,
		"the input's preview":    input,
		"the agent's tab":        agent,
		"the title and body":     about,
		"a Markdown file":        file,
		"an openspec file":       spec,
		"the dashboard's":        peek,
		"a comment not sent yet": threadScreen(w, draft),
		"a line draft":           threadScreen(w, localDraftThread(agentDraft(body))),
		"a reply's draft":        threadScreen(w, replyThread(readmodel.ReplyDraft{AuthorKind: "user", State: "draft"}, body)),
		"a reply's proposal":     threadScreen(w, replyThread(readmodel.ReplyDraft{AuthorKind: "agent", State: "draft", Proposal: "waiting"}, body)),
		"a reply stacked":        threadScreen(w, replyThread(readmodel.ReplyDraft{AuthorKind: "user", State: "posted", OnPending: true}, body)),
		"a reply lost":           threadScreen(w, replyThread(readmodel.ReplyDraft{AuthorKind: "user", State: "posted", PendingGone: true}, body)),
		"a plan waiting":         threadScreen(w, planThread("th_place000001", planOf("waiting", 1, body))),
	}
	for _, m := range out {
		m.width, m.height = w, 200
		m.md.busy = false // (a key pressed above asked for the drawing, which was not run)
	}
	return out
}

func TestMDPlaces(t *testing.T) {
	t.Parallel()
	for _, w := range []int{120, 80} {
		for name, m := range placesHiding(t, w, placeBody) {
			if !drawMD(m) {
				t.Errorf("%s (%d): nothing drawn", name, w)
			}
			s := screenOf(m)
			url := strings.Contains(s, "docs.example.com/") || name == "the agent's summary" // (its first lines)
			if strings.Count(s, placeLine) != 1 || strings.Contains(s, "secret") || strings.Contains(s, "MIDDLE") || !url {
				t.Errorf("%s (%d): not hidden and told:\n%s", name, w, s)
			}
			checkWidth(t, m.render(), w)
			press(m, "m")
			if s := screenOf(m); strings.Contains(s, placeLine) || !strings.Contains(s, "secret") && name != "the agent's summary" {
				t.Errorf("%s (%d): m does not show it:\n%s", name, w, s)
			}
		}
		for name, m := range placesWhole(t, w, placeBody) {
			if !drawMD(m) && name != "the agent's tab" {
				t.Errorf("%s (%d): nothing drawn", name, w)
			}
			s := screenOf(m)
			if strings.Contains(s, "隠れたコメント") || !strings.Contains(s, "secret") || !strings.Contains(s, "MIDDLE") {
				t.Errorf("%s (%d): not all of it:\n%s", name, w, s)
			}
		}
	}
}

// A table that does not fit is raw with all of its text on the screens that draw it whole;
// where the comments are hidden, one with a comment or a link is.
func TestMDPlacesTableCut(t *testing.T) {
	t.Parallel()
	long := strings.Repeat("title ", 30)
	row := func(cell string, n int) string { return "|" + strings.Repeat(" "+cell+" |", n) + "\n" }
	for _, tt := range []struct {
		name, body, want string
		reading          bool
	}{
		{"a header and a comment", "| " + long + "<!-- secret --> | b |\n|---|---|\n| c | d |", "secret", true}, // (the comment may be folded)
		{"a header's link", "| [" + long + "](https://a.example/) | b |\n|---|---|\n| c | d |", "https://a.example/", true},
		{"30 columns", "|" + strings.Repeat(" h |", 29) + " LAST |\n" + row("---", 30) + row("c", 30), "LAST", false},
		{"cells of one or two columns", row("a", 40) + row("---", 40) + strings.TrimSpace(strings.Repeat("| 漢字 ", 39)) + " | 最後 |", "最後", false},
	} {
		for _, w := range []int{120, 80} {
			places := placesWhole(t, w, tt.body)
			if tt.reading {
				for name, m := range placesHiding(t, w, tt.body) {
					if name != "the agent's summary" { // (its first lines)
						places[name] = m
					}
				}
			}
			for name, m := range places {
				drawMD(m)
				if s := screenOf(m); !strings.Contains(s, tt.want) {
					t.Errorf("%s, %s (%d): no %q:\n%s", tt.name, name, w, tt.want, s)
				}
				checkWidth(t, m.render(), w)
			}
		}
	}
}

// Text the drawing leaves out is shown, raw, on the screens that draw all of a text (#315).
// Where the comments are hidden the body is drawn as it was. An image alone is drawn, with its
// URL, on both.
func TestMDPlacesDroppedText(t *testing.T) {
	t.Parallel()
	const head = "**見る**\n\n"
	for name, body := range map[string]string{
		"a link's title":     `[x](https://a.example/ "UNSEEN")`,
		"after the language": "```go UNSEEN\nx\n```",
		"a cell too many":    "| a | b |\n|---|---|\n| c | d | UNSEEN |",
		"a definition":       "[//]: # (UNSEEN)",
		"a link in an alt":   "![a [x](https://b.example/UNSEEN)](https://a.example/i)",
	} {
		for _, w := range []int{120, 80} {
			for place, m := range placesWhole(t, w, head+body) {
				drawMD(m)
				if s := screenOf(m); !strings.Contains(s, "UNSEEN") {
					t.Errorf("%s, %s (%d):\n%s", name, place, w, s)
				}
				checkWidth(t, m.render(), w)
			}
			for place, m := range placesHiding(t, w, head+body) {
				drawMD(m)
				if s := screenOf(m); strings.Contains(s, "UNSEEN") || strings.Contains(s, "**") {
					t.Errorf("%s, %s (%d): raw:\n%s", name, place, w, s)
				}
			}
		}
	}
	image := head + "![alt](https://a.example/i.png)"
	for _, places := range []map[string]*Model{placesWhole(t, 120, image), placesHiding(t, 120, image)} {
		for place, m := range places {
			drawMD(m)
			s := screenOf(m)
			if !strings.Contains(s, "[画像: alt]") && place != "the agent's summary" { // (its first lines)
				t.Errorf("an image, %s:\n%s", place, s)
			}
		}
	}
}

// In a file's preview a block is raw for its own text only, not for the definitions added to
// draw it, of which one has a title and one is not used (#315).
func TestPreviewDroppedText(t *testing.T) {
	t.Parallel()
	const src = "**one** `m[a]` [b]\n\n**two** [x](https://x.example/ \"UNSEEN\")\n\n[a]: https://a.example/\n[b]: https://b.example/ \"title\"\n"
	m, _ := previewOf(t, src, readmodel.DiffFile{Path: "a.md", Status: "modified"})
	drawMD(m)
	s := screenOf(m)
	for _, want := range []string{" one \u00a0m[a]\u00a0 b ⟨https://b.example/⟩", `**two** [x](https://x.example/ "UNSEEN")`, `[b]: https://b.example/ "title"`} {
		if !strings.Contains(s, want) {
			t.Errorf("no %q:\n%s", want, s)
		}
	}
}

// Text that looks like the line that tells is under the real one, whose count it does not
// change; the first lines, which a cut frame and the summary keep, have it; the line is cut
// to a narrow screen.
func TestMDPlacesForged(t *testing.T) {
	t.Parallel()
	const fake = "隠れたコメント 0 件。m で原文"
	for _, head := range []string{fake, "###### " + fake} {
		body := head + "\n\n<!-- secret -->\n\n<!-- secret 2 -->"
		for name, m := range placesHiding(t, 80, body) {
			drawMD(m)
			s := screenOf(m)
			told, forged := strings.Index(s, "隠れたコメント 2 件。m で原文"), strings.LastIndex(s, fake)
			if told < 0 || forged < told || strings.Contains(s, "secret") {
				t.Errorf("%s: told at %d, forged at %d:\n%s", name, told, forged, s)
			}
		}
	}
	long := strings.Repeat("- x\n", 40) + "\n<!-- secret -->"
	for name, m := range placesHiding(t, 40, long) {
		drawMD(m)
		if s := screenOf(m); !strings.Contains(s, placeLine) || strings.Contains(s, "secret") {
			t.Errorf("%s, long and narrow:\n%s", name, s)
		}
		checkWidth(t, m.render(), 40)
	}
	// Only a comment: the line alone.
	m := theirsModel(80, 40, "")
	m.mdr.Render(t.Context(), "<!-- secret -->", 58, m.mdTheme(false))
	if got := mdLines(m, "<!-- secret -->", "  ", 60, false); len(got) != 1 || ansi.Strip(got[0]) != "  "+placeLine {
		t.Errorf("only a comment: %q", got)
	}
}

// The same text in a frame hiding it and in one that does not, on one Model: the frames kept
// (boxCache) are not mixed, whichever was drawn first, nor over the screens.
func TestMDPlacesFramesApart(t *testing.T) {
	t.Parallel()
	const body = "x <!-- secret --> y"
	for _, reverse := range []bool{false, true} {
		m := threadScreen(100, lineSaid(body))
		block := func(whole bool) commentBlock {
			return commentBlock{src: body, keep: true, mdWhole: whole, body: func(indent string, width int) []string {
				return mdLinesOf(m, termsafe.Text(body), indent, width, m.raw, whole || !m.hides())
			}}
		}
		order := []bool{false, true, false, true}
		if reverse {
			slices.Reverse(order)
		}
		for _, whole := range order {
			for range 2 { // (asked for, then drawn and kept)
				m.framedBody(block(whole), 60)
				for _, j := range m.md.want {
					m.mdr.Render(t.Context(), j.body, j.width, m.mdTheme(j.whole))
				}
				m.md.want, m.md.wantSet = nil, nil
			}
			s := ansi.Strip(strings.Join(m.framedBody(block(whole), 60), "\n"))
			if strings.Contains(s, "secret") != whole || strings.Contains(s, placeLine) == whole {
				t.Errorf("reverse %v, whole %v:\n%s", reverse, whole, s)
			}
		}
		// The same comment on a screen that takes no m.
		m.peeking = true
		drawMD(m)
		if s := screenOf(m); !strings.Contains(s, "secret") {
			t.Errorf("on another screen:\n%s", s)
		}
	}
}

// A drawing that ends between a frame laid out raw and the end of framedBody: the raw lines
// are not kept as the drawn ones (#422), and a list being made still learns what was asked for.
func TestFramedBodyDrawnMeanwhile(t *testing.T) {
	t.Parallel()
	const body = "one\ntwo"
	m := threadScreen(100, lineSaid(body))
	b := commentBlock{src: body, keep: true, body: func(indent string, width int) []string {
		ls := mdLinesOf(m, termsafe.Text(body), indent, width, m.raw, !m.hides())
		m.mdr.Render(t.Context(), body, width, m.mdTheme(!m.hides()))
		return ls
	}}
	var asked []mdJob
	m.md.record = &asked
	first := ansi.Strip(strings.Join(m.framedBody(b, 60), "\n"))
	if strings.Contains(first, "one two") || len(asked) != 1 || m.md.record != &asked {
		t.Fatalf("not raw at first, or not asked for once (%d):\n%s", len(asked), first)
	}
	if s := ansi.Strip(strings.Join(m.framedBody(b, 60), "\n")); !strings.Contains(s, "one two") {
		t.Errorf("the raw lines were kept:\n%s", s)
	}
}

// The band of the references leaves the overview over it as it was.
func TestMDPlacesUnderBand(t *testing.T) {
	t.Parallel()
	m := theirsModel(100, 60, placeBody)
	drawMD(m)
	press(m, "R")
	if !refsOpen(m) {
		t.Fatalf("no band: %T", m.top())
	}
	if s := screenOf(m); !strings.Contains(s, placeLine) || strings.Contains(s, "secret") {
		t.Errorf("under the band:\n%s", s)
	}
}

// The dashboard's preview is a screen that takes no m.
func TestMDPlacesPeek(t *testing.T) {
	t.Parallel()
	c := NewCross(t.Context(), reposOpts())
	q, _ := fakeFixture()
	o := q.options()
	o.Poll, o.SyncPoll = -1, -1
	c.peekStart("api", o, nil)
	if c.peek.m == nil || !c.peek.m.peeking || c.peek.m.hides() {
		t.Error("the preview hides")
	}
}
