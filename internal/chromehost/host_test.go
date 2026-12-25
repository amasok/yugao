package chromehost

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/anchor"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
	"github.com/amasok/yugao/internal/testguard"
	"github.com/amasok/yugao/internal/testsupport/await"
)

func TestMain(m *testing.M) { testguard.Main(m) }

// fakeRepo is acme/api, with the pull request #7 only.
type fakeRepo struct {
	mu       sync.Mutex
	files    []anchor.File
	messages []readmodel.Message
	threads  []readmodel.Thread
	said     map[string]app.MarkedSaying
	diffs    int
	hold     chan struct{} // RawDiff waits for it
	started  []app.CommentInput
	readOnly bool
	takes    int
	base     string // the diff's base ("": "b")
	prErr    error  // ChangeOfPR's
	readErr  error  // Read's
}

const fakeHead = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"

func (f *fakeRepo) baseOID() string {
	if f.base == "" {
		return "b"
	}
	return f.base
}

func (f *fakeRepo) Read(_ context.Context, repo string, fn func(Reader) error) error {
	if !strings.EqualFold(repo, "acme/api") {
		return refuse(KindNotRegistered)
	}
	if f.readErr != nil {
		return f.readErr
	}
	return fn(f)
}

func (f *fakeRepo) Write(_ context.Context, _, _ string, fn func(Writer) error) error { return fn(f) }
func (f *fakeRepo) Take() error                                                       { f.takes++; return nil }

func (f *fakeRepo) ChangeOfPR(_ context.Context, _ string, n int) (app.PRChange, error) {
	if n != 7 {
		return app.PRChange{}, app.ErrChangeNotFound
	}
	if f.prErr != nil {
		return app.PRChange{}, f.prErr
	}
	return app.PRChange{ID: "ch_1", ReadOnly: f.readOnly}, nil
}

func (f *fakeRepo) Summary(context.Context, actor.Actor, string) (readmodel.ChangeSummary, error) {
	return readmodel.ChangeSummary{BaseOID: f.baseOID(), HeadOID: fakeHead}, nil
}

func (f *fakeRepo) Threads(context.Context, actor.Actor, string, app.ThreadFilter) ([]readmodel.Thread, error) {
	return f.threads, nil
}

// Messages gives two at a time, as the store does of a long conversation.
func (f *fakeRepo) Messages(_ context.Context, _ actor.Actor, _, after string) (readmodel.Messages, error) {
	ms := f.messages
	for i, m := range ms {
		if m.ID == after {
			ms = ms[i+1:]
			break
		}
	}
	if len(ms) > 2 {
		return readmodel.Messages{Messages: ms[:2], More: true}, nil
	}
	return readmodel.Messages{Messages: ms}, nil
}

func (f *fakeRepo) ChangeWatchers(context.Context, string) (readmodel.ChangeWatchers, error) {
	return readmodel.ChangeWatchers{}, nil
}

func (f *fakeRepo) SaidWithMark(_ context.Context, by actor.Actor, _, mark string) (app.MarkedSaying, bool, error) {
	m, ok := f.said[mark]
	return m, ok && by == actor.UserChrome, nil
}
func (f *fakeRepo) Version(context.Context) (string, error) { return "1", nil }

func (f *fakeRepo) RawDiff(context.Context, string) (app.RawDiff, error) {
	f.mu.Lock()
	f.diffs++
	f.mu.Unlock()
	if f.hold != nil {
		<-f.hold
	}
	return app.RawDiff{BaseOID: f.baseOID(), HeadOID: fakeHead, Files: f.files}, nil
}

func (f *fakeRepo) StartThread(_ context.Context, by actor.Actor, in app.CommentInput) (review.Thread, review.Message, error) {
	f.started = append(f.started, in)
	return review.Thread{ID: "th_1"}, review.Message{ID: "msg_1", Author: by}, nil
}

func (f *fakeRepo) Say(context.Context, actor.Actor, app.SayInput) (review.Message, error) {
	return review.Message{ID: "msg_2"}, nil
}

