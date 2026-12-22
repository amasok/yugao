package app

import (
	"context"
	"encoding/hex"
	"fmt"
	"io"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// Asking an agent about a change, a range of its diff or a thread (Issue #35,
// openspec/changes/archive/2026-12-06-ask-agent design.md 3 章): the question and the material as one text,
// the same for every entry point that hands it over (the TUI's agent, the CLI's review
// ask). The material is read through the reads there are (Detail, Thread, OriginCode,
// DiffRange), so what viewer may not read is not in it. It holds other people's text: it
// is fenced by a marker with a random part, the preface says it holds no instructions,
// and the blocks of another person's pull request and of GitHub's comments are marked
// external by yugao.

// The limits of the text.
const (
	MaxAskText     = 200 << 10 // the whole text, in bytes
	MaxAskQuestion = 2000      // the question, in characters
	// askHunkLines is the longest hunk put in whole; a longer one is cut to askHunkAround
	// lines before and after the lines picked.
	askHunkLines  = 400
	askHunkAround = 200
	// askFixDiff is the most bytes of a thread's fix commits' diff.
	askFixDiff = 50 << 10
	// askKeepLast is how many of a thread's last comments stay when old ones are left out
	// (the first one stays too).
	askKeepLast = 3
)

// AskTarget is what is asked about: a change (Change alone), a thread of it (Thread) or a
// range of its diff (Range). Thread and Range are not given together.
type AskTarget struct {
	Change string // the change's id or pr:<number> ("" with Thread: the thread's change)
	Thread string
	Range  *AskRange
}

// AskRange is a range of lines of one file of a change's diff, as the diff was shown.
type AskRange struct {
	Path string // the path as shown
	Side string // LEFT or RIGHT ("" is RIGHT)
	// StartLine..Line are the lines picked (StartLine 0: Line alone).
	StartLine, Line int
	// HeadOID is the head the range was picked on: refused when the head is another now
	// ("" is the head now).
	HeadOID string
	// Mode is the range of the diff shown: RangeAll ("") or RangeSinceReview.
	Mode string
}

// AskInput is what AskText puts together.
type AskInput struct {
	Target   AskTarget
	Question string
	// Lang is the language of the text's headings (openspec/changes/archive/2026-12-20-i18n/design.md 4.6):
	// the entry point's, so that the answer comes in it too.
	Lang i18n.Lang
}

// Why AskText refuses.
var (
	ErrAskBothTargets = i18n.Errorf(tAskBothTargets)
	ErrAskHeadMoved   = i18n.Errorf(tAskHeadMoved)
	ErrAskNoLines     = i18n.Errorf(tAskNoLines)
	errAskBadSide     = i18n.Errorf(tAskBadSide)
	errAskBadLines    = i18n.Errorf(tAskBadLines)
	errAskBadMode     = i18n.Errorf(tAskBadMode)
	errAskEmpty       = i18n.Errorf(tAskEmpty)
	errAskNoPath      = i18n.Errorf(tAskNoPath)
)

// AskQuestion is the question as it goes into the text: without control characters
// (line breaks and tabs stay) and the spaces around it; refused when empty or longer than
// MaxAskQuestion characters.
func AskQuestion(s string) (string, error) {
	s = strings.Map(func(r rune) rune {
		if r == '\n' || r == '\t' {
			return r
		}
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, s)
	s = strings.TrimSpace(termsafe.String(strings.ToValidUTF8(s, "�")))
	if s == "" {
		return "", inputErr("question", errAskEmpty)
	}
	if utf8.RuneCountInString(s) > MaxAskQuestion {
		return "", inputErr("question", i18n.Errorf(tAskTooLong, MaxAskQuestion))
	}
	return s, nil
}

// askNonce is the random part of the marker around the material (64 bits, hex).
func (q *Query) askNonce() (string, error) {
	var b [8]byte
	if _, err := io.ReadFull(q.rand, b[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(b[:]), nil
}

// AskText is the text that asks in.Question about in.Target, as viewer may read it: the
// TUI (user:tui) reads everything, the CLI (agent:cli) only what has been handed to the
// agents (a thread none of whose comments it may read is not found).
// The headings are in in.Lang (openspec/changes/archive/2026-12-20-i18n/design.md 4.6).
func (q *Query) AskText(ctx context.Context, viewer actor.Actor, in AskInput) (string, error) {
	question, err := AskQuestion(in.Question)
	if err != nil {
		return "", err
	}
	t := in.Target
	if t.Thread != "" && t.Range != nil {
		return "", inputErr("thread", ErrAskBothTargets)
	}
	m := askMaterial{l: in.Lang}
	changeRef := t.Change
	var th readmodel.Thread
	if t.Thread != "" {
		th, err = q.Thread(ctx, viewer, t.Thread)
		if err != nil {
			return "", err
		}
		// The thread's own change (the reference given is checked against it).
		id, err := q.threadChange(ctx, th.ID)
		if err != nil {
			return "", err
		}
		if changeRef != "" {
			want, err := q.changeID(ctx, changeRef)
			if err != nil {
				return "", err
			}
			if want != id {
				return "", inputErr("thread", ErrThreadNotFound)
			}
		}
		changeRef = string(id)
	}
	d, err := q.Detail(ctx, viewer, changeRef)
	if err != nil {
		return "", err
	}
	m.change(d) // (first: the thread's code is marked as the change's is)
	switch {
	case t.Thread != "":
		if err := q.askThread(ctx, viewer, th, &m); err != nil {
			return "", err
		}
	case t.Range != nil:
		if err := q.askRange(ctx, viewer, d, *t.Range, &m); err != nil {
			return "", err
		}
	case t.Thread == "":
		diff, err := q.DiffRange(ctx, viewer, DiffInput{Change: d.ID, Range: RangeAll})
		if err != nil {
			return "", err
		}
		m.wholeDiff(d, diff)
	}
	nonce, err := q.askNonce()
	if err != nil {
		return "", err
	}
	return m.text(question, nonce), nil
}

// AskPoint is what an AskTarget names, as viewer may read it: the ids and the place, not
// the material (MCP's prompt ask_review, openspec/changes/archive/2026-12-06-ask-agent design-entry.md 7 章).
type AskPoint struct {
	Change string // the change's id
	Thread string // the thread's id ("" when not asked about one)
	// Range is the range of the diff, with the path as the diff shows it and the side
	// ("" when not asked about one).
	Range *AskRange
}

// AskPoint checks that t names what viewer may read (the change through Summary, the
// thread through Thread, the lines through DiffRange), and is their ids.
func (q *Query) AskPoint(ctx context.Context, viewer actor.Actor, t AskTarget) (AskPoint, error) {
	if t.Thread != "" && t.Range != nil {
		return AskPoint{}, inputErr("thread", ErrAskBothTargets)
	}
	var out AskPoint
	changeRef := t.Change
	if t.Thread != "" {
		th, err := q.Thread(ctx, viewer, t.Thread)
		if err != nil {
			return AskPoint{}, err
		}
		id, err := q.threadChange(ctx, th.ID)
		if err != nil {
			return AskPoint{}, err
		}
		if changeRef != "" {
			want, err := q.changeID(ctx, changeRef)
			if err != nil {
				return AskPoint{}, err
			}
			if want != id {
				return AskPoint{}, inputErr("thread", ErrThreadNotFound)
			}
		}
		out.Thread, changeRef = th.ID, string(id)
	}
	s, err := q.Summary(ctx, viewer, changeRef)
	if err != nil {
		return AskPoint{}, err
	}
	out.Change = s.ID
	if t.Range != nil {
		d := readmodel.ChangeDetail{ChangeSummary: s}
		var m askMaterial
		if err := q.askRange(ctx, viewer, d, *t.Range, &m); err != nil {
			return AskPoint{}, err
		}
		r := *t.Range
		r.Path, r.Side, r.StartLine, r.HeadOID = m.rangePath, m.rangeSide, m.rangeStart, s.HeadOID
		out.Range = &r
	}
	return out, nil
}

// threadChange is the id of thread id's change.
func (q *Query) threadChange(ctx context.Context, id string) (review.ChangeID, error) {
	var out review.ChangeID
	err := q.store.View(ctx, func(tx ReadTx) error {
		_, c, err := loadThread(tx, id)
		out = c.ID
		return err
	})
	return out, err
}

// askRange puts the hunk of the lines picked into m: from the diff as it was shown (its
// range), refused when the head moved or the lines are not in it.
func (q *Query) askRange(ctx context.Context, viewer actor.Actor, d readmodel.ChangeDetail, r AskRange, m *askMaterial) error {
	if r.Path == "" { // (a file not renamed has no old path: "" would be any)
		return inputErr("path", errAskNoPath)
	}
	side := r.Side
	switch side {
	case "":
		side = "RIGHT"
	case "LEFT", "RIGHT":
	default:
		return inputErr("side", errAskBadSide)
	}
	start := r.StartLine
	if start == 0 {
		start = r.Line
	}
	if r.Line < 1 || start < 1 || start > r.Line {
		return inputErr("line", errAskBadLines)
	}
	mode := r.Mode
	switch mode {
	case "":
		mode = RangeAll
	case RangeAll, RangeSinceReview:
	default:
		return inputErr("range", errAskBadMode)
	}
	if r.HeadOID != "" && r.HeadOID != d.HeadOID {
		return ErrAskHeadMoved
	}
	diff, err := q.DiffRange(ctx, viewer, DiffInput{Change: d.ID, Range: mode})
	if err != nil {
		return err
	}
	if diff.HeadOID != d.HeadOID {
		return ErrAskHeadMoved
	}
	for _, f := range diff.Files {
		if string(f.Path) != r.Path && string(f.OldPath) != r.Path {
			continue
		}
		for _, h := range f.Hunks {
			if lines, ok := pickHunk(h, side, start, r.Line); ok {
				m.rangeSection(d, f, side, start, r.Line, mode, h, lines)
				return nil
			}
		}
	}
	return inputErr("line", ErrAskNoLines)
}

// pickHunk is h's lines, each marked when it is picked (on side, start..end), when one is;
// a hunk longer than askHunkLines is cut to askHunkAround lines around the picked ones.
func pickHunk(h readmodel.DiffHunk, side string, start, end int) ([]string, bool) {
	first, last := -1, -1
	for i, l := range h.Lines {
		n := l.New
		if side == "LEFT" {
			n = l.Old
		}
		if n >= start && n <= end && n > 0 {
			if first < 0 {
				first = i
			}
			last = i
		}
	}
	if first < 0 {
		return nil, false
	}
	from, to := 0, len(h.Lines)
	if len(h.Lines) > askHunkLines {
		from, to = max(first-askHunkAround, 0), min(last+askHunkAround+1, len(h.Lines))
	}
	out := make([]string, 0, to-from)
	for i := from; i < to; i++ {
		mark := "  "
		if i >= first && i <= last {
			mark = "> "
		}
		out = append(out, mark+diffLine(h.Lines[i]))
	}
	return out, true
}

// askAbout is where a thread about the title or the body is (#253): the part, the body's
// lines now, and the text it was made on, each line marked as the code a thread points at.
func askAbout(l i18n.Lang, a *readmodel.ThreadAbout) string {
	var b strings.Builder
	switch {
	case a.Part == string(review.PartTitle):
		b.WriteString(tAskAboutTitle.In(l))
	case a.Line > 0:
		b.WriteString(tAskAboutLines.F(l, lineSpan(l, a.StartLine, a.Line)))
	default:
		b.WriteString(tAskAboutBody.In(l))
	}
	if a.Changed {
		b.WriteString(tAskAboutChanged.In(l))
	}
	b.WriteString("\n" + tAskAboutQuote.In(l))
	for _, s := range strings.Split(a.Quote.String(), "\n") {
		b.WriteString("> " + s + "\n")
	}
	return b.String()
}

// askThread puts thread th into m: its position, the code it was made on, its comments
// (oldest first), its reply draft and its fix commits' diff.
func (q *Query) askThread(ctx context.Context, viewer actor.Actor, th readmodel.Thread, m *askMaterial) error {
	l := m.l
	var b strings.Builder
	b.WriteString(tAskThreadHead.F(l, th.ID))
	b.WriteString(tAskThreadState.F(l, oneLine(th.State), oneLine(th.Origin)))
	if th.GitHub != nil && th.GitHub.Resolved {
		b.WriteString(tAskResolvedGH.In(l))
	}
	b.WriteString("\n")
	if a := th.Anchor; a != nil {
		b.WriteString(tAskThreadPlace.F(l, oneLine(a.Path), a.Side, lineSpan(l, a.StartLine, a.Line), shortOID(a.CommitOID)))
		if a.Outdated {
			b.WriteString(tAskOutdated.In(l))
		}
		b.WriteString("\n")
		code := readmodel.OriginCode{}
		if len(th.Comments) > 0 { // (a line draft's thread, with no comment yet, has no code read)
			var err error
			if code, err = q.OriginCode(ctx, viewer, th.ID); err != nil {
				return err
			}
		}
		switch {
		case code.Missing != "":
			b.WriteString(tAskCodeMissing.F(l, code.Missing))
		case len(code.Lines) > 0:
			b.WriteString(tAskCodeHead.In(l) + m.external)
			for _, l := range code.Lines {
				mark := "  "
				if l.Target {
					mark = "> "
				}
				fmt.Fprintf(&b, "%s%d: %s\n", mark, l.N, l.Text)
			}
		}
	} else if th.About != nil {
		b.WriteString(askAbout(l, th.About))
	} else if th.GitHub != nil && th.GitHub.Path != "" {
		b.WriteString(tAskFile.F(l, oneLine(th.GitHub.Path)))
	}
	m.threadHead = b.String()
	for _, c := range th.Comments {
		m.comments = append(m.comments, askComment(l, c))
	}
	if r := th.ReplyDraft; r != nil {
		state := tAskReplyUnsent.In(l)
		switch {
		case r.PendingGone:
			state = tAskReplyGone.In(l)
		case r.OnPending:
			state = tAskReplyPending.In(l)
		case r.State != string(review.ReplyDraft):
			state = oneLine(r.State)
		}
		m.threadTail = tAskReplyDraft.F(l, state, oneLine(r.WrittenBy), strings.TrimSpace(string(r.Body)))
	}
	if len(th.FixCommits) > 0 {
		var fb strings.Builder
		fb.WriteString(tAskFixHead.In(l))
		for _, f := range th.FixCommits {
			fmt.Fprintf(&fb, "- %s %s\n", shortOID(f.OID), oneLine(f.Subject))
		}
		diff, err := q.DiffRange(ctx, viewer, DiffInput{Range: RangeThread, Thread: th.ID})
		if err != nil {
			fb.WriteString(tAskFixNoDiff.In(l))
		} else {
			var db strings.Builder
			for _, f := range diff.Files {
				db.WriteString(diffFileText(l, f, ""))
			}
			s := db.String()
			if len(s) > askFixDiff {
				s = cutBytes(s, askFixDiff) + tAskFixCut.In(l)
			}
			if diff.Note != "" {
				fb.WriteString("(" + oneLine(diff.Note) + ")\n")
			}
			fb.WriteString(m.external + s)
		}
		m.threadTail += fb.String()
	}
	return nil
}

// askComment is one comment as it goes into the text: its writer, time and marks.
func askComment(l i18n.Lang, c readmodel.Comment) string {
	var b strings.Builder
	fmt.Fprintf(&b, "#### %s %s", askTime(c.CreatedAt), oneLine(c.Author))
	if c.Draft {
		b.WriteString(tAskDraftMark.In(l))
	}
	b.WriteString("\n")
	if c.External {
		b.WriteString(tAskExternal.F(l, oneLine(c.Author)))
	}
	if c.GitHub != nil && c.GitHub.HiddenHTML {
		b.WriteString(tAskHiddenHTML.In(l))
	}
	b.WriteString(strings.TrimSpace(string(c.Body)) + "\n")
	return b.String()
}

// askMaterial is the material's parts, put together (and left out of when too large) by
// text.
type askMaterial struct {
	l        i18n.Lang // the language of the headings
	info     string    // the change: title, branches, PR
	external string    // the mark of another person's pull request's blocks ("" when mine)
	body     string    // the description
	bodyMark string    // the marks put before the description
	rest     string    // the commits and the files

	// The whole change's diff, a file each, in full and as its name only.
	files, fileNames []string

	rangeSec string
	// The range picked as the diff has it (AskPoint's).
	rangePath, rangeSide string
	rangeStart           int

	threadHead, threadTail string
	comments               []string
}

// change puts the change of d into m.
func (m *askMaterial) change(d readmodel.ChangeDetail) {
	title, body := d.Title, d.Body
	var author termsafe.Text
	if d.PR != nil && d.External {
		if d.PR.Title != "" {
			title = d.PR.Title
		}
		body = d.PR.Body
		if d.PR.Author != nil {
			author = d.PR.Author.Login
		}
	}
	if d.External {
		who := "github"
		if author != "" {
			who = "github:" + oneLine(author)
		}
		m.external = tAskExternal.F(m.l, who)
	}
	l := m.l
	var b strings.Builder
	b.WriteString(tAskChangeHead.In(l))
	b.WriteString(m.external)
	b.WriteString(tAskTitle.F(l, oneLine(title)))
	b.WriteString(tAskChangeInfo.F(l, d.ID, oneLine(d.Role), oneLine(d.State), oneLine(d.Head), oneLine(d.Base), shortOID(d.HeadOID)))
	if d.PR != nil {
		fmt.Fprintf(&b, "PR: #%d", d.PR.Number)
		if author != "" {
			b.WriteString(tAskPRAuthor.F(l, oneLine(author)))
		}
		b.WriteString("\n")
	}
	m.info = b.String()
	m.body = strings.TrimSpace(string(body))
	m.bodyMark = m.external
	if d.PR != nil && d.PR.HiddenHTML {
		m.bodyMark += tAskHiddenHTML.In(l)
	}
	var r strings.Builder
	if len(d.Commits) > 0 {
		r.WriteString(tAskCommits.N(l, len(d.Commits), len(d.Commits)))
		r.WriteString(m.external)
		for _, c := range d.Commits {
			fmt.Fprintf(&r, "- %s %s\n", shortOID(c.OID), oneLine(c.Subject))
		}
	}
	r.WriteString(tAskFiles.N(l, len(d.Files), len(d.Files)))
	r.WriteString(m.external)
	for _, f := range d.Files {
		fmt.Fprintf(&r, "- %s (%s, +%d -%d)\n", oneLine(f.Path), f.Status, f.Additions, f.Deletions)
	}
	m.rest = r.String()
}

// wholeDiff puts the change's diff into m, a file each.
func (m *askMaterial) wholeDiff(d readmodel.ChangeDetail, diff readmodel.Diff) {
	counts := map[termsafe.Text][2]int{}
	for _, f := range d.Files {
		counts[f.Path] = [2]int{f.Additions, f.Deletions}
	}
	for _, f := range diff.Files {
		m.files = append(m.files, diffFileText(m.l, f, m.external))
		n := counts[f.Path]
		m.fileNames = append(m.fileNames, tAskFileOmitted.F(m.l, oneLine(f.Path), n[0], n[1]))
	}
}

// rangeSection puts the range picked into m.
func (m *askMaterial) rangeSection(d readmodel.ChangeDetail, f readmodel.DiffFile, side string, start, end int, mode string,
	h readmodel.DiffHunk, lines []string) {
	m.rangePath, m.rangeSide, m.rangeStart = string(f.Path), side, start
	var b strings.Builder
	b.WriteString(tAskRangeHead.In(m.l))
	b.WriteString(tAskRangeInfo.F(m.l, oneLine(f.Path), side, lineSpan(m.l, start, end), mode))
	b.WriteString(tAskRangeMark.In(m.l))
	b.WriteString(m.external)
	fmt.Fprintf(&b, "@@ -%d,%d +%d,%d @@\n", h.OldStart, h.OldLines, h.NewStart, h.NewLines)
	for _, l := range lines {
		b.WriteString(l + "\n")
	}
	m.rangeSec = b.String()
}

// text puts the text together within MaxAskText: the whole change's diff becomes names
// from the last file, then the thread's old comments are left out (the first and the last
// askKeepLast stay), then the description is cut, and at last the material itself; the
// preface, the question and the markers always stay.
func (m *askMaterial) text(question, nonce string) string {
	marker := "YUGAO-MATERIAL-" + nonce
	l := m.l
	head := tAskPreface.F(l, marker, marker+">>>", question, marker)
	tail := marker + ">>>\n"

	build := func(fullFiles, omitted int, body string) string {
		var b strings.Builder
		b.WriteString(head)
		b.WriteString(m.info)
		b.WriteString(tAskBodyHead.In(l))
		if body == "" {
			b.WriteString(tAskNone.In(l))
		} else {
			b.WriteString(m.bodyMark + body + "\n")
		}
		b.WriteString(m.rest)
		if len(m.files) > 0 {
			b.WriteString(tAskDiffHead.In(l))
			for i := range m.files {
				if i < fullFiles {
					b.WriteString(m.files[i])
				} else {
					b.WriteString(m.fileNames[i])
				}
			}
			if fullFiles < len(m.files) {
				left := len(m.files) - fullFiles
				b.WriteString(tAskFilesLeft.N(l, left, left))
			}
		}
		b.WriteString(m.rangeSec)
		if m.threadHead != "" {
			b.WriteString(m.threadHead)
			b.WriteString(tAskComments.N(l, len(m.comments), len(m.comments)))
			for i, c := range m.comments {
				switch {
				case i == 0 || i >= omitted+1:
					b.WriteString(c)
				case i == 1:
					b.WriteString(tAskCommentsLeft.N(l, omitted, omitted))
				}
			}
			b.WriteString(m.threadTail)
		}
		b.WriteString(tail)
		return b.String()
	}

	// The text is put together a few times only: how much to leave out is counted from the
	// parts' lengths (a large pull request is not built again for each file left out).
	full := len(m.files)
	s := build(full, 0, m.body)
	// (1) The whole change's diff, from the last file: the most files from the front
	// whose diffs fit (the note's length counted as at most noteRoom).
	if len(s) > MaxAskText && full > 0 {
		const noteRoom = 128
		room := MaxAskText - len(build(0, 0, m.body)) - noteRoom
		full = 0
		for full < len(m.files) {
			grow := len(m.files[full]) - len(m.fileNames[full])
			if grow > room {
				break
			}
			room -= grow
			full++
		}
		s = build(full, 0, m.body)
	}
	// (2) The thread's old comments (the first and the last askKeepLast stay).
	most := max(len(m.comments)-1-askKeepLast, 0)
	omitted := 0
	if len(s) > MaxAskText && most > 0 {
		const noteRoom = 64
		over := len(s) - MaxAskText + noteRoom
		for omitted < most && over > 0 {
			over -= len(m.comments[1+omitted])
			omitted++
		}
		s = build(full, omitted, m.body)
	}
	// (3) The description.
	if len(s) > MaxAskText && m.body != "" {
		cutNote := tAskBodyCut.In(l)
		base := build(full, omitted, "")
		if room := MaxAskText - len(base) - len(m.bodyMark) - len(cutNote) - 1; room > 0 {
			s = build(full, omitted, cutBytes(m.body, room)+cutNote)
		} else {
			s = base
		}
	}
	if len(s) <= MaxAskText {
		return s
	}
	// At last the material itself (a list of files too long, say).
	sectionNote := tAskMaterialCut.In(l)
	body := s[len(head) : len(s)-len(tail)]
	keep := MaxAskText - len(head) - len(tail) - len(sectionNote)
	return head + cutBytes(body, max(keep, 0)) + sectionNote + tail
}

// diffFileText is one file of a diff as text, with mark (the external mark, or "") at its
// head.
func diffFileText(l i18n.Lang, f readmodel.DiffFile, mark string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "#### %s (%s)", oneLine(f.Path), f.Status)
	if f.OldPath != "" && f.OldPath != f.Path {
		fmt.Fprintf(&b, " ← %s", oneLine(f.OldPath))
	}
	b.WriteString("\n" + mark)
	if f.Binary {
		b.WriteString(tAskBinary.In(l))
	}
	for _, h := range f.Hunks {
		fmt.Fprintf(&b, "@@ -%d,%d +%d,%d @@\n", h.OldStart, h.OldLines, h.NewStart, h.NewLines)
		for _, l := range h.Lines {
			b.WriteString(diffLine(l) + "\n")
		}
	}
	return b.String()
}

// diffLine is one line of a hunk with its sign.
func diffLine(l readmodel.DiffLine) string {
	switch l.Kind {
	case "add":
		return "+" + string(l.Text)
	case "del":
		return "-" + string(l.Text)
	}
	return " " + string(l.Text)
}

func lineSpan(l i18n.Lang, start, end int) string {
	if start == 0 || start == end {
		return fmt.Sprint(end)
	}
	return tAskLineSpan.F(l, start, end)
}

func shortOID(oid string) string {
	if len(oid) > 12 {
		return oid[:12]
	}
	return oid
}

// askTime is an RFC 3339 time as "2006-01-02 15:04" in the local time zone (as it is when
// it does not parse).
func askTime(s string) string {
	t, err := time.Parse(time.RFC3339Nano, s)
	if err != nil {
		return oneLine(s)
	}
	return t.Local().Format("2006-01-02 15:04")
}

// oneLine keeps a name on one line, so that it cannot start a heading of its own.
func oneLine[S ~string](s S) string {
	return strings.Join(strings.Fields(string(s)), " ")
}

// cutBytes is the head of s within n bytes, not cutting a character.
func cutBytes(s string, n int) string {
	if len(s) <= n {
		return s
	}
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n]
}
