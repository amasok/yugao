package chromehost

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/anchor"
)

// files, lines and the panel's ask (openspec/changes/archive/2026-12-25-chrome-ask-panel-lines design.md 6 章,
// the host).

const fakeBase = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"

func newHost(f *fakeRepo) *host { return &host{o: Options{Repos: f, Writes: f, now: time.Now}} }

// doIn does the request in on h, as Run does one that came.
func doIn(h *host, in string) (any, error) {
	q, err := parse([]byte(in))
	if err != nil {
		return nil, err
	}
	return h.do(context.Background(), q)
}

func kindOf(err error) Kind {
	if err == nil {
		return ""
	}
	return refusalOf(err).Kind
}

const filesIn = `{"id":1,"cmd":"files","repo":"acme/api","pr":7}`

func linesIn(path string, from int) string {
	return fmt.Sprintf(`{"id":1,"cmd":"lines","repo":"acme/api","pr":7,"hash":"%s","base_oid":"%s","head_oid":"%s","from":%d}`,
		pathHash(path), fakeBase, fakeHead, from)
}

// panelAsk is an ask of the panel's form: the diff's version, and no rows.
func panelAsk(path, side string, line int, base, head, mark string) string {
	return fmt.Sprintf(`{"id":1,"cmd":"ask","repo":"acme/api","pr":7,"base_oid":"%s","head_oid":"%s","body":"why?","mark":"%s","place":{"hash":"%s","side":"%s","line":%d}}`,
		base, head, mark, pathHash(path), side, line)
}

// changed is a.go: line 1 stays, line 2 is another.
func changed() anchor.File {
	return anchor.File{Path: "a.go", Status: anchor.Modified, Additions: 1, Deletions: 1, Hunks: []anchor.Hunk{{
		OldStart: 1, OldLines: 2, NewStart: 1, NewLines: 2, Header: "func f()",
		Lines: []anchor.Line{
			{Kind: anchor.Context, Old: 1, New: 1, Text: "one"},
			{Kind: anchor.Del, Old: 2, Text: "old"},
			{Kind: anchor.Add, New: 2, Text: "new\u202e"},
		}}}}
}

