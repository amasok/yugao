package chromehost

import (
	"context"
	"fmt"
	"math/rand/v2"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/anchor"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/termsafe"
	"github.com/amasok/yugao/internal/testsupport/await"
)

// Breaking files, lines and the panel's ask (openspec/changes/archive/2026-12-25-chrome-ask-panel-lines).

// hunks is a file of hunks of the sizes, each line's text of text(its number), and every
// item as listLines is to give it.
func hunks(sizes []int, text func(int) string) (anchor.File, []string) {
	f := anchor.File{Path: "h.go", Status: anchor.Modified}
	var want []string
	n := 0
	for _, size := range sizes {
		hk := anchor.Hunk{OldStart: n + 1, OldLines: size, NewStart: n + 1, NewLines: size}
		want = append(want, string(mustJSON(listedHunk{Hunk: heading(hk)})))
		for range size {
			n++
			l := anchor.Line{Kind: anchor.Context, Old: n, New: n, Text: text(n)}
			hk.Lines = append(hk.Lines, l)
			want = append(want, string(mustJSON(lineOf(l))))
		}
		f.Hunks = append(f.Hunks, hk)
	}
	return f, want
}

// sentLen is how long v is as the host writes it.
func sentLen(t *testing.T, v any) int {
	t.Helper()
	b, err := encode(v)
	if err != nil {
		t.Fatal(err)
	}
	return len(b)
}

// follow reads f of x from the item from to its end with room bytes an answer.
func follow(t *testing.T, x *diffIndex, from, room int) []string {
	t.Helper()
	f := x.order[0]
	var got []string
	for {
		res, err := x.listLines(f, from, room)
		if err != nil {
			t.Fatal(err)
		}
		// Within room, but for the one item that always goes.
		if n := sentLen(t, res); n > room && len(res.Lines) > 1 {
			t.Fatalf("from %d, room %d: %d bytes of %d items", from, room, n, len(res.Lines))
		}
		if len(res.Lines) > maxListed {
			t.Fatalf("from %d: %d items", from, len(res.Lines))
		}
		for _, it := range res.Lines {
			got = append(got, string(mustJSON(it)))
		}
		if res.Next == 0 {
			return got
		}
		if len(res.Lines) == 0 || res.Next != from+len(res.Lines) {
			t.Fatalf("from %d: %d items, then %d", from, len(res.Lines), res.Next)
		}
		from = res.Next
	}
}

