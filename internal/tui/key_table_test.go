package tui

import (
	"go/ast"
	"slices"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/i18n"
)

// keyTables are the screens whose keys are a keyTable, with their key functions ("Receiver.
// Name").
var keyTables = []struct {
	fn    string
	table tableKeys
	// anywhere are the keys the screen takes that the list tells in its parts for every
	// screen (anywhere, vim), not in the table.
	anywhere []string
}{
	{"agentTab.key", agentKeys.forTest(), []string{"q", "esc", "gg", "G"}},
	{"artifactsView.key", artifactsKeys.forTest(), []string{"q", "esc", "gg", "G", "ctrl+d", "ctrl+u", "ctrl+f", "ctrl+b", "S", "M", "@"}},
	{"sendView.key", toSendKeys.forTest(), []string{"q", "gg", "G", "ctrl+f", "ctrl+b"}},
	{"sendItemView.key", toSendItemKeys.forTest(), []string{"q", "gg", "G", "ctrl+d", "ctrl+u", "ctrl+f", "ctrl+b"}},
	{"artifactView.key", artifactKeys.forTest(), []string{"q", "esc", "gg", "G", "ctrl+d", "ctrl+u", "ctrl+f", "ctrl+b", "S", "M", "@"}},
}

// tableKeys is a keyTable of any place, as the test needs it.
type tableKeys []rowKeys

type rowKeys struct {
	keys  string
	words []i18n.Text
	ats   []int
}

func (t keyTable[P]) forTest() tableKeys {
	var out tableKeys
	for _, rows := range t.lines {
		for _, r := range rows {
			k := rowKeys{keys: r.keys}
			for _, f := range r.foot {
				k.words, k.ats = append(k.words, f.word), append(k.ats, f.at)
			}
			out = append(out, k)
		}
	}
	return out
}

// each are the keys of "j/k, ]p/[p", one by one.
func (r rowKeys) each() []string {
	if r.keys == "" {
		return nil
	}
	var out []string
	for _, g := range strings.Split(r.keys, ", ") {
		out = append(out, strings.Split(g, "/")...)
	}
	return out
}

// A screen's switch and its table have the same keys: one taken is in the table (or told
// for every screen), and one in the table is taken by the screen's own functions (what they
// hand the key on to does not count: it may take keys the screen never gives it; that one
// of them takes it is all that is seen, not which). A key is
// in one row, and a word of the keys' line begins with a key of its row.
func TestKeyTables(t *testing.T) {
	t.Parallel()
	funcs := parseTUIFuncs(t)
	for _, tc := range keyTables {
		fd := funcs[tc.fn]
		if len(fd) != 1 {
			t.Fatalf("%s: %d functions", tc.fn, len(fd))
		}
		collect := func(in map[string][]*ast.FuncDecl) map[string]bool {
			keys := map[string]bool{}
			collectKeys(in, fd[0], keyParam(fd[0]), 0, keys, map[*ast.FuncDecl]bool{})
			return keys
		}
		recv, _, _ := strings.Cut(tc.fn, ".")
		own := map[string][]*ast.FuncDecl{}
		for name, f := range funcs {
			if strings.HasPrefix(name, recv+".") {
				own[name] = f
			}
		}
		all, mine := collect(funcs), collect(own)

		rowOf, ats := map[string]string{}, map[int]bool{}
		for _, r := range tc.table {
			for _, k := range r.each() {
				if other, ok := rowOf[k]; ok {
					t.Errorf("%s: %q is in two rows of the table (%q, %q)", tc.fn, k, other, r.keys)
				}
				rowOf[k] = r.keys
				if !mine[k] {
					t.Errorf("%s: %q is in the table, not taken", tc.fn, k)
				}
			}
			for i, w := range r.words {
				for _, l := range []i18n.Lang{i18n.Ja, i18n.En} {
					if k, _, _ := strings.Cut(w.In(l), " "); !slices.Contains(r.each(), k) {
						t.Errorf("%s: the word %q is on the row of %q", tc.fn, w.In(l), r.keys)
					}
				}
				if ats[r.ats[i]] {
					t.Errorf("%s: two words at %d", tc.fn, r.ats[i])
				}
				ats[r.ats[i]] = true
			}
		}
		for _, k := range tc.anywhere {
			taken := all[k]
			for from, to := range keyAliases {
				taken = taken || to == k && all[from]
			}
			if !taken {
				t.Errorf("%s: %q is in anywhere, not taken", tc.fn, k)
			}
		}
		for k := range all {
			_, in := rowOf[k]
			a, alias := keyAliases[k]
			if _, ok := rowOf[a]; ok && alias {
				in = true
			}
			if !in && !slices.Contains(tc.anywhere, k) && !(alias && slices.Contains(tc.anywhere, a)) && !slices.Contains(keysMoved[tc.fn], k) {
				t.Errorf("%s takes %q, not in its table", tc.fn, k)
			}
		}
	}
}