func TestListForms(t *testing.T) {
	h, m := pathHash("a.go"), strings.Repeat("a", 32)
	lines := func(rest string) string { return `{"id":1,"cmd":"lines","repo":"acme/api","pr":7` + rest + `}` }
	hash, base, head := `,"hash":"`+h+`"`, `,"base_oid":"`+fakeBase+`"`, `,"head_oid":"`+fakeHead+`"`
	ask := func(rest string) string {
		return `{"id":1,"cmd":"ask","repo":"acme/api","pr":7,"body":"x","mark":"` + m + `"` + head + rest + `}`
	}
	spot := `"hash":"` + h + `","side":"R","line":1`
	rows := `,"rows":[{"side":"R","line":1,"text":"one"}]`
	for in, ok := range map[string]bool{
		filesIn: true,
		`{"id":1,"cmd":"files","repo":"acme/api"}`:                           false,
		`{"id":1,"cmd":"files","repo":"acme/api","pr":7,"hash":"` + h + `"}`: false,
		`{"id":1,"cmd":"files","repo":"acme/api","pr":7,"from":0}`:           false,

		lines(hash + base + head + `,"from":0`):                                   true,
		lines(hash + base + head + fmt.Sprintf(`,"from":%d`, maxFrom)):            true,
		lines(hash + base + head):                                                 false,
		lines(hash + base + head + `,"from":null`):                                false,
		lines(hash + base + head + `,"from":-1`):                                  false,
		lines(hash + base + head + `,"from":1.5`):                                 false,
		lines(hash + base + head + `,"from":"0"`):                                 false,
		lines(hash + base + head + fmt.Sprintf(`,"from":%d`, maxFrom+1)):          false,
		lines(base + head + `,"from":0`):                                          false,
		lines(hash + head + `,"from":0`):                                          false,
		lines(hash + base + `,"from":0`):                                          false,
		lines(`,"hash":"` + strings.ToUpper(h) + `"` + base + head + `,"from":0`): false,
		lines(`,"hash":"` + h[1:] + `"` + base + head + `,"from":0`):              false,
		lines(`,"hash":"../../etc/passwd"` + base + head + `,"from":0`):           false,
		lines(hash + `,"base_oid":"main"` + head + `,"from":0`):                   false,
		lines(hash + base + `,"head_oid":"HEAD"` + `,"from":0`):                   false,
		lines(hash + base + head + `,"from":0,"path":"a.go"`):                     false,
		lines(hash + base + head + `,"from":0,"place":{` + spot + `}`):            false,

		ask(`,"place":{` + spot + rows + `}`):                               true,  // the flower
		ask(base + `,"place":{` + spot + `}`):                               true,  // the panel
		ask(`,"place":{` + spot + `}`):                                      false, // neither
		ask(base + `,"place":{` + spot + rows + `}`):                        false, // both
		ask(base + `,"place":{` + spot + `,"rows":[]}`):                     false,
		ask(`,"base_oid":""` + `,"place":{` + spot + `}`):                   false,
		ask(`,"base_oid":"b"` + `,"place":{` + spot + `}`):                  false,
		ask(base + `,"place":{"hash":"` + h + `","side":"X","line":1}`):     false,
		ask(base + `,"place":{"hash":"` + h + `","side":"R","line":0}`):     false,
		ask(base + `,"place":{"hash":"` + h[1:] + `","side":"R","line":1}`): false,
		ask(base): false,

		// check takes the lines of the page as before.
		`{"id":1,"cmd":"check","repo":"acme/api","pr":7,"places":[{` + spot + rows + `}]}`:                        true,
		`{"id":1,"cmd":"check","repo":"acme/api","pr":7,"places":[{` + spot + `}]}`:                               false,
		`{"id":1,"cmd":"check","repo":"acme/api","pr":7,"base_oid":"` + fakeBase + `","places":[{` + spot + `}]}`: false,
	} {
		_, err := parse([]byte(in))
		if (err == nil) != ok || !ok && kindOf(err) != KindBadRequest {
			t.Errorf("%s: %v", in, err)
		}
	}
}

// Whatever is refused of the pull request is refused before git runs.
func TestListRefusedBeforeGit(t *testing.T) {
	other := strings.Replace(filesIn, "acme/api", "acme/web", 1)
	for name, c := range map[string]struct {
		f    *fakeRepo
		in   string
		want Kind
	}{
		"not registered": {&fakeRepo{}, other, KindNotRegistered},
		"not here":       {&fakeRepo{}, strings.Replace(filesIn, `"pr":7`, `"pr":8`, 1), KindNoChange},
		"two changes":    {&fakeRepo{prErr: app.ErrManyChangesOfPR}, filesIn, KindManyChanges},
		"older store":    {&fakeRepo{readErr: refuse(KindStoreOld)}, filesIn, KindStoreOld},
		"newer store":    {&fakeRepo{readErr: refuse(KindStoreNew)}, filesIn, KindStoreNew},
		"closed":         {&fakeRepo{readOnly: true}, filesIn, KindClosed},
		"lines, closed":  {&fakeRepo{readOnly: true}, linesIn("a.go", 0), KindClosed},
		"lines, gone":    {&fakeRepo{prErr: app.ErrChangeNotFound}, linesIn("a.go", 0), KindNoChange},
	} {
		c.f.files, c.f.base = oneFile(), fakeBase
		if _, err := doIn(newHost(c.f), c.in); kindOf(err) != c.want {
			t.Errorf("%s: %v, want %s", name, err, c.want)
		}
		if c.f.diffs != 0 {
			t.Errorf("%s: git read the diff", name)
		}
	}
}