func TestAttackLinesEveryCut(t *testing.T) {
	file, want := hunks([]int{1, 0, 3, 1, 5, 0, 0, 2}, func(n int) string { return strings.Repeat(`"\`+"\t", n%5) + "<&>あ\u202e" })
	x := indexOf(app.RawDiff{BaseOID: fakeBase, HeadOID: fakeHead, Files: []anchor.File{file}})
	// Rooms from nothing (one item an answer) past all of it, and every place to start at.
	for room := 0; room < 1200; room += 7 {
		for from := 0; from <= len(want)+1; from++ {
			got := follow(t, x, from, room)
			if !slices.Equal(got, want[min(from, len(want)):]) {
				t.Fatalf("from %d, room %d: %q", from, room, got)
			}
		}
	}
}

// The bounds of items and of bytes at once: lines of a size that the answer of 2,000 of them
// is around 900 KiB, so that either may end it.
func TestAttackLinesBothBounds(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2))
	for _, around := range []int{400, 430, 460} {
		file, want := hunks([]int{1998, 1, 1999, 2000, 3}, func(int) string { return strings.Repeat("x", around-20+r.IntN(40)) })
		x := indexOf(app.RawDiff{BaseOID: fakeBase, HeadOID: fakeHead, Files: []anchor.File{file}})
		if got := follow(t, x, 0, maxOut-envelope); !slices.Equal(got, want) {
			t.Fatalf("lines of about %d bytes: %d items, want %d", around, len(got), len(want))
		}
	}
}

// Every room up to past the whole list: what is given fits, and is the first files.
func TestAttackFilesEveryRoom(t *testing.T) {
	d := app.RawDiff{BaseOID: fakeBase, HeadOID: fakeHead}
	for i := range 12 {
		d.Files = append(d.Files, anchor.File{Path: fmt.Sprintf("%s<%d>.go", strings.Repeat("d", i*7), i), Status: anchor.Added},
			anchor.File{Path: fmt.Sprintf("bad\x1b%d", i), Status: anchor.Added})
	}
	x := indexOf(d)
	all, err := x.listFiles(maxOut)
	if err != nil || len(all.Files) != 12 || all.Unnamed != 12 || all.More {
		t.Fatalf("all: %+v %v", all, err)
	}
	least := all
	least.Files, least.More = []listedFile{}, true
	for room := 0; room <= sentLen(t, all)+40; room++ {
		got, err := x.listFiles(room)
		if err != nil {
			t.Fatal(err)
		}
		if n := sentLen(t, got); n > max(room, sentLen(t, least)) {
			t.Fatalf("room %d: %d bytes", room, n)
		}
		if got.More == (len(got.Files) == len(all.Files)) || got.Unnamed != 12 || !slices.Equal(got.Files, all.Files[:len(got.Files)]) {
			t.Fatalf("room %d: more %v with %d files", room, got.More, len(got.Files))
		}
		if room > sentLen(t, all)+20 && got.More {
			t.Fatalf("room %d leaves some out", room)
		}
	}
}

// shown of anything near its bound: within it, UTF-8, safe, no half of a mark, and the start
// of what the whole line would show.
func TestAttackShownAnything(t *testing.T) {
	pieces := []string{"a", "é", "あ", "\U0001F600", "\U000E0001", "\U000E007F", "\u202e", "\u2066", "\u200d", "\ufe0f", "❤",
		"\x1b", "\r", "\t", "\u2028", "\ufeff", "\U0010FFFD", "⟩"}
	r := rand.New(rand.NewPCG(3, 4))
	check := func(in string, text bool) {
		t.Helper()
		got, cut := shown(in)
		s := got.String()
		if len(s) > maxRowText || !utf8.ValidString(s) || termsafe.Visible(s) != s {
			t.Fatalf("%d bytes, valid %v: …%+q", len(s), utf8.ValidString(s), s[max(0, len(s)-40):])
		}
		if i := strings.LastIndex(s, "⟨U+"); i >= 0 && !strings.Contains(s[i:], "⟩") {
			t.Fatalf("half a mark: …%+q", s[i:])
		}
		if !text {
			return
		}
		whole := termsafe.Visible(strings.TrimSuffix(in, "\n"))
		if !strings.HasPrefix(whole, s) || !cut && whole != s {
			t.Fatalf("cut %v: %d bytes are not the start of the line's %d: …%+q", cut, len(s), len(whole), s[max(0, len(s)-40):])
		}
		if cut && len(whole) <= maxRowText && len(in) <= maxRowText {
			t.Fatalf("said cut, though all %d bytes fit", len(whole))
		}
	}
	for range 3000 {
		var b strings.Builder
		b.WriteString(strings.Repeat("x", maxRowText-r.IntN(120)))
		for b.Len() < maxRowText+r.IntN(60)-20 {
			b.WriteString(pieces[r.IntN(len(pieces))])
		}
		check(b.String(), true)
	}
	for range 300 {
		var b strings.Builder
		for b.Len() < maxRowText-r.IntN(30) {
			b.WriteString(pieces[r.IntN(len(pieces))])
		}
		check(b.String(), true)
	}
	// Not UTF-8, around the bound.
	for range 3000 {
		b := []byte(strings.Repeat("x", maxRowText-r.IntN(40)))
		for range r.IntN(60) {
			b = append(b, byte(0x80+r.IntN(0x80)))
		}
		check(string(b), false)
	}
}

// The forms of ask stay apart however the keys are written: what is taken either compares
// the page's rows or holds a whole base_oid.
func TestAttackAskForms(t *testing.T) {
	spot := `"hash":"` + pathHash("a.go") + `","side":"R","line":1`
	rows := `"rows":[{"side":"R","line":1,"text":"one"}]`
	base := `"base_oid":"` + fakeBase + `"`
	ask := func(rest string) string {
		return `{"id":1,"cmd":"ask","repo":"acme/api","pr":7,"body":"x","mark":"` + strings.Repeat("a", 32) +
			`","head_oid":"` + fakeHead + `",` + rest + `}`
	}
	for name, rest := range map[string]string{
		"no rows":                `"place":{` + spot + `}`,
		"empty rows":             `"place":{` + spot + `,"rows":[]}`,
		"null rows":              `"place":{` + spot + `,"rows":null}`,
		"null base":              `"base_oid":null,"place":{` + spot + `}`,
		"empty base":             `"base_oid":"","place":{` + spot + `,"rows":[]}`,
		"upper base":             `"base_oid":"` + strings.ToUpper(fakeBase) + `","place":{` + spot + `}`,
		"short base":             `"base_oid":"` + fakeBase[1:] + `","place":{` + spot + `}`,
		"a base of a newline":    `"base_oid":"` + fakeBase + `\n","place":{` + spot + `}`,
		"Base_OID":               `"Base_OID":"` + fakeBase + `","place":{` + spot + `}`,
		"rows of any case":       base + `,"place":{` + spot + `,"ROWS":[{"side":"R","line":1,"text":"one"}]}`,
		"rows in a place before": base + `,"place":{` + spot + `,` + rows + `},"place":{` + spot + `}`,
		"base taken back":        base + `,"base_oid":null,"base_oid":"","place":{` + spot + `}`,
		"a null place":           base + `,"place":null`,
		"no head":                base + `,"head_oid":"","place":{` + spot + `}`,
		"a line over":            base + `,"place":{"hash":"` + pathHash("a.go") + `","side":"R","line":1073741825}`,
		"a path":                 base + `,"place":{` + spot + `,"path":"a.go"}`,
	} {
		q, err := parse([]byte(ask(rest)))
		if err == nil && !(q.BaseOID == "" && q.Place.valid() || review.ValidOID(q.BaseOID) && q.Place.Rows == nil) {
			t.Errorf("%s: taken as base %q, rows %v", name, q.BaseOID, q.Place.Rows)
		}
		f := &fakeRepo{base: fakeBase, files: []anchor.File{changed()}}
		if name == "null rows" { // the same as no rows member: here without a base
			if kindOf(err) != KindBadRequest {
				t.Errorf("%s: %v", name, err)
			}
			continue
		}
		if _, err := doIn(newHost(f), ask(rest)); err == nil || len(f.started) != 0 {
			t.Errorf("%s: written %+v (%v)", name, f.started, err)
		}
	}
}

// A base that moves under the same head: the diff is read again, and what was chosen in the
// one before is refused.
func TestAttackBaseMovesAlone(t *testing.T) {
	f := &fakeRepo{base: fakeBase, files: []anchor.File{changed()}}
	h := newHost(f)
	if _, err := doIn(h, filesIn); err != nil {
		t.Fatal(err)
	}
	f.base = strings.Repeat("c", 40)
	if got, err := doIn(h, linesIn("a.go", 0)); kindOf(err) != KindMoved || got != nil {
		t.Errorf("lines: %v %v", got, err)
	}
	if _, err := doIn(h, panelAsk("a.go", "R", 1, fakeBase, fakeHead, strings.Repeat("a", 32))); kindOf(err) != KindMoved {
		t.Errorf("ask: %v", err)
	}
	got, err := doIn(h, filesIn)
	if err != nil || got.(filesResult).BaseOID != f.base || f.diffs != 2 || len(f.started) != 0 {
		t.Errorf("files: %v %v, git %d times", got, err, f.diffs)
	}
}

// The count of files and lines: a clock set back lets nothing more through, what is refused
// after it counts too, and what is not of the form does not.
func TestAttackListCount(t *testing.T) {
	start := time.Unix(10000, 0)
	now := start
	f := &fakeRepo{base: fakeBase, files: []anchor.File{changed()}, readOnly: true}
	h := newHost(f)
	h.o.now = func() time.Time { return now }
	for range 500 {
		if _, err := doIn(h, `{"id":1,"cmd":"files","repo":"acme/api"}`); kindOf(err) != KindBadRequest {
			t.Fatal(err)
		}
	}
	refused := []struct {
		in   string
		want Kind
	}{
		{filesIn, KindClosed},
		{strings.Replace(filesIn, "acme/api", "acme/web", 1), KindNotRegistered},
		{strings.Replace(linesIn("a.go", 0), `"pr":7`, `"pr":8`, 1), KindNoChange},
	}
	for i := range listsPerMinute {
		c := refused[i%len(refused)]
		if _, err := doIn(h, c.in); kindOf(err) != c.want {
			t.Fatalf("%d: %v", i, err)
		}
	}
	f.readOnly = false
	for _, c := range []struct {
		at    time.Duration
		retry time.Duration
	}{{0, time.Minute}, {-time.Nanosecond, time.Minute}, {-24 * time.Hour, time.Minute}, {time.Minute - time.Second/2, time.Second / 2}} {
		now = start.Add(c.at)
		for _, in := range []string{filesIn, linesIn("a.go", 0)} {
			if got, err := doIn(h, in); kindOf(err) != KindRate || refusalOf(err).RetryAfter != c.retry || got != nil {
				t.Errorf("at %s: %v %v", c.at, got, err)
			}
		}
	}
	if f.diffs != 0 {
		t.Errorf("git read the diff %d times", f.diffs)
	}
	// The panel's ask is not of this count.
	if _, err := doIn(h, panelAsk("a.go", "R", 1, fakeBase, fakeHead, strings.Repeat("a", 32))); err != nil {
		t.Errorf("ask: %v", err)
	}
	now = start.Add(time.Minute)
	if _, err := doIn(h, filesIn); err != nil {
		t.Errorf("a minute after: %v", err)
	}
}

// lockedRepo is a fakeRepo whose writes may be counted at once.
type lockedRepo struct {
	*fakeRepo
	mu sync.Mutex
}

func (l *lockedRepo) Read(ctx context.Context, repo string, fn func(Reader) error) error {
	return l.fakeRepo.Read(ctx, repo, fn)
}

func (l *lockedRepo) Write(_ context.Context, _, _ string, fn func(Writer) error) error { return fn(l) }

func (l *lockedRepo) Take() error {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.fakeRepo.Take()
}

func (l *lockedRepo) StartThread(ctx context.Context, by actor.Actor, in app.CommentInput) (review.Thread, review.Message, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.fakeRepo.StartThread(ctx, by, in)
}

// inMutex is how many goroutines wait for a mutex under the function of the name.
func inMutex(name string) int {
	b := make([]byte, 1<<20)
	n := 0
	for g := range strings.SplitSeq(string(b[:runtime.Stack(b, true)]), "\n\n") {
		if strings.Contains(g, "sync.(*Mutex).Lock") && strings.Contains(g, name) {
			n++
		}
	}
	return n
}

// While git reads the diff, files, lines and the panel's ask wait for it and check does not;
// then all are answered from the one reading.
func TestAttackListsWhileTheDiffIsRead(t *testing.T) {
	inner := &fakeRepo{base: fakeBase, files: []anchor.File{changed()}, hold: make(chan struct{})}
	f := &lockedRepo{fakeRepo: inner}
	h := &host{o: Options{Repos: f, Writes: f, now: time.Now}}
	var wg sync.WaitGroup
	do := func(in string) {
		wg.Go(func() {
			if _, err := doIn(h, in); err != nil {
				t.Errorf("%s: %v", in, err)
			}
		})
	}
	release := sync.OnceFunc(func() { close(inner.hold) })
	defer wg.Wait()
	defer release()
	do(filesIn)
	await.Until(t, "git reads the diff", func() bool {
		inner.mu.Lock()
		defer inner.mu.Unlock()
		return inner.diffs == 1
	})
	check := `{"id":1,"cmd":"check","repo":"acme/api","pr":7,"places":[{"hash":"` + pathHash("a.go") + `","side":"R","line":1,"rows":[{"side":"R","line":1,"text":"one"},{"side":"R","line":2,"text":"new\u202e"}]}]}`
	if _, err := doIn(h, check); kindOf(err) != KindBusy {
		t.Errorf("check: %v", err)
	}
	const each = 8
	for i := range each {
		do(filesIn)
		do(linesIn("a.go", i))
		do(panelAsk("a.go", "R", 1, fakeBase, fakeHead, fmt.Sprintf("%032x", i)))
	}
	await.Until(t, "all wait for the diff", func() bool {
		return inMutex("chromehost.(*host).listed") == 2*each && inMutex("chromehost.(*host).ask") == each
	})
	release()
	wg.Wait()
	for range each {
		if _, err := doIn(h, check); err != nil {
			t.Errorf("check after: %v", err)
		}
		do(filesIn)
		do(linesIn("a.go", 0))
		wg.Wait() // none holds the diff when the next check comes
	}
	if inner.diffs != 1 || len(inner.started) != each || inner.takes != each {
		t.Errorf("git %d times, %d threads, %d counted", inner.diffs, len(inner.started), inner.takes)
	}
}
