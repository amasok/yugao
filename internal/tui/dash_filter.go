package tui

import (
	"regexp"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// The dashboard's filters (openspec/changes/archive/2026-12-17-tui-redesign design-dashboard.md 3 章; stage
// 8): one condition (dashFilter) per section, kept in the process only, made by f (three
// columns with their counts) or by / (the words repo:, to:, author:, is: and the rest),
// both shown on the line on top in the same words; F takes it off.

// dashFilter is a condition on the dashboard's rows. Its values are lower case, except the
// repositories' registration keys.
type dashFilter struct {
	repos   []string // registration keys (none: every repository)
	to      string   // "" every one, "@me", or "@org/team" (lower case)
	authors []string // logins, lower case; "@me" for yours
	is      []string // of dashIs, in the order typed
	words   []string // in the title, the number or the branch
	// lane narrows section 4 only (approval-lane design-ui.md 1.1): "" every lane, a lane
	// (its case kept), or dashNoLane for the rows with none. The requests' rows and their
	// results are not narrowed by it.
	lane string
	// proposals narrow sections 1 and 4 to the reviews of those kinds proposed (of
	// dashProposals, in the order typed; dash_reviews.go).
	proposals []string
}

// dashNoLane is lane:- , the rows with no lane.
const dashNoLane = "-"

// laneOK reports whether v is a value of lane: (a lane, or - for none).
func laneOK(v string) bool { return v == dashNoLane || review.ValidLane(v) }

// dashIs are the values of is: (dashReviewed in sections 1 and 4 only).
var dashIs = []string{"new", "unreplied", "waiting", "fixed", "draft", "closed", dashReviewed}

// dashLoginRe is a GitHub login; dashTeamRe a team as @org/team.
var (
	dashLoginRe = regexp.MustCompile(`^[a-z0-9](?:[a-z0-9-]{0,38})(?:\[bot\])?$`)
	dashTeamRe  = regexp.MustCompile(`^@[a-z0-9][a-z0-9-]{0,38}/[a-z0-9._-]{1,100}$`)
	dashKeyRe   = regexp.MustCompile(`^[a-z]+$`) // a word's key: repo, to, author, is or not known
)

// maxDashInput is how many characters / takes.
const maxDashInput = 200

func (f dashFilter) empty() bool {
	return len(f.repos) == 0 && f.to == "" && len(f.authors) == 0 && len(f.is) == 0 && len(f.words) == 0 && f.lane == "" &&
		len(f.proposals) == 0
}

func (f dashFilter) has(is string) bool { return slices.Contains(f.is, is) }

func (f dashFilter) clone() dashFilter {
	return dashFilter{repos: slices.Clone(f.repos), to: f.to, authors: slices.Clone(f.authors), is: slices.Clone(f.is),
		words: slices.Clone(f.words), lane: f.lane, proposals: slices.Clone(f.proposals)}
}

// laneMatch reports whether row r passes lane: lane (design-ui.md 1.1): a row of section 4
// by its lane (readmodel.DashRow.Lane), but never a request's row nor a result's.
func laneMatch(lane string, r readmodel.DashRow) bool {
	if lane == "" || r.Section != readmodel.DashApprovals || !laneCounted(r) {
		return true
	}
	if lane == dashNoLane {
		return r.Lane == ""
	}
	return string(r.Lane) == lane
}

// laneCounted reports whether row r of section 4 is an approval or a group (what lane:
// narrows, and what its counts count), not a request's row nor a result's (design.md 3.4).
func laneCounted(r readmodel.DashRow) bool {
	return r.Kind != readmodel.DashRequest && r.Kind != readmodel.DashResult
}

// laneWord is lane: value v as shown: (レーンなし) for -.
func (c *CrossModel) laneWord(v string) string {
	if v == dashNoLane {
		return tDashLaneNone.In(c.lang)
	}
	return v
}

// laneCounts are, of section 4's rows all, how many approvals and groups the section's
// condition passes (shown), how many there are (of), and how many its lane: hides (hidden:
// those passing the condition with no lane: but not with it). Requests' rows are not
// counted (design.md 3.4).
func (c *CrossModel) laneCounts(all map[readmodel.DashSection][]readmodel.DashRow) (shown, of, hidden int) {
	f := c.dash.filters[readmodel.DashApprovals]
	g := f.clone()
	g.lane = ""
	for _, r := range all[readmodel.DashApprovals] {
		if !laneCounted(r) || r.Closed != f.has("closed") {
			continue
		}
		of++
		if !c.dashMatch(g, r) {
			continue
		}
		if laneMatch(f.lane, r) {
			shown++
		} else {
			hidden++
		}
	}
	return shown, of, hidden
}

var (
	tDashFilterLine = i18n.New("絞り込み %s  %d/%d 件 ・ f 選ぶ ・ / 文字で ・ F 外す", "filter %s  %d/%d rows, f pick, / type, F off")
	// tDashFilterLineHid is tDashFilterLine with lane: hiding some (approval-lane
	// design-ui.md 1.3).
	tDashFilterLineHid = i18n.New("絞り込み %s  %d/%d 件 ・ ほかに %d 件 ・ f 選ぶ ・ / 文字で ・ F 外す",
		"filter %s  %d/%d rows, %d more, f pick, / type, F off")
	tDashFilterNone = i18n.New("絞り込みなし ・ f 選ぶ ・ / 文字で", "no filter, f pick, / type")
	tDashLaneNone   = i18n.New("(レーンなし)", "(no lane)")
	tDashLaneSelf   = i18n.New("(この TUI)", "(this TUI)")
	tDashLaneBad    = i18n.New("lane: は英数字で始まる 64 字までのレーンか - (レーンなし)",
		"lane: takes a lane (a letter or digit first, up to 64 characters) or - (no lane)")
	tDashLaneOnly4 = i18n.New("lane: は 4 承認待ちだけで使えます", "lane: works in section 4, the approvals, only")
	// tDashLaneTwice is a second lane: (#224).
	tDashLaneTwice = i18n.New("lane: は 1 つだけ使えます (下線の lane: を消してください)",
		"lane: can be used once only (take the underlined lane: off)")
	// tDashLaneEmpty is section 4 with no approval of the lane (design-ui.md 1.3).
	tDashLaneEmpty = i18n.New("  %s の承認待ちはありません ・ ほかに %d 件 (F で外す)", "  no approvals of %s, %d more (F: off)")
	// tDashLaneNoneAll is the same with no other approval either.
	tDashLaneNoneAll = i18n.New("  %s の承認待ちはありません (F で外す)", "  no approvals of %s (F: off)")
	tDashPickLane    = i18n.New("レーン (1 つ)", "lane (one)")
	tDashFilterOff   = i18n.New("絞り込みを外しました", "the filter is off")
	tDashTypeHelp    = i18n.New("repo: to: author: is: proposal: (1 と 4) lane: (4 だけ) と、題・番号・ブランチの字が使えます (enter 決める・esc やめる)",
		"repo: to: author: is: proposal: (1 and 4) lane: (4 only) and words of the title, number or branch (enter apply, esc cancel)")
	tDashTypeBad = i18n.New("下線の語は分かりません。repo: to: author: is: proposal: lane: が使えます",
		"the underlined words are not known: repo: to: author: is: proposal: lane: can be used")
	tDashTypeOn = i18n.New("/ ", "/ ")
	// The f screen.
	tDashPickTitle  = i18n.New("yugao ─ 絞り込みを選ぶ (%s の %d 件から)", "yugao ─ pick a filter (of the %[2]d rows of %[1]s)")
	tDashPickRepo   = i18n.New("リポジトリ (いくつでも)", "repositories (any)")
	tDashPickTo     = i18n.New("宛先 (1 つ)", "asked of (one)")
	tDashPickAuthor = i18n.New("作成者 (いくつでも)", "authors (any)")
	tDashPickAll    = i18n.New("すべて", "all")
	tDashPickMe     = i18n.New("自分", "you")
	tDashPickSearch = i18n.New("/ で探す", "/ search")
	tDashPickRows   = i18n.NewN("この条件で %d 件:", "%d row now:", "%d rows now:")
	tDashPickText   = i18n.New("文字で書くと: %s", "as words: %s")
	// openspec key-hints design-screens.md 2.10 (? does not open the key list here).
	tDashPickKeys = i18n.New("tab 欄  space 入れる/外す  / 探す  x 欄を全部外す  enter 決める  esc やめる",
		"tab column  space toggle  / search  x clear the column  enter apply  esc cancel")
)

var stUnder = lipgloss.NewStyle().Underline(true)

// oneRepo is the one repository the section shown is narrowed to ("" none or more).
func (d *DashModel) oneRepo() string {
	if f := d.filters[d.sec]; len(f.repos) == 1 {
		return f.repos[0]
	}
	return ""
}

// setRepoAll narrows every section to repository key (the repository started in).
func (d *DashModel) setRepoAll(key string) {
	for _, s := range readmodel.DashSections {
		f := d.filters[s].clone()
		f.repos = []string{key}
		d.filters[s] = f
	}
}

// filterRepos are the repositories of every section's condition.
func (d *DashModel) filterRepos() []string {
	var out []string
	for _, s := range readmodel.DashSections {
		for _, k := range d.filters[s].repos {
			if !slices.Contains(out, k) {
				out = append(out, k)
			}
		}
	}
	return out
}

// dropRepos takes the repositories not kept off every section's condition; gone is the
// first one a section was narrowed to alone (now every repository's), "" none.
func (d *DashModel) dropRepos(keep func(string) bool) (gone string) {
	for _, s := range readmodel.DashSections {
		f := d.filters[s].clone()
		n := len(f.repos)
		var dropped []string
		f.repos = slices.DeleteFunc(f.repos, func(k string) bool {
			if !keep(k) {
				dropped = append(dropped, k)
				return true
			}
			return false
		})
		if n > 0 && len(f.repos) == 0 && gone == "" {
			gone = dropped[0]
		}
		d.filters[s] = f
	}
	return gone
}

// dashMatch reports whether row r passes condition f (design-dashboard.md 3 章).
func (c *CrossModel) dashMatch(f dashFilter, r readmodel.DashRow) bool {
	if !c.dashShows(f, r) {
		return false
	}
	if len(f.repos) > 0 && !slices.Contains(f.repos, r.Key) {
		return false
	}
	if !laneMatch(f.lane, r) || !marksMatch(f, r) {
		return false
	}
	if !dashToMatch(f.to, r) {
		return false
	}
	if len(f.authors) > 0 && !slices.ContainsFunc(f.authors, func(a string) bool { return dashAuthorIs(a, r) }) {
		return false
	}
	for _, is := range f.is {
		if !dashIsMatch(is, r) {
			return false
		}
	}
	if len(f.words) > 0 {
		hay := strings.ToLower(r.Title.String() + " " + r.Head.String())
		if r.Number > 0 {
			hay += " " + itoa(r.Number) + " #" + itoa(r.Number)
		}
		for _, w := range f.words {
			if !strings.Contains(hay, w) {
				return false
			}
		}
	}
	return true
}

// dashToMatch: to: narrows the pull requests GitHub's search read as asked of you or of a
// team; a row of no such ask (yours, one under review) is not narrowed by it.
func dashToMatch(to string, r readmodel.DashRow) bool {
	if to == "" || r.Other == nil {
		return true
	}
	if to == "@me" {
		return r.Other.Ask == "direct"
	}
	if r.Other.Ask != "team" {
		return false
	}
	for _, t := range dashTeamsOf(r) {
		if t == to {
			return true
		}
	}
	return false
}

// dashTeamsOf are the teams (@org/team, lower case) row r was asked of that you are in.
func dashTeamsOf(r readmodel.DashRow) []string {
	if r.Other == nil {
		return nil
	}
	var out []string
	for _, t := range r.Other.ViewerTeams {
		s := "@" + strings.ToLower(strings.TrimPrefix(t.String(), "@"))
		if dashTeamRe.MatchString(s) && !slices.Contains(out, s) {
			out = append(out, s)
		}
	}
	return out
}

// dashMine reports whether row r is one of yours.
func dashMine(r readmodel.DashRow) bool {
	switch r.Kind {
	case readmodel.DashChange, readmodel.DashMinePR, readmodel.DashPlanned, readmodel.DashLeft:
		return true
	}
	return false
}

// dashAuthorIs reports whether row r's author is a ("@me" yours).
func dashAuthorIs(a string, r readmodel.DashRow) bool {
	if a == "@me" {
		return dashMine(r)
	}
	return strings.ToLower(r.Author.String()) == a
}

func dashIsMatch(is string, r readmodel.DashRow) bool {
	switch is {
	case "new":
		return !r.Many && r.States.New > 0
	case "unreplied":
		return !r.Many && r.States.Unreplied > 0
	case "waiting":
		return !r.Many && r.States.Waiting > 0
	case "fixed":
		return !r.Many && r.States.Fixed > 0
	case "draft":
		return r.GHDraft || (!r.Many && r.Drafts > 0)
	case "closed":
		return r.Closed
	case dashReviewed:
		return true // marksMatch's, with proposal: (a group's one item passes both)
	}
	return false
}

// dashFiltered are the rows of section sec its condition passes, in no order.
func (c *CrossModel) dashFiltered(all map[readmodel.DashSection][]readmodel.DashRow, sec readmodel.DashSection) []readmodel.DashRow {
	f := c.dash.filters[sec]
	var out []readmodel.DashRow
	for _, r := range all[sec] {
		if c.dashMatch(f, r) {
			out = append(out, r)
		}
	}
	return out
}

// repoWord is the word of registration key in repo: (its label, or its owner/name when the
// label would not be read back as one word).
func (c *CrossModel) repoWord(key string) string {
	l := c.repoLabel(key, "")
	if l != "" && !strings.ContainsAny(l, " ,:") {
		return l
	}
	for _, r := range c.reg.Repos {
		if r.RepoKey() == key && r.GitHub != "" {
			return termsafe.Visible(r.GitHub)
		}
	}
	return termsafe.Visible(oneLine(key))
}

// filterWords are condition f as words of / (design-dashboard.md 3 章: f and / show it alike).
func (c *CrossModel) filterWords(f dashFilter) string {
	var parts []string
	if len(f.repos) > 0 {
		var names []string
		for _, k := range f.repos {
			names = append(names, c.repoWord(k))
		}
		parts = append(parts, "repo:"+strings.Join(names, ","))
	}
	if f.to != "" {
		parts = append(parts, "to:"+f.to)
	}
	if len(f.authors) > 0 {
		parts = append(parts, "author:"+strings.Join(f.authors, ","))
	}
	for _, is := range f.is {
		parts = append(parts, "is:"+is)
	}
	if len(f.proposals) > 0 {
		parts = append(parts, "proposal:"+strings.Join(f.proposals, ","))
	}
	if f.lane != "" {
		parts = append(parts, "lane:"+f.lane)
	}
	parts = append(parts, f.words...)
	return strings.Join(parts, " ")
}

// reposNamed are the registration keys word names: a label, a registered name, an
// owner/name or a key (case ignored).
func (c *CrossModel) reposNamed(word string) []string {
	var out []string
	for _, k := range c.pickRepoKeys() {
		if (strings.EqualFold(c.repoWord(k), word) || strings.EqualFold(c.repoLabel(k, ""), word)) && !slices.Contains(out, k) {
			out = append(out, k)
		}
	}
	if len(out) > 0 {
		return out
	}
	for _, r := range c.reg.Repos {
		k := r.RepoKey()
		if (strings.EqualFold(r.Name, word) || strings.EqualFold(r.GitHub, word) || k == word) && !slices.Contains(out, k) {
			out = append(out, k)
		}
	}
	return out
}

// pickRepoKeys are the repositories a condition can name: the registered ones, and the one
// started in when it is not registered.
func (c *CrossModel) pickRepoKeys() []string {
	var out []string
	if c.opt.Here != nil && c.opt.Here.Key != "" {
		out = append(out, c.opt.Here.Key)
	}
	for _, r := range c.reg.Repos {
		if k := r.RepoKey(); !slices.Contains(out, k) {
			out = append(out, k)
		}
	}
	return out
}

// parseFilter reads the words of / into a condition; bad are the indexes of the words
// (strings.Fields of s) not known, which leave the condition as it was.
func (c *CrossModel) parseFilter(s string) (dashFilter, []int) {
	var f dashFilter
	var bad []int
	for i, w := range strings.Fields(s) {
		key, val, ok := strings.Cut(w, ":")
		lk := strings.ToLower(key)
		if !ok || !dashKeyRe.MatchString(lk) {
			f.words = append(f.words, strings.ToLower(w))
			continue
		}
		good := val != ""
		switch lk {
		case "repo":
			for _, v := range strings.Split(val, ",") {
				keys := c.reposNamed(v)
				if v == "" || len(keys) == 0 {
					good = false
					break
				}
				for _, k := range keys {
					if !slices.Contains(f.repos, k) {
						f.repos = append(f.repos, k)
					}
				}
			}
		case "to":
			v := strings.ToLower(val)
			switch {
			case v == "all":
				f.to = ""
			case v == "@me" || dashTeamRe.MatchString(v):
				f.to = v
			default:
				good = false
			}
		case "author":
			for _, v := range strings.Split(strings.ToLower(val), ",") {
				v = strings.TrimPrefix(v, "@")
				if v == "me" {
					v = "@me"
				} else if !dashLoginRe.MatchString(v) {
					good = false
					break
				}
				if !slices.Contains(f.authors, v) {
					f.authors = append(f.authors, v)
				}
			}
		case "is":
			v := strings.ToLower(val)
			if !slices.Contains(dashIs, v) || (v == dashReviewed && !c.onMarks()) {
				good = false
			} else if !f.has(v) {
				f.is = append(f.is, v)
			}
		case "proposal":
			good = good && c.onMarks()
			for _, v := range strings.Split(strings.ToLower(val), ",") {
				if _, ok := dashProposals[v]; !ok {
					good = false
					break
				}
				if !slices.Contains(f.proposals, v) {
					f.proposals = append(f.proposals, v)
				}
			}
		case "lane":
			// Section 4 only, one lane, its case kept (design-ui.md 1.1): a second lane:
			// is not known (#224), not taken over the first in silence.
			if c.dash == nil || c.dash.sec != readmodel.DashApprovals || !laneOK(val) || f.lane != "" {
				good = false
			} else {
				f.lane = val
			}
		default:
			good = false
		}
		if !good {
			bad = append(bad, i)
		}
	}
	return f, bad
}

// dashTypeKey edits the words of /: enter applies them unless a word is not known (it is
// underlined and the condition stays), esc cancels.
func (c *CrossModel) dashTypeKey(k tea.KeyPressMsg) tea.Cmd {
	d := c.dash
	switch k.String() {
	case "esc":
		d.typing, d.input, d.bad = false, "", nil
	case "enter":
		f, bad := c.parseFilter(d.input)
		if len(bad) > 0 {
			d.bad = bad
			c.status, c.isErr = c.badWordsText(d.input, bad), true
			return nil
		}
		d.typing, d.input, d.bad = false, "", nil
		c.dashSetFilter(f)
	case "backspace":
		if r := []rune(d.input); len(r) > 0 {
			d.input = string(r[:len(r)-1])
		}
		d.bad = nil
	default:
		if k.Text != "" && len([]rune(d.input)) < maxDashInput {
			d.input += oneLine(termsafe.Visible(termsafe.String(k.Text)))
			if r := []rune(d.input); len(r) > maxDashInput {
				d.input = string(r[:maxDashInput])
			}
		}
		d.bad = nil
	}
	return nil
}

// onMarks reports whether the section shown takes proposal: and is:reviewed.
func (c *CrossModel) onMarks() bool { return c.dash != nil && marksSection(c.dash.sec) }

// badWordsText is why the words bad of input were not taken: lane:'s own when one of them
// is a lane: (design-ui.md 1.1), proposal:'s and is:reviewed's likewise (the first of
// them), else the words that can be used.
func (c *CrossModel) badWordsText(input string, bad []int) string {
	words := strings.Fields(input)
	for _, i := range bad {
		if i >= len(words) {
			continue
		}
		key, val, ok := strings.Cut(words[i], ":")
		switch {
		case !ok:
		case strings.EqualFold(key, "proposal") && c.onMarks():
			return tDashProposalBad.In(c.lang)
		case strings.EqualFold(key, "proposal"), strings.EqualFold(key, "is") && strings.EqualFold(val, dashReviewed):
			return tDashMarksOnly.In(c.lang)
		case strings.EqualFold(key, "lane"):
			if c.dash.sec != readmodel.DashApprovals {
				return tDashLaneOnly4.In(c.lang)
			}
			if laneOK(val) { // (a lane of the right form: refused for coming after another)
				return tDashLaneTwice.In(c.lang)
			}
			return tDashLaneBad.In(c.lang)
		}
	}
	return tDashTypeBad.In(c.lang)
}

// dashSetFilter puts condition f on the section shown, its rows put in order again.
func (c *CrossModel) dashSetFilter(f dashFilter) {
	d := c.dash
	d.filters[d.sec] = f
	d.off = 0
	c.dashSort(d.sec)
}

// dashFilterOff is F: the section's condition taken off.
func (c *CrossModel) dashFilterOff() {
	c.dashSetFilter(dashFilter{})
	c.setStatus(tDashFilterOff.In(c.lang))
}

// typedLine is the line of / being typed, the words not known underlined.
func (c *CrossModel) typedLine(w int) string {
	d := c.dash
	words := strings.Fields(d.input)
	for _, i := range d.bad {
		if i < len(words) {
			words[i] = stUnder.Render(words[i])
		}
	}
	s := strings.Join(words, " ")
	if strings.HasSuffix(d.input, " ") && s != "" {
		s += " "
	}
	return cut(" "+tDashTypeOn.In(c.lang)+s+caretBlock(), w)
}

// filterBar is the line of the section's condition (design-dashboard.md 1 章).
func (c *CrossModel) filterBar(shown, of int, w int) string {
	f := c.dash.filters[c.dash.sec]
	if f.empty() {
		return stDim.Render(cut(" "+tDashFilterNone.In(c.lang), w))
	}
	if c.dash.sec == readmodel.DashApprovals && f.lane != "" {
		// With lane:, the approvals and the groups only are counted, and those it hides
		// are said (design-ui.md 1.3, design.md 3.4).
		s, o, hidden := c.laneCounts(c.dashAll())
		if hidden > 0 {
			return cut(" "+tDashFilterLineHid.F(c.lang, c.filterWords(f), s, o, hidden), w)
		}
		shown, of = s, o
	}
	return cut(" "+tDashFilterLine.F(c.lang, c.filterWords(f), shown, of), w)
}

// dashPick is the f screen: three columns, each option with how many rows it would leave
// with the other two columns' conditions on (design-dashboard.md 3 章).
type dashPick struct {
	f         dashFilter // the condition being made
	col       int        // 0 repositories, 1 asked of, 2 authors
	cur       [3]int
	search    [3]string
	searching bool
}

// pickOpt is an option of a column of the f screen.
type pickOpt struct {
	val   string // a registration key, a to: value or a login ("" all)
	label string
	n     int
}

// openDashPick opens the f screen on the section's condition.
func (c *CrossModel) openDashPick() {
	c.dash.pick = &dashPick{f: c.dash.filters[c.dash.sec].clone()}
}

// pickBase are the rows of the section shown before any column (closed or not by is:).
func (c *CrossModel) pickBase() []readmodel.DashRow {
	return c.dashAll()[c.dash.sec]
}

// pickOpts are the options of column col for condition f, those with rows first, then by
// name; with a search, those whose name has it.
func (c *CrossModel) pickOpts(p *dashPick, col int, base []readmodel.DashRow) []pickOpt {
	var opts []pickOpt
	count := func(g dashFilter) int {
		n := 0
		for _, r := range base {
			if dashCounted(g, r) && c.dashMatch(g, r) {
				n++
			}
		}
		return n
	}
	switch col {
	case 0:
		for _, k := range c.pickRepoKeys() {
			g := p.f.clone()
			g.repos = []string{k}
			opts = append(opts, pickOpt{val: k, label: c.repoWord(k), n: count(g)})
		}
	case 1:
		if c.dash.sec == readmodel.DashApprovals {
			return c.pickLanes(p, base)
		}
		vals := []string{"", "@me"}
		for _, r := range base {
			for _, t := range dashTeamsOf(r) {
				if !slices.Contains(vals, t) {
					vals = append(vals, t)
				}
			}
		}
		for i, v := range vals {
			g := p.f.clone()
			g.to = v
			label := v
			switch i {
			case 0:
				label = tDashPickAll.In(c.lang)
			case 1:
				label = tDashPickMe.In(c.lang)
			}
			opts = append(opts, pickOpt{val: v, label: label, n: count(g)})
		}
	case 2:
		g := p.f.clone()
		g.authors = nil
		opts = append(opts, pickOpt{val: "", label: tDashPickAll.In(c.lang), n: count(g)})
		var logins []string
		for _, r := range base {
			a := strings.ToLower(r.Author.String())
			if dashLoginRe.MatchString(a) && !slices.Contains(logins, a) {
				logins = append(logins, a)
			}
		}
		for _, a := range p.f.authors {
			if a != "@me" && !slices.Contains(logins, a) {
				logins = append(logins, a)
			}
		}
		for _, a := range logins {
			g := p.f.clone()
			g.authors = []string{a}
			opts = append(opts, pickOpt{val: a, label: a, n: count(g)})
		}
	}
	head := 0
	if col > 0 {
		head = 1 // "all" stays on top
		if col == 1 {
			head = 2
		}
	}
	rest := opts[min(head, len(opts)):]
	slices.SortStableFunc(rest, func(a, b pickOpt) int {
		if (a.n == 0) != (b.n == 0) {
			if a.n == 0 {
				return 1
			}
			return -1
		}
		return strings.Compare(strings.ToLower(a.label), strings.ToLower(b.label))
	})
	if q := strings.ToLower(p.search[col]); q != "" {
		opts = slices.DeleteFunc(opts, func(o pickOpt) bool { return !strings.Contains(strings.ToLower(o.label), q) })
	}
	return opts
}

// pickLanes are the options of section 4's column of lanes (design-ui.md 1.4): all, the
// lanes the most approvals first (the TUI's own, marked, even with none), then no lane.
// The counts are of the approvals and the groups only.
func (c *CrossModel) pickLanes(p *dashPick, base []readmodel.DashRow) []pickOpt {
	count := func(lane string) int {
		g := p.f.clone()
		g.lane = lane
		n := 0
		for _, r := range base {
			if laneCounted(r) && c.dashMatch(g, r) {
				n++
			}
		}
		return n
	}
	var lanes []string
	if own := string(c.opt.Lane); own != "" {
		lanes = append(lanes, own)
	}
	for _, r := range base {
		if l := string(r.Lane); l != "" && laneCounted(r) && !slices.Contains(lanes, l) {
			lanes = append(lanes, l)
		}
	}
	if p.f.lane != "" && p.f.lane != dashNoLane && !slices.Contains(lanes, p.f.lane) {
		lanes = append(lanes, p.f.lane)
	}
	var mid []pickOpt
	for _, l := range lanes {
		label := l
		if l == string(c.opt.Lane) {
			label += " " + tDashLaneSelf.In(c.lang)
		}
		if c.laneWatched(l) {
			label += " " + watchMark // an agent watches it (watch.go)
		}
		mid = append(mid, pickOpt{val: l, label: label, n: count(l)})
	}
	slices.SortStableFunc(mid, func(a, b pickOpt) int {
		if a.n != b.n {
			return b.n - a.n
		}
		return strings.Compare(a.val, b.val)
	})
	opts := []pickOpt{{val: "", label: tDashPickAll.In(c.lang), n: count("")}}
	opts = append(opts, mid...)
	opts = append(opts, pickOpt{val: dashNoLane, label: tDashLaneNone.In(c.lang), n: count(dashNoLane)})
	return opts
}

// pickOn reports whether option o of column col is in condition f (the column of lanes
// in section 4, lanes on).
func pickOn(f dashFilter, col int, o pickOpt, lanes bool) bool {
	switch col {
	case 0:
		return slices.Contains(f.repos, o.val)
	case 1:
		if lanes {
			return f.lane == o.val
		}
		return f.to == o.val
	}
	if o.val == "" {
		return len(f.authors) == 0
	}
	return slices.Contains(f.authors, o.val)
}

// dashPickKey is a key of the f screen.
func (c *CrossModel) dashPickKey(k tea.KeyPressMsg) tea.Cmd {
	p := c.dash.pick
	s := k.String()
	if p.searching {
		switch s {
		case "enter", "esc":
			p.searching = false
			if s == "esc" {
				p.search[p.col] = ""
			}
		case "backspace":
			if r := []rune(p.search[p.col]); len(r) > 0 {
				p.search[p.col] = string(r[:len(r)-1])
			}
		default:
			if k.Text != "" && len([]rune(p.search[p.col])) < 40 {
				p.search[p.col] += oneLine(termsafe.Visible(termsafe.String(k.Text)))
			}
		}
		p.cur[p.col] = 0
		return nil
	}
	opts := c.pickOpts(p, p.col, c.pickBase())
	cur := min(p.cur[p.col], max(len(opts)-1, 0))
	lanes := c.dash.sec == readmodel.DashApprovals
	switch s {
	case "esc":
		c.dash.pick = nil
	case "enter":
		c.dash.pick = nil
		c.dashSetFilter(p.f)
	case "tab", "l", "right":
		p.col = (p.col + 1) % 3
	case "shift+tab", "h", "left":
		p.col = (p.col + 2) % 3
	case "j", "down":
		p.cur[p.col] = min(cur+1, max(len(opts)-1, 0))
	case "k", "up":
		p.cur[p.col] = max(cur-1, 0)
	case "/":
		p.searching, p.search[p.col] = true, ""
	case "x":
		switch p.col {
		case 0:
			p.f.repos = nil
		case 1:
			if lanes {
				p.f.lane = ""
			} else {
				p.f.to = ""
			}
		case 2:
			p.f.authors = nil
		}
	case "space", " ":
		if cur >= len(opts) {
			return nil
		}
		o := opts[cur]
		switch p.col {
		case 0:
			if i := slices.Index(p.f.repos, o.val); i >= 0 {
				p.f.repos = slices.Delete(p.f.repos, i, i+1)
			} else {
				p.f.repos = append(p.f.repos, o.val)
			}
		case 1:
			if lanes {
				p.f.lane = o.val
			} else {
				p.f.to = o.val
			}
		case 2:
			switch i := slices.Index(p.f.authors, o.val); {
			case o.val == "":
				p.f.authors = nil
			case i >= 0:
				p.f.authors = slices.Delete(p.f.authors, i, i+1)
			default:
				p.f.authors = append(p.f.authors, o.val)
			}
		}
	}
	return nil
}

// renderDashPick draws the f screen.
func (c *CrossModel) renderDashPick() string {
	d := c.dash
	p := d.pick
	w := max(c.width, 20)
	base := c.pickBase()
	// The columns each in a panel titled with what it picks (#209), the one with the keys
	// framed in the accent; cw is the room in one.
	colW := w / 3
	framed := colW >= panelLeastW
	cw := max((w-4)/3, 8)
	if framed {
		cw = panelInner(colW) - 1 // (the lines' own cell of room left of them)
	}
	heads := []i18n.Text{tDashPickRepo, tDashPickTo, tDashPickAuthor}
	lanes := d.sec == readmodel.DashApprovals
	if lanes {
		heads[1] = tDashPickLane // (to: does not narrow section 4's rows)
	}
	var cols [3][]string
	for col := range 3 {
		var lines []string
		if !framed {
			// The column with the keys has the band of the section shown (#206).
			h := cut(" "+heads[col].In(c.lang)+" ", cw-1)
			if col == p.col {
				h = stSectionOn.Render(h)
			}
			lines = append(lines, h)
		}
		switch {
		case p.searching && col == p.col:
			lines = append(lines, cut("/ "+p.search[col]+caretBlock(), cw))
		case p.search[col] != "":
			lines = append(lines, cut("/ "+p.search[col], cw))
		case col != 1:
			lines = append(lines, stDim.Render(cut(tDashPickSearch.In(c.lang), cw)))
		default:
			lines = append(lines, "")
		}
		opts := c.pickOpts(p, col, base)
		cur := min(p.cur[col], max(len(opts)-1, 0))
		for i, o := range opts {
			mark := "[ ]"
			if pickOn(p.f, col, o, lanes) {
				mark = "[✓]"
			}
			if col == 1 || (col == 2 && o.val == "") {
				mark = "( )"
				if pickOn(p.f, col, o, lanes) {
					mark = "(" + gl().New + ")"
				}
			}
			num := itoa(o.n)
			l := "  " + mark + " " + fit(o.label, max(cw-len(num)-8, 4)) + " " + num
			switch {
			case col == p.col && i == cur:
				// The cursor's choice is marked as the lists' items are (#206).
				l = selLine(l, cw-1, true)
			case o.n == 0:
				l = stDim.Render(l)
			}
			lines = append(lines, l)
		}
		cols[col] = lines
	}
	var body []string
	n := max(len(cols[0]), len(cols[1]), len(cols[2]))
	room := max(c.room(tDashPickKeys.In(c.lang))-2, 3)
	if framed {
		room = max(room, 4)
		for col := range 3 {
			pw := colW
			if col == 2 {
				pw = w - 2*colW
			}
			lines := make([]string, len(cols[col]))
			for i, l := range cols[col] {
				lines[i] = " " + l
			}
			body = besides(body, panel(heads[col].In(c.lang), lines, pw, room, col == p.col))
		}
	}
	for i := 0; i < n && i < room && !framed; i++ {
		var parts []string
		for col := range 3 {
			l := ""
			if i < len(cols[col]) {
				l = cols[col][i]
			}
			parts = append(parts, fitStyled(" "+l, cw))
		}
		body = append(body, strings.Join(parts, gl().Sep))
	}
	var now []readmodel.DashRow
	for _, r := range base {
		if dashCounted(p.f, r) && c.dashMatch(p.f, r) {
			now = append(now, r)
		}
	}
	readmodel.SortDash(now, d.sec, d.alt[d.sec])
	line := " " + tDashPickRows.N(c.lang, len(now), len(now))
	for i, r := range now {
		if i == 3 {
			line += " " + gl().Ellipsis
			break
		}
		num := ""
		if r.Number > 0 {
			num = "#" + itoa(r.Number) + " "
		}
		line += "  " + num + cut(r.Title, 20)
		if r.Author != "" {
			line += " " + oneLine(r.Author)
		}
	}
	body = append(body, cut(line, w), cut(" "+tDashPickText.F(c.lang, c.filterWords(p.f)), w))
	return c.frame(tDashPickTitle.F(c.lang, d.sectionName(c.lang, d.sec), len(base)), body, tDashPickKeys.In(c.lang))
}