func TestFilesList(t *testing.T) {
	hidden, tab, nl := "evil\u202e.go", "tab\tname.go", "two\nlines.go"
	f := &fakeRepo{base: fakeBase, files: []anchor.File{
		changed(),
		{Path: "new name.go", OldPath: "old\u202ename.go", Status: anchor.Renamed},
		{Path: hidden, Status: anchor.Added, Additions: 1, Hunks: []anchor.Hunk{{NewStart: 1, NewLines: 1, Lines: []anchor.Line{{Kind: anchor.Add, New: 1, Text: "x"}}}}},
		{Path: tab, Status: anchor.Added}, {Path: nl, Status: anchor.Added},
		{Path: "<img src=x>.png", Status: anchor.Added, Binary: true},
	}}
	want := `{"id":1,"result":{"base_oid":"` + fakeBase + `","head_oid":"` + fakeHead + `","files":[` +
		`{"hash":"` + pathHash("a.go") + `","path":"a.go","status":"modified","additions":1,"deletions":1,"lines":true},` +
		`{"hash":"` + pathHash("new name.go") + `","path":"new name.go","old_path":"old⟨U+202E⟩name.go","status":"renamed","additions":0,"deletions":0,"lines":false},` +
		`{"hash":"` + pathHash("<img src=x>.png") + `","path":"<img src=x>.png","status":"added","additions":0,"deletions":0,"lines":false,"binary":true}` +
		`],"unnamed":3}}`
	if got := one(t, f, filesIn); got != want {
		t.Errorf("files = %s\nwant    %s", got, want)
	}
	// A file not listed is no file to lines and to ask either; nor is a hash of no file.
	h := newHost(f)
	for _, path := range []string{hidden, tab, nl, "none.go"} {
		if _, err := doIn(h, linesIn(path, 0)); kindOf(err) != KindPath {
			t.Errorf("lines of %q: %v", path, err)
		}
		if _, err := doIn(h, panelAsk(path, "R", 1, fakeBase, fakeHead, strings.Repeat("a", 32))); kindOf(err) != KindPath {
			t.Errorf("ask on %q: %v", path, err)
		}
	}
	if len(f.started) != 0 || f.takes != 0 {
		t.Errorf("wrote %+v, counted %d", f.started, f.takes)
	}
	// A binary file has no lines.
	if got, err := doIn(h, linesIn("<img src=x>.png", 0)); err != nil || len(got.(linesResult).Lines) != 0 || got.(linesResult).Next != 0 {
		t.Errorf("lines of a binary file: %+v %v", got, err)
	}
}

// outSize is how long the message of the answer res is at most.
func outSize(t *testing.T, res any) int {
	t.Helper()
	b, err := encode(response{ID: maxID, Result: res})
	if err != nil {
		t.Fatal(err)
	}
	return len(b)
}

func TestFilesMore(t *testing.T) {
	f := &fakeRepo{base: fakeBase}
	for i := range 20000 {
		f.files = append(f.files, anchor.File{Path: fmt.Sprintf("%s/%05d.go", strings.Repeat("d", 100), i), Status: anchor.Added})
	}
	got, err := doIn(newHost(f), filesIn)
	if err != nil {
		t.Fatal(err)
	}
	res := got.(filesResult)
	if n := outSize(t, res); n > maxOut || n < maxOut-2*envelope {
		t.Errorf("the answer is %d bytes", n)
	}
	if !res.More || len(res.Files) == 0 || len(res.Files) >= len(f.files) {
		t.Fatalf("more = %v with %d files", res.More, len(res.Files))
	}
	for i, lf := range res.Files { // the first ones, in the diff's order
		if lf.Path.String() != f.files[i].Path {
			t.Fatalf("file %d = %s", i, lf.Path)
		}
	}
}

// walk reads the file at path from its start to its end, as the panel does, and gives every
// item as its JSON.
func walk(t *testing.T, h *host, path string) (items []string, pages int) {
	t.Helper()
	for from := 0; ; pages++ {
		got, err := doIn(h, linesIn(path, from))
		if err != nil {
			t.Fatal(err)
		}
		res := got.(linesResult)
		if n := outSize(t, res); n > maxOut {
			t.Fatalf("the answer from %d is %d bytes", from, n)
		}
		if len(res.Lines) > maxListed || res.From != from {
			t.Fatalf("from %d: %d items from %d", from, len(res.Lines), res.From)
		}
		for _, it := range res.Lines {
			items = append(items, string(mustJSON(it)))
		}
		if res.Next == 0 {
			return items, pages + 1
		}
		if res.Next != from+len(res.Lines) || len(res.Lines) == 0 {
			t.Fatalf("from %d: %d items, then %d", from, len(res.Lines), res.Next)
		}
		from = res.Next
	}
}