func frame(s string) string {
	return string(binary.NativeEndian.AppendUint32(nil, uint32(len(s)))) + s
}

// answers is the host's output, which tells of each message (writeFrame writes one at once).
type answers struct {
	bytes.Buffer
	wrote chan struct{}
}

func (a *answers) Write(b []byte) (int, error) {
	n, err := a.Buffer.Write(b)
	a.wrote <- struct{}{}
	return n, err
}

// framesIn is how many whole messages in has.
func framesIn(in string) int {
	n := 0
	for r := strings.NewReader(in); r.Len() > 0; n++ {
		var h [4]byte
		if _, err := io.ReadFull(r, h[:]); err != nil {
			break
		}
		size := int64(binary.NativeEndian.Uint32(h[:]))
		if size > int64(r.Len()) {
			break
		}
		r.Seek(size, io.SeekCurrent)
	}
	return n
}

// runHost gives the host in and returns what it wrote, message by message.
func runHost(t *testing.T, f *fakeRepo, in string) ([]string, error) {
	t.Helper()
	out := answers{wrote: make(chan struct{}, 1024)}
	// The input stays open until the answers are out: a closed one stops what runs.
	r, w := io.Pipe()
	ended := make(chan struct{})
	go func() {
		defer w.Close()
		io.WriteString(w, in)
		for range framesIn(in) {
			select {
			case <-out.wrote:
			case <-ended:
				return
			case <-time.After(time.Minute):
				return
			}
		}
	}()
	err := Run(context.Background(), Options{In: r, Out: &out, Version: "1", Repos: f, Writes: f})
	close(ended)
	r.Close()
	var got []string
	for out.Len() > 0 {
		b, err := readBig(&out)
		if err != nil {
			t.Fatalf("the output is not framed: %v", err)
		}
		got = append(got, b)
	}
	return got, err
}

func readBig(r io.Reader) (string, error) {
	var h [4]byte
	if _, err := io.ReadFull(r, h[:]); err != nil {
		return "", err
	}
	b := make([]byte, binary.NativeEndian.Uint32(h[:]))
	_, err := io.ReadFull(r, b)
	return string(b), err
}

func one(t *testing.T, f *fakeRepo, in string) string {
	t.Helper()
	got, err := runHost(t, f, frame(in))
	if err != nil || len(got) != 1 {
		t.Fatalf("%s: %q %v", in, got, err)
	}
	return got[0]
}

func TestCheckArgs(t *testing.T) {
	if err := CheckArgs([]string{Origin}); err != nil {
		t.Errorf("Chrome's own: %v", err)
	}
	for _, args := range [][]string{nil, {""}, {strings.TrimSuffix(Origin, "/")}, {"chrome-extension://" + strings.Repeat("a", 32) + "/"},
		{Origin, "x"}, {"x", Origin}, {Origin + "x"}, {strings.ToUpper(Origin)}, {"--help"}} {
		if err := CheckArgs(args); !errors.Is(err, ErrNotExtension) {
			t.Errorf("%q: %v", args, err)
		}
	}
}

func TestFrames(t *testing.T) {
	hello := func(pad int) string {
		return `{"id":1,"cmd":"hello","version":"1"` + strings.Repeat(" ", pad) + `}`
	}
	full := hello(maxIn - len(hello(0)))
	if got := one(t, &fakeRepo{}, full); got != `{"id":1,"result":{"version":"1","match":true}}` {
		t.Errorf("of the largest size: %s", got)
	}
	for name, c := range map[string]struct {
		in   string
		want error
	}{
		"nothing":        {"", nil},
		"over the limit": {frame(full + " "), errFrameTooLarge},
		"a false length": {"\xff\xff\xff\xff{}", errFrameTooLarge},
		"cut length":     {"\x01\x00", errFrameCut},
		"cut message":    {frame("{}")[:5], errFrameCut},
	} {
		got, err := runHost(t, &fakeRepo{}, c.in)
		if !errors.Is(err, c.want) || c.want == nil && err != nil || len(got) != 0 {
			t.Errorf("%s: %q %v", name, got, err)
		}
	}
}

