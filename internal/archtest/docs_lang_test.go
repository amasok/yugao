package archtest

// Checks of the English documents (Issue #46, openspec/changes/archive/2026-12-20-i18n/tasks.md stage 17.3):
// docs/en/*.md and README.md quote the screens in English, so they have no Japanese but the
// data examples below; and the key table of docs/en/tui.md carries the words of the TUI's
// key list (helpLines in internal/tui/render.go) as they are shown in English.

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/i18n"
)

// japaneseLink is the link to the Japanese page at the top of an English page.
var japaneseLink = regexp.MustCompile(`\[日本語\]\([^)]*\)`)

// docsJapaneseAllowed are, per English document, the Japanese it may quote: what yugao
// sends when approved in Japanese (the headings of a reply and of a PR's body) and the
// size of a hook, written the same in both languages as it is part of an approval's
// fingerprint; and the corner brackets inside which the tool prefix replaces no name.
var docsJapaneseAllowed = map[string][]string{
	"docs/en/github.md": {"修正:", "Asana のタスク:"},
	"docs/en/mcp.md":    {"「」"},
	"docs/en/tui.md":    {"Asana のタスク:", "バイト"},
}

func TestEnglishDocsHaveNoJapanese(t *testing.T) {
	files, err := filepath.Glob(filepath.Join(moduleRoot, "docs", "en", "*.md"))
	if err != nil {
		t.Fatal(err)
	}
	files = append(files, filepath.Join(moduleRoot, "README.md"))
	if len(files) < 2 {
		t.Fatalf("no English documents found under %s", moduleRoot)
	}
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		rel := filepath.ToSlash(relPath(f))
		for _, line := range japaneseLines(string(b), docsJapaneseAllowed[rel]) {
			t.Errorf("%s:%s", rel, line)
		}
		for _, p := range staleLanguageNotes {
			if strings.Contains(strings.ToLower(string(b)), p) {
				t.Errorf("%s still says the screens are in Japanese (%q)", rel, p)
			}
		}
	}
}

// staleLanguageNotes are the notes, from before the screens followed the display language,
// that said they were in Japanese (in lower case).
var staleLanguageNotes = []string{"in japanese for now", "quotes the japanese", "help is in english"}

// japaneseLines returns "line: text" for each line of doc with Japanese outside the link to
// the Japanese page and allowed.
func japaneseLines(doc string, allowed []string) []string {
	var out []string
	for i, line := range strings.Split(doc, "\n") {
		s := japaneseLink.ReplaceAllString(line, "")
		for _, w := range allowed {
			s = strings.ReplaceAll(s, w, "")
		}
		if i18n.HasJapanese(s) {
			out = append(out, itoa(i+1)+": "+line)
		}
	}
	return out
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b []byte
	for ; n > 0; n /= 10 {
		b = append([]byte{byte('0' + n%10)}, b...)
	}
	return string(b)
}

// helpKeyTexts are the pairs of internal/tui/help_text.go that helpLines shows on every
// screen (tHelpInput takes the keys of the settings, so it is not one of them).
var helpKeyTexts = []string{"tHelpAnywhere", "tHelpHistory", "tHelpVimMove", "tHelpVimJump", "tHelpVimDiff"}

func TestEnglishKeyTableHasTheKeyList(t *testing.T) {
	english := helpEnglish(t, filepath.Join(moduleRoot, "internal", "tui", "help_text.go"), helpKeyTexts)
	b, err := os.ReadFile(filepath.Join(moduleRoot, "docs", "en", "tui.md"))
	if err != nil {
		t.Fatal(err)
	}
	table := docSection(string(b), "## Keys")
	if table == "" {
		t.Fatal(`docs/en/tui.md has no "## Keys" section`)
	}
	for _, name := range helpKeyTexts {
		entries := helpEntries(english[name])
		if len(entries) == 0 {
			t.Errorf("%s: no keys read from %q", name, english[name])
		}
		for _, e := range entries {
			if !strings.Contains(table, e) {
				t.Errorf("the key table of docs/en/tui.md lacks %q (%s)", e, name)
			}
		}
	}
}

// helpEnglish reads the English texts of the pairs named in file (i18n.New's second argument).
func helpEnglish(t *testing.T, file string, names []string) map[string]string {
	t.Helper()
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, file, nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	name := i18nName(f)
	out := map[string]string{}
	ast.Inspect(f, func(n ast.Node) bool {
		vs, ok := n.(*ast.ValueSpec)
		if !ok {
			return true
		}
		for i, v := range vs.Values {
			call, ok := v.(*ast.CallExpr)
			if !ok || i >= len(vs.Names) || !slices.Contains(names, vs.Names[i].Name) || len(call.Args) < 2 {
				continue
			}
			if _, ok := isI18nCall(call, name, "New"); !ok {
				continue
			}
			if s, ok := stringValue(call.Args[1]); ok {
				out[vs.Names[i].Name] = s
			}
		}
		return false
	})
	for _, n := range names {
		if out[n] == "" {
			t.Fatalf("%s: no English text of %s", relPath(file), n)
		}
	}
	return out
}

// docSection is the part of doc from the line heading to the next heading of level 2.
func docSection(doc, heading string) string {
	i := strings.Index(doc, "\n"+heading+"\n")
	if i < 0 {
		return ""
	}
	rest := doc[i+1+len(heading):]
	if j := strings.Index(rest, "\n## "); j >= 0 {
		rest = rest[:j]
	}
	return rest
}

// keyPart is one key of a key list's entry, between slashes ("gg" of "gg/G").
var keyPart = regexp.MustCompile(`^(ctrl\+\S|esc|[A-Za-z]|g[A-Za-z]|[^A-Za-z]+|[\[\]][a-z])$`)

// helpEntries splits a line of the key list ("j/k one  gg/G top/end") into its entries
// (split at 2 spaces), and writes each as the key table does: the keys in backquotes, each
// key of a "/" apart ("`j`/`k` one", "`1-5` `gt`/`gT` tabs").
func helpEntries(line string) []string {
	var out []string
	for _, e := range regexp.MustCompile(`\s{2,}`).Split(strings.TrimSpace(line), -1) {
		words := strings.Fields(e)
		k := 0
		for k < len(words) && isKey(words[k]) {
			k++
		}
		if k == 0 || k == len(words) {
			continue
		}
		keys := make([]string, k)
		for i, w := range words[:k] {
			keys[i] = "`" + strings.Join(strings.Split(w, "/"), "`/`") + "`"
		}
		out = append(out, strings.Join(keys, " ")+" "+strings.Join(words[k:], " "))
	}
	return out
}

func isKey(w string) bool {
	for _, p := range strings.Split(w, "/") {
		if !keyPart.MatchString(p) {
			return false
		}
	}
	return true
}

func TestHelpEntries(t *testing.T) {
	got := helpEntries(" ? the key list  esc close / go up  ctrl+o to arrival  1-5 gt/gT tabs  }/{ next/prev comment  :42 line 42")
	want := []string{"`?` the key list", "`esc` close / go up", "`ctrl+o` to arrival", "`1-5` `gt`/`gT` tabs", "`}`/`{` next/prev comment", "`:42` line 42"}
	if !slices.Equal(got, want) {
		t.Errorf("helpEntries = %q, want %q", got, want)
	}
	if got := japaneseLines("[日本語](../a.md)\nok\n修正: x\nキー", []string{"修正:"}); !slices.Equal(got, []string{"4: キー"}) {
		t.Errorf("japaneseLines = %q", got)
	}
}