func TestLinesAnswer(t *testing.T) {
	f := &fakeRepo{base: fakeBase, files: []anchor.File{changed()}}
	want := `{"id":1,"result":{"base_oid":"` + fakeBase + `","head_oid":"` + fakeHead + `","hash":"` + pathHash("a.go") + `","from":0,"lines":[` +
		`{"hunk":"@@ -1,2 +1,2 @@ func f()"},{"old":1,"new":1,"text":"one"},{"old":2,"text":"old"},{"new":2,"text":"new⟨U+202E⟩"}]}}`
	if got := one(t, f, linesIn("a.go", 0)); got != want {
		t.Errorf("lines = %s\nwant    %s", got, want)
	}
	h := newHost(f)
	for name, in := range map[string]string{
		"another base": strings.Replace(linesIn("a.go", 0), fakeBase, strings.Repeat("c", 40), 1),
		"another head": strings.Replace(linesIn("a.go", 0), fakeHead, strings.Repeat("c", 40), 1),
	} {
		if got, err := doIn(h, in); kindOf(err) != KindMoved || got != nil {
			t.Errorf("%s: %v %v", name, got, err)
		}
	}
	// From the middle, and from after the end.
	if got, err := doIn(h, linesIn("a.go", 2)); err != nil || string(mustJSON(got.(linesResult).Lines)) != `[{"old":2,"text":"old"},{"new":2,"text":"new⟨U+202E⟩"}]` {
		t.Errorf("from 2: %s %v", mustJSON(got), err)
	}
	for _, from := range []int{4, 5, maxFrom} {
		if got, err := doIn(h, linesIn("a.go", from)); err != nil || len(got.(linesResult).Lines) != 0 || got.(linesResult).Next != 0 {
			t.Errorf("from %d: %+v %v", from, got, err)
		}
	}
}

// 5,000 lines in three hunks: 2,000 items at a time, and all of them in the diff's order.
func TestLinesPages(t *testing.T) {
	var file anchor.File
	var want []string
	n := 0
	for _, size := range []int{1500, 499, 3001} {
		hk := anchor.Hunk{OldStart: n + 1, OldLines: size, NewStart: n + 1, NewLines: size}
		want = append(want, fmt.Sprintf(`{"hunk":"@@ -%d,%d +%d,%d @@"}`, n+1, size, n+1, size))
		for range size {
			n++
			hk.Lines = append(hk.Lines, anchor.Line{Kind: anchor.Context, Old: n, New: n, Text: fmt.Sprintf("line %d", n)})
			want = append(want, fmt.Sprintf(`{"old":%d,"new":%d,"text":"line %d"}`, n, n, n))
		}
		file.Hunks = append(file.Hunks, hk)
	}
	file.Path = "big.go"
	f := &fakeRepo{base: fakeBase, files: []anchor.File{file}}
	h := newHost(f)
	first, err := doIn(h, linesIn("big.go", 0))
	if err != nil || len(first.(linesResult).Lines) != maxListed || first.(linesResult).Next != maxListed {
		t.Fatalf("the first: %d items, then %d (%v)", len(first.(linesResult).Lines), first.(linesResult).Next, err)
	}
	got, pages := walk(t, h, "big.go")
	if pages != 3 || len(got) != len(want) {
		t.Fatalf("%d items in %d answers, want %d", len(got), pages, len(want))
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("item %d = %s, want %s", i, got[i], want[i])
		}
	}
	if f.diffs != 1 {
		t.Errorf("git read the diff %d times", f.diffs)
	}
}