func TestBadRequests(t *testing.T) {
	mark := strings.Repeat("a", 32)
	for in, id := range map[string]int{
		``: 0, `x`: 0, `[]`: 0, `null`: 0, `{}`: 0, `{"id":"1"}`: 0, `{"id":0,"cmd":"hello","version":"1"}`: 0, "{\"id\":1,\"cmd\":\"\xff\"}": 0,
		strings.Repeat("[", 60000):                                                                                0,
		`{"id":1}`:                                                                                                1,
		`{"id":1,"cmd":"approve"}`:                                                                                1,
		`{"id":1,"cmd":"hello"}`:                                                                                  1,
		`{"id":1,"cmd":"hello","version":"1"}{}`:                                                                  0,
		`{"id":1,"cmd":"hello","version":"1","repo":"acme/api"}`:                                                  1,
		`{"id":1,"cmd":"hello","Version":"1"}`:                                                                    1,
		`{"id":1,"cmd":"talks","repo":"acme/api","pr":0}`:                                                         1,
		`{"id":1,"cmd":"talks","repo":"","pr":7}`:                                                                 1,
		`{"id":1,"cmd":"talks","repo":"acme/api","pr":7.5}`:                                                       1,
		`{"id":1,"cmd":"read","repo":"acme/api","pr":7,"thread":"th_%"}`:                                          1,
		`{"id":1,"cmd":"read","repo":"acme/api","pr":7,"after":"x"}`:                                              1,
		`{"id":1,"cmd":"check","repo":"acme/api","pr":7,"places":[]}`:                                             1,
		`{"id":1,"cmd":"sent","repo":"acme/api","pr":7,"mark":"` + strings.ToUpper(mark) + `"}`:                   1,
		`{"id":1,"cmd":"say","repo":"acme/api","pr":7,"body":"x","mark":"a"}`:                                     1,
		`{"id":1,"cmd":"ask","repo":"acme/api","pr":7,"body":"x","mark":"` + mark + `"}`:                          1,
		`{"id":1,"cmd":"watch","prs":[` + strings.Repeat(`{"repo":"a/b","pr":1},`, 8) + `{"repo":"a/b","pr":1}]}`: 1,
	} {
		if got, want := one(t, &fakeRepo{}, in), fmt.Sprintf(`{"id":%d,"error":"bad_request"}`, id); got != want {
			t.Errorf("%.80s: %s", in, got)
		}
	}
	for _, body := range []string{"", " \n", strings.Repeat("a", maxBody+1)} {
		in := `{"id":1,"cmd":"say","repo":"acme/api","pr":7,"mark":"` + mark + `","body":` + string(mustJSON(body)) + `}`
		if got := one(t, &fakeRepo{}, in); got != `{"id":1,"error":"body"}` {
			t.Errorf("a body of %d: %s", len(body), got)
		}
	}
	in := `{"id":1,"cmd":"say","repo":"acme/api","pr":7,"mark":"` + mark + `","body":` + string(mustJSON(strings.Repeat("a", maxBody))) + `}`
	if got := one(t, &fakeRepo{}, in); got != `{"id":1,"result":{"message":"msg_2"}}` {
		t.Errorf("the longest body: %s", got)
	}
}

func mustJSON(v any) []byte {
	b, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return b
}

// A bad request does not stop the host, and each answer has its request's id.
func TestGoesOnAfterABadOne(t *testing.T) {
	got, err := runHost(t, &fakeRepo{}, frame(`x`)+frame(`{"id":5,"cmd":"hello","version":"2"}`))
	if err != nil || len(got) != 2 || !strings.Contains(strings.Join(got, "\n"), `{"id":5,"result":{"version":"1","match":false}}`) {
		t.Errorf("%q %v", got, err)
	}
}

func ctxLines(start int, texts ...string) []anchor.Line {
	var out []anchor.Line
	for i, s := range texts {
		out = append(out, anchor.Line{Kind: anchor.Context, Old: start + i, New: start + i, Text: s})
	}
	return out
}

