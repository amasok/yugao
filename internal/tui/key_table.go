package tui

import (
	"cmp"
	"slices"
	"strings"

	"github.com/amasok/yugao/internal/i18n"
)

// keyTable is a screen's keys, said once (#351): its part of the key list (?), its keys'
// line at the foot and the keys' page (scripts/helpkeys, which reads the table's source)
// are made of it. The switch of the screen's key function is apart; TestKeyTables holds the
// two together. P is the screen's place: what the foot's conditions are told by.
//
// To move a screen: its table and texts in a file of its own (agent_keys.go), help and keys
// from it, its row in keyTables (key_table_test.go) in place of the one in keyRoots or
// keyRoots2, and the table's name in screens of scripts/helpkeys.
//
// Not to be said yet, for no screen moved needs it (widen this and its test with the first
// that does): a key in two rows, the key "/", a word of the keys' line whose key has no row
// (the vim motions) or that is of two keys ("j/k"), a heading midway ("With a PR").
type keyTable[P any] struct {
	name  i18n.Text // the screen's name, at the head of the key list's first line
	col   int       // the column the keys begin at
	lines [][]keyRow[P]
}

// keyRow is an item of the key list: a key, or some that do one thing.
type keyRow[P any] struct {
	// keys are as in "j/k, ]p/[p" (the ", " is "・" in Japanese); "" for a note.
	keys string
	does i18n.Text
	foot []footKey[P] // its words on the keys' line, one for each thing it does there
}

// footKey is a key's short word on the keys' line, shown where when says.
type footKey[P any] struct {
	at   int       // its order on the line, small first; no two of a table are the same
	word i18n.Text // with the key: "a accept"
	when func(P) bool
}

// tKeySep is between the keys of an item.
var tKeySep = i18n.New("・", ", ")

// help is the table as the screen's part of the key list.
func (t keyTable[P]) help(l i18n.Lang) []string {
	out := make([]string, 0, len(t.lines))
	head := " " + t.name.In(l)
	for _, rows := range t.lines {
		items := make([]string, 0, len(rows))
		for _, r := range rows {
			s := r.does.In(l)
			if r.keys != "" {
				s = strings.ReplaceAll(r.keys, ", ", tKeySep.In(l)) + " " + s
			}
			items = append(items, s)
		}
		out = append(out, head+strings.Repeat(" ", max(t.col-cellWidth(head), 1))+strings.Join(items, "  "))
		head = ""
	}
	return out
}

// foot is the keys' line at place p.
func (t keyTable[P]) foot(l i18n.Lang, p P) string {
	var on []footKey[P]
	for _, rows := range t.lines {
		for _, r := range rows {
			for _, f := range r.foot {
				if f.when(p) {
					on = append(on, f)
				}
			}
		}
	}
	slices.SortStableFunc(on, func(a, b footKey[P]) int { return cmp.Compare(a.at, b.at) })
	words := make([]i18n.Text, 0, len(on))
	for _, f := range on {
		words = append(words, f.word)
	}
	return hintJoin(l, words...)
}