// Long lines: each is cut at 4 KiB between two characters, and an answer ends where the next
// line would bring it over a message's bound.
func TestLinesLong(t *testing.T) {
	long := strings.Repeat("あ", 2000) // 6,000 bytes
	hk := anchor.Hunk{NewStart: 1, NewLines: 1001}
	for i := range 1000 {
		hk.Lines = append(hk.Lines, anchor.Line{Kind: anchor.Add, New: i + 1, Text: long})
	}
	hk.Lines = append(hk.Lines, anchor.Line{Kind: anchor.Add, New: 1001, Text: strings.Repeat("y", 1<<20)})
	f := &fakeRepo{base: fakeBase, files: []anchor.File{{Path: "long.txt", Hunks: []anchor.Hunk{hk}}}}
	got, pages := walk(t, newHost(f), "long.txt")
	if len(got) != 1002 || pages < 5 || pages > 6 {
		t.Fatalf("%d items in %d answers", len(got), pages)
	}
	var l struct {
		New  int
		Text string
		Cut  bool
	}
	if err := json.Unmarshal([]byte(got[1]), &l); err != nil || !l.Cut || l.Text != strings.Repeat("あ", maxRowText/3) || l.New != 1 {
		t.Errorf("a long line: %d bytes, cut %v (%v)", len(l.Text), l.Cut, err)
	}
	if err := json.Unmarshal([]byte(got[1001]), &l); err != nil || !l.Cut || l.Text != strings.Repeat("y", maxRowText) || l.New != 1001 {
		t.Errorf("the longest line: %d bytes, cut %v (%v)", len(l.Text), l.Cut, err)
	}
}

func TestShown(t *testing.T) {
	for name, c := range map[string]struct {
		in, want string
		cut      bool
	}{
		"plain":            {"\tif x {", "\tif x {", false},
		"the line's end":   {"a\r\n", "a", false},
		"html":             {`<img src=x onerror="alert(1)">`, `<img src=x onerror="alert(1)">`, false},
		"an escape":        {"a\x1b[31mb\x07", "a[31mb", false},
		"turned":           {"a\u202eb\u2066c", "a⟨U+202E⟩b⟨U+2066⟩c", false},
		"a bracket":        {"x⟨U+20", "x⟨U+20", false},
		"just fits":        {strings.Repeat("x", maxRowText), strings.Repeat("x", maxRowText), false},
		"one over":         {strings.Repeat("x", maxRowText+1), strings.Repeat("x", maxRowText), true},
		"in a character":   {strings.Repeat("x", maxRowText-1) + "あ", strings.Repeat("x", maxRowText-1), true},
		"fits with a mark": {strings.Repeat("x", maxRowText-12) + "\u202e", strings.Repeat("x", maxRowText-12) + "⟨U+202E⟩", false},
		"in a mark":        {strings.Repeat("x", maxRowText-6) + "\u202e", strings.Repeat("x", maxRowText-6), true},
		"marks over":       {strings.Repeat("\u202e", 1000), strings.Repeat("⟨U+202E⟩", maxRowText/12), true},
	} {
		got, cut := shown(c.in)
		if got.String() != c.want || cut != c.cut {
			t.Errorf("%s: %d bytes (%.40q…), cut %v", name, len(got), got, cut)
		}
	}
	// Bytes that are no text.
	for _, in := range []string{strings.Repeat("\xff", 5000), strings.Repeat("\x80", 5000), strings.Repeat("x", maxRowText-1) + "\xe3\x81", strings.Repeat("あ", 1365) + "\xe3\x81\x82\x82\x82\x82"} {
		got, cut := shown(in)
		if !cut && len(in) > maxRowText || len(got) > maxRowText || !utf8.ValidString(got.String()) {
			t.Errorf("%.10q…: %d bytes, cut %v", in, len(got), cut)
		}
	}
}