func TestMatch(t *testing.T) {
	long := strings.Repeat("x", 5000)
	x := indexOf(app.RawDiff{HeadOID: "h", Files: []anchor.File{
		{Path: "a.go", Hunks: []anchor.Hunk{{Lines: append(ctxLines(1, "one", "\ttwo\r", "  "), anchor.Line{Kind: anchor.Del, Old: 4, Text: "gone"},
			anchor.Line{Kind: anchor.Add, New: 4, Text: "new"})}, {Lines: ctxLines(9, "bad \xff\xfe byte", long)}}},
		{Path: "x\u202e.go", Hunks: []anchor.Hunk{{Lines: ctxLines(1, "one")}}},
	}})
	rows := func(side string, line int, texts ...string) []row {
		var out []row
		for i, s := range texts {
			out = append(out, row{Side: side, Line: line + i, Text: s})
		}
		return out
	}
	for name, c := range map[string]struct {
		p    place
		want Kind
	}{
		"the same":                    {place{pathHash("a.go"), "R", 2, rows("R", 1, "one", "\ttwo", "")}, ""},
		"a newline and blanks":        {place{pathHash("a.go"), "R", 2, rows("R", 1, "one\n", "\ttwo\n", " \t")}, ""},
		"the first line":              {place{pathHash("a.go"), "R", 1, rows("R", 1, "one", "\ttwo")}, ""},
		"the line gone":               {place{pathHash("a.go"), "L", 4, rows("L", 3, "", "gone")}, ""},
		"a neighbour out of the hunk": {place{pathHash("a.go"), "R", 4, rows("R", 3, "", "new", "unfolded")}, ""},
		"bytes not UTF-8":             {place{pathHash("a.go"), "R", 9, rows("R", 9, "bad \uFFFD byte")}, KindNear},
		"no such file":                {place{pathHash("b.go"), "R", 1, rows("R", 1, "one")}, KindPath},
		"a path no thread may be on":  {place{pathHash("x\u202e.go"), "R", 1, rows("R", 1, "one")}, KindPath},
		"a line not in the diff":      {place{pathHash("a.go"), "R", 6, rows("R", 6, "one")}, KindOutside},
		"the text differs":            {place{pathHash("a.go"), "R", 1, rows("R", 1, "One", "\ttwo")}, KindText},
		"a neighbour's text differs":  {place{pathHash("a.go"), "R", 1, rows("R", 1, "one", "two")}, KindText},
		"blanks in front count":       {place{pathHash("a.go"), "R", 2, rows("R", 1, "one", "two", "")}, KindText},
		"a neighbour not sent":        {place{pathHash("a.go"), "R", 1, rows("R", 1, "one")}, KindNear},
		"the line itself not sent":    {place{pathHash("a.go"), "R", 1, rows("R", 2, "\ttwo")}, KindNear},
		"the other side's line":       {place{pathHash("a.go"), "L", 4, rows("L", 3, "", "new")}, KindText},
	} {
		if !c.p.valid() {
			t.Fatalf("%s: not of its form", name)
		}
		path, err := x.match(c.p)
		if c.want == "" && (err != nil || path != "a.go") || c.want != "" && (err == nil || refusalOf(err).Kind != c.want || path != "") {
			t.Errorf("%s: %q %v, want %q", name, path, err, c.want)
		}
	}
	cut := place{pathHash("a.go"), "R", 9, []row{{"R", 9, "bad \uFFFD\uFFFD byte", false}, {"R", 10, long[:maxRowText], true}}}
	if _, err := x.match(cut); err != nil || !cut.valid() {
		t.Errorf("a long line cut: %v", err)
	}
	cut.Rows[1].Cut = false
	if _, err := x.match(cut); err == nil {
		t.Error("a part of a line, not said to be cut, matched")
	}
}

