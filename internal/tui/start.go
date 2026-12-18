package tui

import (
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// `yugao tui <where>` and `--approvals` (openspec/changes/archive/2026-12-17-external-tools design-tui.md 1
// 章): the dashboard opens as always, and once its first reading is done what was pointed
// at is opened on it as its row's enter would, once.

// StartAt is what `yugao tui` was pointed at (cmd/yugao's parseTUITarget checked its form).
// The zero value is nothing: the dashboard as always.
type StartAt struct {
	// Approvals: section 4 is chosen (--approvals). The other fields are then empty.
	Approvals bool
	// Scope is the registration's owner/name ("": the repository the TUI started in).
	Scope string
	// Change is the change named (its id or its branch), or "" for a pull request.
	Change string
	// Number is the pull request's number (0 for a change).
	Number int
	// Typed is what was typed, as it was: shown (made safe and cut) when it is not found.
	Typed string
}

// pointed reports whether s points at a change or a pull request.
func (s StartAt) pointed() bool { return s.Change != "" || s.Number > 0 }

// startTypedMax is how many characters of what was typed a refusal shows.
const startTypedMax = 80

var (
	tStartNoChange = i18n.New("%s という変更がありません (%s)", "there is no change %s (%s)")
	tStartNotReg   = i18n.New("%s は登録していません (R でリポジトリの管理)", "%s is not registered (R: the repositories)")
	tStartNoPR     = i18n.New("%s が見つかりません (登録したリポジトリの、開いた PR と yugao にある変更だけを開けます)",
		"%s was not found (only the open pull requests of the registered repositories and yugao's changes open)")
	tStartGHWait = i18n.New("GitHub の読みの上限です。読めたら行から開いてください",
		"GitHub's reading limit was reached: open it from its row once it is read")
	tStartGHErr = i18n.New("GitHub を読めませんでした。読めたら行から開いてください",
		"GitHub could not be read: open it from its row once it is read")
	tStartRepoState = i18n.New("%s を開けません: %s", "%s cannot be opened: %s")
	tStartNotRead   = i18n.New("%s はダッシュボードの読んだ変更にありません (%s。R のリポジトリの管理の一覧から開いてください)",
		"%s is not among the changes the dashboard read (%s): open it from the list of R, the repositories")
)

var (
	tStartApprovalsAndTarget = i18n.New("--approvals と開く先は一緒に使えません", "--approvals cannot be used with a place to open")
	tStartBadTarget          = i18n.New("開く先の形が違います: %s (<変更>・<owner/name>:<変更>・<owner/name>#<番号>)",
		"the place to open is not of a known form: %s (<change>, <owner/name>:<change>, <owner/name>#<number>)")
	tStartOutside = i18n.New("リポジトリの外では acme/api:<変更> の形で指してください",
		"outside a repository, point at a change as acme/api:<change>")
)

// The refusals of `yugao tui <where>`'s forms (cmd/yugao's parseTUITarget): exit code 2,
// before the TUI opens (design-tui.md 1.1).
var (
	ErrStartWithApprovals = i18n.Errorf(tStartApprovalsAndTarget)
	ErrStartOutside       = i18n.Errorf(tStartOutside)
)

// StartFormError refuses typed as a place to open: shown safe, on one line and cut.
func StartFormError(typed string) error { return i18n.Errorf(tStartBadTarget, startTyped(typed)) }

// startTyped is what was typed, safe and on one line, cut to startTypedMax characters.
func startTyped(s string) string { return termsafe.Clip(s, startTypedMax) }

// startDue opens what the TUI was pointed at once the dashboard's first reading is done
// (settled; a pull request not in a store waits for GitHub's list too). It is dropped when
// the dashboard is left before.
func (c *CrossModel) startDue() tea.Cmd {
	s := c.start
	if s == nil {
		return nil
	}
	if c.inner != nil || c.opening != "" || c.waitIn != nil || c.page != pageDash || c.dash == nil {
		// Left for another screen meanwhile: the user chose.
		c.start = nil
		if c.inner == nil {
			c.notesIn = false // (the view's line was seen)
		}
		return nil
	}
	if !c.settled() {
		return nil
	}
	cmd, done := c.resolveStart(*s)
	if done {
		c.start = nil
		if c.notesIn && c.inner == nil && c.opening == "" && c.waitIn == nil && c.isErr {
			// Not gone into (why is on the line below): the notes of [keys] after it, on
			// this line, not on a screen gone into later.
			c.status, c.notesIn = withStartNotes(c.lang, c.status, c.opt.StartNotes), false
		}
	}
	return cmd
}

// startKey is the registration's key of the repository s points at ("" when it is not
// registered).
func (c *CrossModel) startKey(s StartAt) string {
	if s.Scope == "" {
		switch {
		case c.opt.Here != nil:
			return c.opt.Here.Key
		case c.opt.StartRepo != "":
			return c.opt.StartRepo
		}
		return ""
	}
	for _, r := range c.reg.Repos {
		if r.GitHub != "" && strings.EqualFold(r.GitHub, s.Scope) {
			return r.RepoKey()
		}
	}
	if c.opt.Here != nil {
		// The repository started in, read by its temporary entry while it is not registered.
		if cr, ok := c.repos[c.opt.Here.Key]; ok && cr.GitHub != "" && strings.EqualFold(cr.GitHub, s.Scope) {
			return c.opt.Here.Key
		}
	}
	return ""
}

// resolveStart opens what s points at on the dashboard (design-tui.md 1.2), or says on the
// line below why it cannot (1.3). done is false while a pull request not in a store waits
// for GitHub's list to be read.
func (c *CrossModel) resolveStart(s StartAt) (cmd tea.Cmd, done bool) {
	if !s.pointed() {
		return nil, true
	}
	typed := startTyped(s.Typed)
	key := c.startKey(s)
	if key == "" {
		what := s.Scope
		if what == "" {
			what = s.Typed
		}
		c.setErrText(tStartNotReg.F(c.lang, startTyped(what)))
		return nil, true
	}
	all := c.dashAll()
	var cands []readmodel.DashRow
	for _, sec := range readmodel.DashSections {
		for _, r := range all[sec] {
			if r.Key == key && startMatches(r, s) {
				cands = append(cands, r)
			}
		}
	}
	// A change of the store first (one opened, then the newest), then GitHub's list.
	slices.SortStableFunc(cands, func(a, b readmodel.DashRow) int {
		if a.Imported() != b.Imported() {
			if a.Imported() {
				return -1
			}
			return 1
		}
		if a.Closed != b.Closed {
			if !a.Closed {
				return -1
			}
			return 1
		}
		return b.Updated.Compare(a.Updated)
	})
	if len(cands) > 0 && (cands[0].Imported() || c.othersRead()) {
		return c.startOpen(cands[0]), true
	}
	cr, read := c.repos[key]
	stateBad := read && !c.isHere(key) && cr.Status != readmodel.CrossOK
	if s.Number == 0 {
		if stateBad {
			c.setErrText(tStartRepoState.F(c.lang, oneLine(c.repoLabel(key, "")), cr.Reason.String()))
			return nil, true
		}
		if read && (cr.More > 0 || len(cr.Closed) >= review.MaxCrossClosed) {
			// The dashboard read part of the store only: it may be beyond what was read.
			c.setErrText(tStartNotRead.F(c.lang, startTyped(s.Change), oneLine(c.repoLabel(key, ""))))
			return nil, true
		}
		c.setErrText(tStartNoChange.F(c.lang, startTyped(s.Change), oneLine(c.repoLabel(key, ""))))
		return nil, true
	}
	switch {
	case !c.othersRead() && !c.othWait && c.othErr == "":
		return nil, false // GitHub's list not read yet: waited for
	case len(cands) > 0:
		return c.startOpen(cands[0]), true
	case stateBad:
		c.setErrText(tStartRepoState.F(c.lang, oneLine(c.repoLabel(key, "")), cr.Reason.String()))
	case c.others == nil && c.othWait:
		c.setErrText(tStartGHWait.In(c.lang))
	case c.others == nil:
		c.setErrText(tStartGHErr.In(c.lang))
	default:
		c.setErrText(tStartNoPR.F(c.lang, typed))
	}
	return nil, true
}

// othersRead reports whether GitHub's list was read.
func (c *CrossModel) othersRead() bool { return c.others != nil }

// startMatches reports whether the dashboard's row r is what s points at: a change by its
// id or its branch, a pull request by its number.
func startMatches(r readmodel.DashRow, s StartAt) bool {
	switch r.Kind {
	case readmodel.DashOther, readmodel.DashTheirs, readmodel.DashChange, readmodel.DashMinePR:
	default:
		return false
	}
	if s.Number > 0 {
		return r.Number == s.Number
	}
	return r.Imported() && (r.ChangeID == s.Change || r.Head.String() == s.Change)
}

// startOpen opens row r as its enter would, the dashboard's place left on it first: its
// section, the cursor on it (the section's first row when a filter hides it), so that
// coming back (esc, H) is there.
func (c *CrossModel) startOpen(r readmodel.DashRow) tea.Cmd {
	d := c.dash
	if d.sec != r.Section {
		c.dashTo(r.Section)
	}
	d.live = false
	d.sel[d.sec] = r.ID()
	return c.dashEnter(r)
}

// setErrText shows s, a text made safe, as an error on the line below.
func (c *CrossModel) setErrText(s string) { c.status, c.isErr = s, true }
