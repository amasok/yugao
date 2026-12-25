package tui

import (
	"strings"

	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
)

// The keys of the list of what to send (send.go) and of a row's contents (send_item.go),
// openspec/changes/send-all design-entry.md 4 章.

// toSendPlace is what the list's keys' line depends on.
type toSendPlace struct {
	sending bool // the last approval is on its way
	away    bool // GitHub cannot be reached
	rows    bool // there is something to send
	unread  bool // something of it was not read
	stop    bool // the cursor's row can be given up
	stack   bool // the replies go to the pending review
	narrow  bool
	merge   bool // nothing to send, and the pull request is open
}

func (p toSendPlace) open() bool { return !p.sending && !p.away && p.rows }

// (The words of y have where its counts go: toSendYes fills them.)
var toSendKeys = keyTable[toSendPlace]{name: tToSendKeysName, col: 12, lines: [][]keyRow[toSendPlace]{
	{
		{keys: "y", does: tToSendDoesYes, foot: []footKey[toSendPlace]{
			{10, tToSendKeyYes, func(p toSendPlace) bool { return p.open() && !p.stack && !p.narrow }},
			{11, tToSendKeyYesShort, func(p toSendPlace) bool { return p.open() && !p.stack && p.narrow }},
			{12, tToSendKeyYesStack, func(p toSendPlace) bool { return p.open() && p.stack }},
		}},
	},
	{
		{keys: "space", does: tToSendDoesPick, foot: []footKey[toSendPlace]{
			{20, tToSendKeyPick, func(p toSendPlace) bool { return p.open() && !p.narrow }},
			{21, tToSendKeyPickIn, func(p toSendPlace) bool { return p.open() && p.narrow }},
		}},
		{keys: "n", does: tToSendDoesNext, foot: []footKey[toSendPlace]{
			{40, tToSendKeyNext, func(p toSendPlace) bool { return p.open() && p.unread && !p.narrow }},
			{41, tToSendKeyNextTiny, func(p toSendPlace) bool { return p.open() && p.unread && p.narrow }},
		}},
	},
	{
		{keys: "enter", does: tToSendDoesOpen, foot: []footKey[toSendPlace]{
			{50, tToSendKeyOpen, func(p toSendPlace) bool { return p.open() && !p.narrow }},
			{51, tToSendKeyOpenTiny, func(p toSendPlace) bool { return p.open() && p.narrow }},
		}},
	},
	{
		{keys: "e", does: tToSendDoesEdit},
	},
	{
		{keys: "x", does: tToSendDoesStop, foot: []footKey[toSendPlace]{
			{31, tToSendKeyStop, func(p toSendPlace) bool { return p.stop && !p.sending }},
		}},
	},
	{
		{keys: "+", does: tToSendDoesAllIn},
		{keys: "-", does: tToSendDoesAllOut},
	},
	{
		{keys: "t", does: tToSendDoesResolve},
		{keys: "p", does: tToSendDoesWay, foot: []footKey[toSendPlace]{
			{30, tToSendKeyWay, func(p toSendPlace) bool { return p.open() && p.stack && !p.stop }},
		}},
	},
	{
		{keys: "a", does: tToSendDoesAdd},
		{keys: "d", does: tToSendDoesWhole},
	},
	{
		{keys: "c", does: tToSendDoesThreads},
		{keys: "M", does: tToSendDoesMerge, foot: []footKey[toSendPlace]{
			{55, tToSendKeyMerge, func(p toSendPlace) bool { return p.merge }},
		}},
	},
	{
		{keys: "m", does: tToSendDoesDraw},
		{keys: "ctrl+r", does: tToSendDoesReread},
	},
	{
		{keys: "j/k", does: tToSendDoesMove},
		{keys: "ctrl+d/ctrl+u", does: tToSendDoesScroll},
		{keys: "esc", does: tToSendDoesBack, foot: []footKey[toSendPlace]{
			{60, tToSendKeyBack, func(p toSendPlace) bool { return !p.sending }},
			{61, tToSendKeyClose, func(p toSendPlace) bool { return p.sending }},
		}},
	},
}}

// toSendYes puts in the keys' line how many y sends, and how many of them are queued.
func toSendYes(keys string, n, stacked int) string {
	return strings.NewReplacer("%[1]d", itoa(n), "%[2]d", itoa(stacked)).Replace(keys)
}