func TestPlaceForm(t *testing.T) {
	good := func() place {
		return place{pathHash("a"), "R", 5, []row{{"R", 4, "", false}, {"R", 5, "", false}, {"R", 6, "", false}}}
	}
	if !good().valid() {
		t.Fatal("a good one")
	}
	for name, change := range map[string]func(p *place){
		"a short hash":     func(p *place) { p.Hash = p.Hash[1:] },
		"capital letters":  func(p *place) { p.Hash = strings.ToUpper(p.Hash) },
		"another side":     func(p *place) { p.Side = "RIGHT" },
		"line 0":           func(p *place) { p.Line = 0 },
		"no rows":          func(p *place) { p.Rows = nil },
		"four rows":        func(p *place) { p.Rows = append(p.Rows, row{"R", 5, "", false}) },
		"a row twice":      func(p *place) { p.Rows[0].Line = 5 },
		"a row far away":   func(p *place) { p.Rows[0].Line = 3 },
		"the other side's": func(p *place) { p.Rows[0].Side = "L" },
		"a long text":      func(p *place) { p.Rows[0].Text = strings.Repeat("a", maxRowText+1) },
		"cut but short":    func(p *place) { p.Rows[1].Cut = true },
	} {
		p := good()
		change(&p)
		if p.valid() {
			t.Errorf("%s is taken", name)
		}
	}
}

func checkIn(id int) string {
	return frame(fmt.Sprintf(`{"id":%d,"cmd":"check","repo":"acme/api","pr":7,"places":[{"hash":"%s","side":"R","line":1,"rows":[{"side":"R","line":1,"text":"one"}]}]}`, id, pathHash("a.go")))
}

func oneFile() []anchor.File {
	return []anchor.File{{Path: "a.go", Hunks: []anchor.Hunk{{Lines: ctxLines(1, "one")}}}}
}

// One check at a time; the diff of the same base and head is read by git once; 60 a minute.
func TestCheckBounds(t *testing.T) {
	f := &fakeRepo{files: oneFile(), hold: make(chan struct{})}
	h := &host{o: Options{Repos: f, now: time.Now}}
	do := func() error {
		q, err := parse([]byte(checkIn(1)[4:]))
		if err != nil {
			t.Fatal(err)
		}
		_, err = h.do(context.Background(), q)
		return err
	}
	first := make(chan error, 1)
	go func() { first <- do() }()
	await.Until(t, "the first check reading the diff", func() bool {
		f.mu.Lock()
		defer f.mu.Unlock()
		return f.diffs == 1
	})
	if err := do(); err == nil || refusalOf(err).Kind != KindBusy {
		t.Errorf("two at once: %v", err)
	}
	close(f.hold)
	if err := <-first; err != nil {
		t.Fatal(err)
	}
	for i := 2; i < checksPerMinute; i++ {
		if err := do(); err != nil {
			t.Fatalf("check %d: %v", i, err)
		}
	}
	if err := do(); err == nil || refusalOf(err).Kind != KindRate || refusalOf(err).RetryAfter <= 0 {
		t.Errorf("the 61st: %v", err)
	}
	if f.diffs != 1 {
		t.Errorf("git read the diff %d times", f.diffs)
	}
	h.o.now = func() time.Time { return time.Now().Add(time.Minute) }
	if err := do(); err != nil {
		t.Errorf("a minute later: %v", err)
	}
}

// readCount counts the stores' readings.
type readCount struct {
	*fakeRepo
	n atomic.Int64
}

func (r *readCount) Read(ctx context.Context, repo string, fn func(Reader) error) error {
	r.n.Add(1)
	return r.fakeRepo.Read(ctx, repo, fn)
}

// Of two lists sent one right after the other, the later is watched.
func TestWatchTheLaterList(t *testing.T) { synctest.Test(t, watchTheLaterList) }

func watchTheLaterList(t *testing.T) {
	f := &readCount{fakeRepo: &fakeRepo{}}
	s := startSession(t, Options{Version: "1", Repos: f, Writes: f, tick: time.Millisecond})
	for i := range 100 {
		s.send(`{"id":1,"cmd":"watch","prs":[{"repo":"acme/api","pr":7}]}`)
		s.send(`{"id":2,"cmd":"watch","prs":[]}`)
		s.next()
		s.next()
		synctest.Wait() // a look begun before ends
		was := f.n.Load()
		synctest.Sleep(10 * time.Millisecond)
		if now := f.n.Load(); now != was {
			t.Fatalf("time %d: the list before is watched: %d readings, then %d", i, was, now)
		}
	}
}