func TestAskFromThePanel(t *testing.T) {
	f := &fakeRepo{base: fakeBase, files: []anchor.File{changed()}}
	h := newHost(f)
	mark := func(n int) string { return fmt.Sprintf("%032x", n) }
	other := strings.Repeat("c", 40)
	for name, c := range map[string]struct {
		in   string
		want Kind
	}{
		"another base":     {panelAsk("a.go", "R", 2, other, fakeHead, mark(1)), KindMoved},
		"another head":     {panelAsk("a.go", "R", 2, fakeBase, other, mark(1)), KindMoved},
		"both others":      {panelAsk("a.go", "R", 2, other, other, mark(1)), KindMoved},
		"outside":          {panelAsk("a.go", "R", 3, fakeBase, fakeHead, mark(1)), KindOutside},
		"outside, removed": {panelAsk("a.go", "L", 3, fakeBase, fakeHead, mark(1)), KindOutside},
		"no file":          {panelAsk("b.go", "R", 1, fakeBase, fakeHead, mark(1)), KindPath},
	} {
		if got, err := doIn(h, c.in); kindOf(err) != c.want || got != nil {
			t.Errorf("%s: %v %v, want %s", name, got, err, c.want)
		}
	}
	if len(f.started) != 0 || f.takes != 0 {
		t.Fatalf("wrote %+v, counted %d", f.started, f.takes)
	}
	// The added line, and the removed one of the same number.
	for i, side := range []string{"R", "L"} {
		if got, err := doIn(h, panelAsk("a.go", side, 2, fakeBase, fakeHead, mark(i+1))); err != nil || got != (written{Thread: "th_1", Message: "msg_1"}) {
			t.Fatalf("%s2: %v %v", side, got, err)
		}
	}
	want := []app.CommentInput{
		{Change: "ch_1", Path: "a.go", Side: "RIGHT", Line: 2, HeadOID: fakeHead, Body: "why?", Mark: mark(1)},
		{Change: "ch_1", Path: "a.go", Side: "LEFT", Line: 2, HeadOID: fakeHead, Body: "why?", Mark: mark(2)},
	}
	if fmt.Sprintf("%+v", f.started) != fmt.Sprintf("%+v", want) || f.takes != 2 {
		t.Errorf("wrote %+v, counted %d", f.started, f.takes)
	}
	// Sent again with the same mark: not counted again, and given to StartThread, which gives
	// back what it wrote before.
	f.said = map[string]app.MarkedSaying{mark(1): {Message: "msg_1", Thread: "th_1", Anchor: &anchor.Anchor{Path: "a.go"}}}
	if _, err := doIn(h, panelAsk("a.go", "R", 2, fakeBase, fakeHead, mark(1))); err != nil || f.takes != 2 || len(f.started) != 3 {
		t.Errorf("sent again: %v, counted %d, %d given on", err, f.takes, len(f.started))
	}
	f.readOnly = true
	if _, err := doIn(h, panelAsk("a.go", "R", 2, fakeBase, fakeHead, mark(3))); kindOf(err) != KindClosed || f.takes != 2 {
		t.Errorf("closed: %v, counted %d", err, f.takes)
	}
	if f.diffs != 1 {
		t.Errorf("git read the diff %d times", f.diffs)
	}
}

// files and lines together 120 a minute, counted apart from the checks; git reads the diff of
// the same base and head once.
func TestListBounds(t *testing.T) {
	f := &fakeRepo{base: fakeBase, files: []anchor.File{changed()}}
	h := newHost(f)
	start := time.Unix(10000, 0)
	h.o.now = func() time.Time { return start }
	for i := range listsPerMinute {
		in := filesIn
		if i%2 == 1 {
			in = linesIn("a.go", 0)
		}
		if _, err := doIn(h, in); err != nil {
			t.Fatalf("%d: %v", i+1, err)
		}
	}
	for _, in := range []string{filesIn, linesIn("a.go", 0)} {
		if got, err := doIn(h, in); kindOf(err) != KindRate || refusalOf(err).RetryAfter != time.Minute || got != nil {
			t.Errorf("the 121st: %v %v", got, err)
		}
	}
	check := `{"id":1,"cmd":"check","repo":"acme/api","pr":7,"places":[{"hash":"` + pathHash("a.go") + `","side":"R","line":1,"rows":[{"side":"R","line":1,"text":"one"},{"side":"R","line":2,"text":"new\u202e"}]}]}`
	if got, err := doIn(h, check); err != nil || string(mustJSON(got)) != `{"places":[{"path":"a.go","head_oid":"`+fakeHead+`"}]}` {
		t.Errorf("a check then: %s %v", mustJSON(got), err)
	}
	// The checks' count leaves the lists' alone too.
	for range checksPerMinute {
		h.takeCheck()
	}
	h.o.now = func() time.Time { return start.Add(time.Minute) }
	if _, err := doIn(h, filesIn); err != nil {
		t.Errorf("a minute later: %v", err)
	}
	if f.diffs != 1 {
		t.Errorf("git read the diff %d times", f.diffs)
	}
}
