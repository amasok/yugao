package webui

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/i18n"
)

// The pages' words are pairs in their JavaScript (openspec/changes/archive/2026-12-20-i18n design.md 4.5):
// a table T with ja and en, one entry a line. These tests read the tables as the Go side's
// pairs are checked: both languages have every word, English has no Japanese, and no
// Japanese is written outside the table.

var (
	jsEntryRE = regexp.MustCompile(`^\s+([A-Za-z_][A-Za-z0-9_]*): ("(?:[^"\\]|\\.)*"),$`)
	jsLangRE  = regexp.MustCompile(`^    (ja|en): \{$`)
	holeRE    = regexp.MustCompile(`\{\d\}`)
	tCallRE   = regexp.MustCompile(`\bt\("([A-Za-z0-9_]+)"`)
	dataTRE   = regexp.MustCompile(`data-t="([^"]*)"`)
	jsStrRE   = regexp.MustCompile(`"([A-Za-z0-9_]+)"`)
)

// wordTable is a page's T: the words of each language by key, and the source without the
// table.
type wordTable struct {
	words map[string]map[string]string
	rest  string
}

func readTable(t *testing.T, name string) wordTable {
	t.Helper()
	b, err := assets.ReadFile("assets/" + name)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(string(b), "\n")
	start := slices.Index(lines, "  const T = {")
	if start < 0 {
		t.Fatalf("%s has no table", name)
	}
	tab := wordTable{words: map[string]map[string]string{}}
	lang, end := "", -1
	for i := start + 1; i < len(lines); i++ {
		l := lines[i]
		if l == "  };" {
			end = i
			break
		}
		if m := jsLangRE.FindStringSubmatch(l); m != nil {
			lang = m[1]
			if tab.words[lang] != nil {
				t.Fatalf("%s: %s twice", name, lang)
			}
			tab.words[lang] = map[string]string{}
			continue
		}
		if l == "    }," {
			lang = ""
			continue
		}
		m := jsEntryRE.FindStringSubmatch(l)
		if m == nil || lang == "" {
			t.Fatalf("%s:%d: not an entry: %q", name, i+1, l)
		}
		v, err := strconv.Unquote(m[2])
		if err != nil {
			t.Fatalf("%s:%d: %v", name, i+1, err)
		}
		if _, dup := tab.words[lang][m[1]]; dup {
			t.Errorf("%s: %s.%s twice", name, lang, m[1])
		}
		tab.words[lang][m[1]] = v
	}
	if end < 0 {
		t.Fatalf("%s: the table does not end", name)
	}
	tab.rest = strings.Join(append(slices.Clone(lines[:start]), lines[end+1:]...), "\n")
	return tab
}

// code is src without its comments (a // after a space or at a line's start).
func code(src string) string {
	var out []string
	for _, l := range strings.Split(src, "\n") {
		if i := strings.Index(l, "//"); i >= 0 && (i == 0 || l[i-1] == ' ') {
			l = l[:i]
		}
		out = append(out, l)
	}
	return strings.Join(out, "\n")
}

func TestPageWordTables(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		js, html string
		prefixes []string // keys looked up as prefix + a value (word())
	}{
		{"app.js", "index.html", []string{"kind_", "st_", "ev_", "mode_", "prop_", "step_", "stack_"}},
		{"register.js", "register.html", nil},
	} {
		t.Run(c.js, func(t *testing.T) {
			tab := readTable(t, c.js)
			ja, en := tab.words["ja"], tab.words["en"]
			if len(ja) == 0 || len(en) == 0 || len(tab.words) != 2 {
				t.Fatalf("languages %d, ja %d, en %d", len(tab.words), len(ja), len(en))
			}
			for k, v := range ja {
				e, ok := en[k]
				switch {
				case !ok:
					t.Errorf("en has no %s", k)
				case strings.TrimSpace(v) == "" || strings.TrimSpace(e) == "":
					t.Errorf("%s is empty: %q / %q", k, v, e)
				case i18n.HasJapanese(e):
					t.Errorf("en.%s has Japanese: %q", k, e)
				}
				hj, he := holeRE.FindAllString(v, -1), holeRE.FindAllString(e, -1)
				slices.Sort(hj)
				slices.Sort(he)
				if !slices.Equal(slices.Compact(hj), slices.Compact(he)) {
					t.Errorf("%s: holes %v / %v", k, hj, he)
				}
			}
			for k := range en {
				if _, ok := ja[k]; !ok {
					t.Errorf("ja has no %s", k)
				}
			}

			b, err := assets.ReadFile("assets/" + c.html)
			if err != nil {
				t.Fatal(err)
			}
			page := string(b)
			src := code(tab.rest)
			// Every word the page asks for is in the table.
			used := map[string]bool{}
			for _, m := range tCallRE.FindAllStringSubmatch(src, -1) {
				used[m[1]] = true
				if _, ok := en[m[1]]; !ok {
					t.Errorf("t(%q) is not in the table", m[1])
				}
			}
			for _, m := range dataTRE.FindAllStringSubmatch(page, -1) {
				used[m[1]] = true
				if _, ok := en[m[1]]; !ok {
					t.Errorf("data-t=%q is not in the table", m[1])
				}
			}
			for _, m := range jsStrRE.FindAllStringSubmatch(src, -1) {
				used[m[1]] = true
			}
			// Every word in the table is used.
			for k := range en {
				if used[k] || slices.ContainsFunc(c.prefixes, func(p string) bool { return strings.HasPrefix(k, p) }) {
					continue
				}
				t.Errorf("%s is not used", k)
			}
			// No Japanese outside the table, and none in the page.
			for _, l := range strings.Split(src, "\n") {
				if i18n.HasJapanese(l) {
					t.Errorf("%s: Japanese outside the table: %q", c.js, l)
				}
			}
			if i18n.HasJapanese(page) {
				t.Errorf("%s has Japanese", c.html)
			}
			// The language is the JavaScript's to put: the page names none.
			if !strings.Contains(page, "<html>") || strings.Contains(page, "lang=") {
				t.Errorf("%s names a language", c.html)
			}
			if !strings.Contains(src, "document.documentElement.lang = l;") {
				t.Errorf("%s does not put the page's language", c.js)
			}
		})
	}
}

// The page names the TUI's key that adds a reviewer: a (+ puts everything in on the screen to
// send).
func TestPageNamesTheTUIKeyToAdd(t *testing.T) {
	t.Parallel()
	tab := readTable(t, "app.js")
	for lang, want := range map[string]string{"ja": "名前で足すのは TUI の a で行います", "en": "add by name with a in the TUI"} {
		if got := tab.words[lang]["add_by_name"]; got != want {
			t.Errorf("%s: %q, want %q", lang, got, want)
		}
	}
}

// The language is the one the server's first JSON names.
func TestPagesTakeTheServersLanguage(t *testing.T) {
	t.Parallel()
	for js, want := range map[string]string{"app.js": "setLang(data.lang);", "register.js": "setLang(begun.lang);"} {
		b, err := assets.ReadFile("assets/" + js)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(b), want) {
			t.Errorf("%s has no %s", js, want)
		}
	}
}