// Of the page's words nothing is written: the path is the local one, the body the user's.
func TestAskWritesTheUsersWordsOnly(t *testing.T) {
	f := &fakeRepo{files: oneFile()}
	in := func(mark string) string {
		return `{"id":1,"cmd":"ask","repo":"acme/api","pr":7,"head_oid":"` + strings.Repeat("a", 40) + `","body":"why?","mark":"` + mark +
			`","place":{"hash":"` + pathHash("a.go") + `","side":"R","line":1,"rows":[{"side":"R","line":1,"text":"one"}]}}`
	}
	m := strings.Repeat("a", 32)
	if got := one(t, f, in(m)); got != `{"id":1,"result":{"thread":"th_1","message":"msg_1"}}` {
		t.Fatal(got)
	}
	want := app.CommentInput{Change: "ch_1", Path: "a.go", Side: "RIGHT", Line: 1, HeadOID: strings.Repeat("a", 40), Body: "why?", Mark: m}
	if len(f.started) != 1 || fmt.Sprintf("%+v", f.started[0]) != fmt.Sprintf("%+v", want) || f.takes != 1 {
		t.Errorf("wrote %+v, counted %d", f.started, f.takes)
	}
	// A mark used on another file's line.
	f.said = map[string]app.MarkedSaying{m: {Message: "msg_1", Thread: "th_1", Anchor: &anchor.Anchor{Path: "b.go"}}}
	if got := one(t, f, in(m)); got != `{"id":1,"error":"mark_used"}` {
		t.Error(got)
	}
	f.readOnly = true
	if got := one(t, f, in(strings.Repeat("b", 32))); got != `{"id":1,"error":"closed"}` || f.takes != 1 {
		t.Errorf("%s, counted %d", got, f.takes)
	}
}

func say(id, thread, author, kind, body string, at int) readmodel.Message {
	return readmodel.Message{ID: id, Thread: thread, Author: termsafe.TextOf(author), AuthorKind: kind, Kind: "say", Body: termsafe.TextOf(body),
		CreatedAt: time.Unix(int64(at), 0).UTC()}
}

// Every message is read, though the store gives a part at a time, in the order said; the
// answer is cut at 900 KiB and goes on after the last item.
func TestReadLong(t *testing.T) {
	f := &fakeRepo{}
	id := func(i int) string { return review.PrefixMessage + fmt.Sprintf("%026d", i) }
	big := strings.Repeat("<", 200<<10) // one byte each, not escaped
	for i := range 9 {
		f.messages = append(f.messages, say(id(i), "", "user:chrome", "user", big, i))
	}
	var got []string
	for after := ""; ; {
		in := `{"id":1,"cmd":"read","repo":"acme/api","pr":7,"after":"` + after + `"}`
		s := one(t, f, in)
		if len(s) > maxOut {
			t.Fatalf("an answer of %d bytes", len(s))
		}
		var a struct{ Result readResult }
		if err := json.Unmarshal([]byte(s), &a); err != nil {
			t.Fatal(err)
		}
		for _, it := range a.Result.Items {
			got = append(got, it.ID)
		}
		if !a.Result.More {
			break
		}
		after = got[len(got)-1]
	}
	if len(got) != 9 || got[8] != id(8) {
		t.Errorf("read %v", got)
	}
	if s := one(t, f, `{"id":1,"cmd":"read","repo":"acme/api","pr":7,"after":"`+id(99)+`"}`); s != `{"id":1,"error":"no_item"}` {
		t.Error(s)
	}
}