// toSendItemPlace is what the keys' line of a row's contents depends on.
type toSendItemPlace struct {
	end    bool // shown to the end: space puts it in
	text   bool // a text, which can be edited and discarded
	push   bool
	narrow bool
}

var toSendItemKeys = keyTable[toSendItemPlace]{name: tToSendItemKeysName, col: 12, lines: [][]keyRow[toSendItemPlace]{
	{
		{keys: "space", does: tToSendItemDoesPick, foot: []footKey[toSendItemPlace]{
			{10, tToSendKeyMore, func(p toSendItemPlace) bool { return !p.end }},
			{11, tToSendKeyInNext, func(p toSendItemPlace) bool { return p.end }},
		}},
	},
	{
		{keys: "e", does: tToSendDoesEdit, foot: []footKey[toSendItemPlace]{
			{20, tToSendKeyEdit, func(p toSendItemPlace) bool { return p.text }},
		}},
	},
	{
		{keys: "x", does: tToSendItemDoesDrop, foot: []footKey[toSendItemPlace]{
			{30, tToSendKeyDrop, func(p toSendItemPlace) bool { return p.text && !p.narrow }},
			{31, tToSendKeyDropTiny, func(p toSendItemPlace) bool { return p.text && p.narrow }},
		}},
	},
	{
		{keys: "c", does: tToSendItemDoesC, foot: []footKey[toSendItemPlace]{
			{40, tToSendKeyComment, func(p toSendItemPlace) bool { return p.push }},
		}},
	},
	{
		{keys: "n", does: tToSendItemDoesN, foot: []footKey[toSendItemPlace]{
			{50, tToSendKeyFile, func(p toSendItemPlace) bool { return p.push }},
		}},
	},
	{
		{keys: "enter", does: tToSendItemDoesEnter},
	},
	{
		{keys: "d", does: tToSendDoesWhole},
		{keys: "m", does: tToSendDoesDraw},
	},
	{
		{keys: "j/k", does: tToSendItemDoesLines},
		{keys: "ctrl+r", does: tToSendDoesReread},
		{keys: "esc", does: tToSendItemDoesList, foot: []footKey[toSendItemPlace]{
			{60, tToSendKeyList, func(p toSendItemPlace) bool { return !p.narrow }},
			{61, tToSendKeyListTiny, func(p toSendItemPlace) bool { return p.narrow }},
		}},
	},
}}

func (v *sendView) place(m *Model) toSendPlace {
	n := v.list.Count()
	r := v.row()
	return toSendPlace{sending: v.list.Sending.Active, away: v.list.Offline != nil, rows: len(v.shown()) > 0, unread: n.Unseen > 0,
		stop: r != nil && r.Op != nil, stack: v.stacks(), narrow: max(m.width, 20) < navWide,
		merge: len(v.shown()) == 0 && !v.list.Sending.Active && v.list.Offline == nil}
}

func (v *sendView) keys(m *Model) string {
	if v.add != nil {
		return tAddNameKeys.In(m.lang)
	}
	return toSendYes(toSendKeys.foot(m.lang, v.place(m)), v.picked(), v.stacked())
}

func (*sendView) help(m *Model) []string {
	return append(toSendKeys.help(m.lang), toSendItemKeys.help(m.lang)...)
}

func (iv *sendItemView) keys(m *Model) string {
	r := iv.s.row()
	if r == nil {
		return hintJoin(m.lang, tToSendKeyList)
	}
	return toSendItemKeys.foot(m.lang, toSendItemPlace{end: iv.s.done(m, r), text: r.Kind == readmodel.SendRowEdit || r.Kind == readmodel.SendRowArtifact || rowReply(*r),
		push: r.Kind == readmodel.SendRowPush, narrow: max(m.width, 20) < navWide})
}

func (*sendItemView) help(m *Model) []string {
	return append(toSendItemKeys.help(m.lang), toSendKeys.help(m.lang)...)
}

// (tab went between the list and the text on the screen before this one: moved_keys.go.)
var tToSendMovedTab = i18n.New("tab はもうありません。enter で中身を開き、右の欄は ctrl+d・ctrl+u で送ります", "tab is gone: enter opens the contents, ctrl+d and ctrl+u scroll the right side")