// The list holds the talks, not GitHub's threads nor line drafts, and is cut to one message
// with the resolved ones left out first.
func TestTalksList(t *testing.T) {
	f := &fakeRepo{}
	pad := strings.Repeat("p", 4000)
	for i := range 400 {
		id := fmt.Sprintf("th_%03d", i)
		stage := "open"
		if i%2 == 0 {
			stage = "resolved"
		}
		f.threads = append(f.threads, readmodel.Thread{ID: id, Stage: stage, Messages: 1, Reached: true,
			Anchor: &readmodel.Anchor{Path: termsafe.PathText(pad), Side: "LEFT", Line: 1, Outdated: true}})
		f.messages = append(f.messages, say(fmt.Sprintf("m%03d", i), id, "user:chrome", "user", "a\nb", i))
	}
	f.threads = append(f.threads, readmodel.Thread{ID: "th_gh", Stage: "open", Reached: true, Comments: []readmodel.Comment{{ID: "cm_1", External: true, Body: "x"}}},
		readmodel.Thread{ID: "th_draft", Stage: "open", Comments: []readmodel.Comment{{ID: "cm_2", Draft: true, Body: "x"}}})
	s := one(t, f, `{"id":1,"cmd":"talks","repo":"acme/api","pr":7}`)
	var a struct{ Result talksResult }
	if err := json.Unmarshal([]byte(s), &a); err != nil {
		t.Fatal(err)
	}
	open := 0
	for _, x := range a.Result.Talks {
		if x.Thread == "th_gh" || x.Thread == "th_draft" {
			t.Errorf("%s is in the list", x.Thread)
		}
		if x.State == "open" {
			open++
		}
	}
	if len(s) > maxOut || !a.Result.More || open != 200 || len(a.Result.Talks) <= 200 {
		t.Errorf("%d bytes, more %v, %d open of %d", len(s), a.Result.More, open, len(a.Result.Talks))
	}
	if x := a.Result.Talks[0]; x.First != "a b" || x.Hash != "" || !x.Outdated || x.Side != "L" || x.Local {
		t.Errorf("a talk: first %q hash %q outdated %v side %s", x.First, x.Hash, x.Outdated, x.Side)
	}
}

// A word on a line but on no thread tells the line it was about; one on a thread does not.
func TestReadWholeTellsTheLine(t *testing.T) {
	f := &fakeRepo{threads: []readmodel.Thread{{ID: "th_1", Stage: "open", Messages: 1, Reached: true}}}
	onLine := say("m1", "", "user:tui", "user", "why?", 1)
	onLine.Path, onLine.Line = termsafe.PathText("a/b.go"), 14
	inThread := say("m2", "th_1", "user:tui", "user", "here?", 2)
	inThread.Path, inThread.Line = termsafe.PathText("a/b.go"), 15
	f.messages = []readmodel.Message{onLine, inThread, say("m3", "", "agent:cli", "agent", "so", 3)}
	ths, _ := f.Threads(context.Background(), "", "", app.ThreadFilter{})
	its := itemsByThread(f.messages, ths)
	if w := its[""]; len(w) != 2 || w[0].Path != "a/b.go" || w[0].Line != 14 || w[1].Path != "" || w[1].Line != 0 {
		t.Errorf("the whole change's = %+v", w)
	}
	if x := its["th_1"]; len(x) != 1 || x[0].Path != "" || x[0].Line != 0 {
		t.Errorf("the thread's = %+v", x)
	}
}

// The version of a yugao go install built is taken.
func TestHelloLongVersion(t *testing.T) {
	v := "0.23.1-0.20261224051838-f562acc16969+dirty (commit f562acc16969, 2026-12-24T05:18:38Z)"
	if got := one(t, &fakeRepo{}, `{"id":1,"cmd":"hello","version":"`+v+`"}`); got != `{"id":1,"result":{"version":"1","match":false}}` {
		t.Errorf("hello = %s", got)
	}
}

// An error nobody expected goes out as a kind alone.
func TestErrorsHoldNoWords(t *testing.T) {
	if k := refusalOf(errors.New("/home/someone/secret")).Kind; k != KindFailed {
		t.Errorf("kind = %s", k)
	}
	if k := refusalOf(fmt.Errorf("x: %w", &app.InputError{Field: "thread", Err: app.ErrThreadNotFound})).Kind; k != KindNoThread {
		t.Errorf("a thread not found = %s", k)
	}
}
