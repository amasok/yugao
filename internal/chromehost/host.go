package chromehost

import (
	"context"
	"errors"
	"io"
	"math"
	"sync"
	"time"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/ratewindow"
	"github.com/amasok/yugao/internal/readmodel"
)

// Reader are the reads of one registered repository: its store opened only to read, no git
// run.
type Reader interface {
	ChangeOfPR(ctx context.Context, repo string, number int) (app.PRChange, error)
	Summary(ctx context.Context, viewer actor.Actor, changeRef string) (readmodel.ChangeSummary, error)
	Threads(ctx context.Context, viewer actor.Actor, changeRef string, f app.ThreadFilter) ([]readmodel.Thread, error)
	Messages(ctx context.Context, viewer actor.Actor, changeRef, after string) (readmodel.Messages, error)
	ChangeWatchers(ctx context.Context, changeRef string) (readmodel.ChangeWatchers, error)
	SaidWithMark(ctx context.Context, by actor.Actor, changeRef, mark string) (app.MarkedSaying, bool, error)
	// Version changes when anyone wrote the store, or it is another store than before.
	Version(ctx context.Context) (string, error)
}

// Writer are the diff and the two writes of one repository, opened with git's checks.
type Writer interface {
	RawDiff(ctx context.Context, changeRef string) (app.RawDiff, error)
	StartThread(ctx context.Context, by actor.Actor, in app.CommentInput) (review.Thread, review.Message, error)
	Say(ctx context.Context, by actor.Actor, in app.SayInput) (review.Message, error)
}

// Repos are the registered repositories by owner/name. Neither makes nor migrates a store.
// Their own refusals are a *Refusal (not registered, the store's version, not opened); fn's
// error is given back as it is, but for the store's version found in it.
type Repos interface {
	Read(ctx context.Context, repo string, fn func(Reader) error) error
	// Write opens the repository where the change of id may be read by git and written.
	Write(ctx context.Context, repo, change string, fn func(Writer) error) error
}

// Limiter counts the writes of every host of this computer: nil when one more may be made
// now (it is counted), else a Refusal.
type Limiter interface{ Take() error }

// Options are what Run works with.
type Options struct {
	In  io.Reader
	Out io.Writer
	// Version is this yugao's, which the extension's must be: install puts it in there.
	Version string
	Repos   Repos
	Writes  Limiter

	// tick is how often the stores watched are looked at (0: a second), and every other time
	// who watches them.
	tick time.Duration
	now  func() time.Time
}

var (
	tOnlyExtension = i18n.New("yugao chrome host は、Chrome が yugao の拡張のために動かすものです。人が打つ命令ではありません",
		"yugao chrome host is run by Chrome for yugao's extension; it is not a command to type")
	// ErrNotExtension is a start that is not Chrome's for the one extension taken.
	ErrNotExtension = i18n.Errorf(tOnlyExtension)
)

// CheckArgs is nil when args are what Chrome starts the host with for the one extension: its
// origin, alone. Nothing is read before.
func CheckArgs(args []string) error {
	if len(args) != 1 || args[0] != Origin {
		return ErrNotExtension
	}
	return nil
}

// The bounds of what runs (design-bridge.md 2 章).
const (
	maxAtOnce       = 16 // commands running at once
	checksPerMinute = 60
	listsPerMinute  = 120 // files and lines together, apart from the checks
	keptDiffs       = 4
	envelope        = 512 // room for what is around a result in one message
)

type host struct {
	o   Options
	out sync.Mutex // the output: one message at a time

	checking sync.Mutex // a check runs (the diffs too)
	checks   ratewindow.Window
	lists    ratewindow.Window // files and lines

	diffs []keptDiff // the newest last; under checking

	watched watchList
}

type keptDiff struct {
	repo, change, base, head string
	x                        *diffIndex
}

// Run answers the extension until the input is closed (nil), or a message cannot be read (its
// error: too large, cut). What still runs then is stopped before Run returns.
func Run(ctx context.Context, o Options) error {
	if o.tick <= 0 {
		o.tick = time.Second
	}
	if o.now == nil {
		o.now = time.Now
	}
	h := &host{o: o}
	ctx, cancel := context.WithCancel(ctx)
	var wg sync.WaitGroup
	defer wg.Wait()
	defer cancel()
	// A failure to write is the other end gone: nothing more is done.
	dead := make(chan error, 1)
	fail := func(err error) {
		if err != nil {
			select {
			case dead <- err:
			default:
			}
			cancel()
		}
	}
	wg.Go(func() { fail(h.poll(ctx)) })

	frames := make(chan []byte)
	ended := make(chan error, 1)
	// Not waited for: a read of the standard input cannot be stopped.
	go func() {
		for {
			b, err := readFrame(o.In)
			if err != nil {
				ended <- err
				return
			}
			select {
			case frames <- b:
			case <-ctx.Done():
				return
			}
		}
	}()
	slots := make(chan struct{}, maxAtOnce)
	for {
		select {
		case <-ctx.Done():
			select {
			case err := <-dead:
				return err
			default:
				return ctx.Err()
			}
		case err := <-ended:
			if errors.Is(err, io.EOF) {
				return nil
			}
			return err
		case b := <-frames:
			select {
			case slots <- struct{}{}:
			case <-ctx.Done():
				continue
			}
			q, err := parse(b)
			if err == nil && q.Cmd == "watch" {
				// Here, not with the answer: of two lists the later one stays.
				h.watched.set(q.PRs)
			}
			wg.Go(func() {
				defer func() { <-slots }()
				fail(h.answer(ctx, q, err))
			})
		}
	}
}

// response is the answer to the request of ID: Result, or Error (a Kind).
type response struct {
	ID         int64 `json:"id"`
	Result     any   `json:"result,omitempty"`
	Error      Kind  `json:"error,omitempty"`
	RetryAfter int   `json:"retry_after,omitempty"` // seconds, of rate
}

// answer does q (or refuses it, for parse's err) and sends its answer. The error is the
// output's.
func (h *host) answer(ctx context.Context, q request, err error) error {
	res := response{ID: q.ID}
	if err == nil {
		res.Result, err = h.do(ctx, q)
	}
	if ctx.Err() != nil {
		return nil // the other end is gone
	}
	if err != nil {
		res.Result = nil
		r := refusalOf(err)
		res.Error, res.RetryAfter = r.Kind, int(math.Ceil(r.RetryAfter.Seconds()))
	}
	return h.send(res)
}

func (h *host) send(v any) error {
	b, err := encode(v)
	if err == nil && len(b) > maxOut {
		err = refuse(KindFailed)
	}
	if err != nil {
		r, ok := v.(response)
		if !ok {
			return nil
		}
		if b, err = encode(response{ID: r.ID, Error: KindFailed}); err != nil {
			return err
		}
	}
	h.out.Lock()
	defer h.out.Unlock()
	return writeFrame(h.o.Out, b)
}

func (h *host) do(ctx context.Context, q request) (any, error) {
	switch q.Cmd {
	case "hello":
		return struct {
			Version string `json:"version"`
			Match   bool   `json:"match"`
		}{h.o.Version, q.Version == h.o.Version}, nil
	case "talks":
		return h.talks(ctx, q)
	case "check":
		return h.check(ctx, q)
	case "read":
		return h.read(ctx, q)
	case "files":
		return h.files(ctx, q)
	case "lines":
		return h.lines(ctx, q)
	case "ask":
		return h.ask(ctx, q)
	case "say":
		return h.say(ctx, q)
	case "sent":
		return h.sent(ctx, q)
	case "watch":
		// Run set the list.
		prs := map[prRef]bool{}
		for _, p := range q.PRs {
			prs[p.key()] = true
		}
		return struct {
			Watching int `json:"watching"`
		}{len(prs)}, nil
	}
	return nil, refuse(KindBadRequest)
}

// readPR runs fn on the change of the pull request q names.
func (h *host) readPR(ctx context.Context, repo string, pr int, fn func(Reader, app.PRChange) error) error {
	return h.o.Repos.Read(ctx, repo, func(r Reader) error {
		c, err := r.ChangeOfPR(ctx, repo, pr)
		if err != nil {
			return err
		}
		return fn(r, c)
	})
}

func (h *host) talks(ctx context.Context, q request) (any, error) {
	var out talksResult
	err := h.readPR(ctx, q.Repo, q.PR, func(r Reader, c app.PRChange) (err error) {
		out, err = seePR(ctx, r, c)
		return err
	})
	h.watched.saw(prRef{q.Repo, q.PR}, signOf(out, err))
	if err != nil {
		return nil, err
	}
	return out, out.fit(maxOut - envelope)
}

// seePR is all talks gives of the change c.
func seePR(ctx context.Context, r Reader, c app.PRChange) (talksResult, error) {
	out, err := talksOf(ctx, r, c)
	if err != nil {
		return out, err
	}
	out.Watch, err = watchOf(ctx, r, string(c.ID))
	return out, err
}

func (h *host) read(ctx context.Context, q request) (any, error) {
	var out readResult
	err := h.readPR(ctx, q.Repo, q.PR, func(r Reader, c app.PRChange) (err error) {
		out, err = readTalk(ctx, r, string(c.ID), q.Thread, q.After, maxOut-envelope)
		return err
	})
	return out, err
}

// written is where a message sent is.
type written struct {
	Thread  string `json:"thread,omitempty"`
	Message string `json:"message"`
}

func (h *host) sent(ctx context.Context, q request) (any, error) {
	var out struct {
		Sent bool `json:"sent"`
		written
	}
	err := h.readPR(ctx, q.Repo, q.PR, func(r Reader, c app.PRChange) error {
		m, ok, err := r.SaidWithMark(ctx, actor.UserChrome, string(c.ID), q.Mark)
		if ok {
			out.Sent, out.written = true, written{Thread: string(m.Thread), Message: m.Message}
		}
		return err
	})
	return out, err
}

// before reads the change of q's pull request and what was sent on it with q's mark.
func (h *host) before(ctx context.Context, q request) (c app.PRChange, was app.MarkedSaying, sent bool, err error) {
	err = h.readPR(ctx, q.Repo, q.PR, func(r Reader, pc app.PRChange) (err error) {
		c = pc
		was, sent, err = r.SaidWithMark(ctx, actor.UserChrome, string(c.ID), q.Mark)
		return err
	})
	if err == nil && !sent && c.ReadOnly {
		err = refuse(KindClosed)
	}
	return c, was, sent, err
}

func (h *host) say(ctx context.Context, q request) (any, error) {
	c, _, sent, err := h.before(ctx, q)
	if err != nil {
		return nil, err
	}
	if !sent {
		if err := h.o.Writes.Take(); err != nil {
			return nil, err
		}
	}
	var out written
	err = h.o.Repos.Write(ctx, q.Repo, string(c.ID), func(w Writer) error {
		m, err := w.Say(ctx, actor.UserChrome, app.SayInput{Change: string(c.ID), Thread: q.Thread, Body: q.Body, Mark: q.Mark})
		out = written{Thread: string(m.ThreadID), Message: m.ID}
		return err
	})
	return out, err
}

// ask starts a talk on a line, once the line is checked with the local diff again: by the
// page's lines (the flower), or by the version of the diff it was chosen in (the panel, which
// sends base_oid and no lines). The words written are the user's alone: nothing of the page's
// text goes on.
func (h *host) ask(ctx context.Context, q request) (any, error) {
	c, was, sent, err := h.before(ctx, q)
	if err != nil {
		return nil, err
	}
	in := app.CommentInput{Change: string(c.ID), Side: string(q.Place.side()), Line: q.Place.Line, Body: q.Body, Mark: q.Mark}
	if sent {
		// Written before, whatever became of the diff since: StartThread compares the rest and
		// gives it back.
		if was.Anchor == nil || pathHash(was.Anchor.Path) != q.Place.Hash {
			return nil, refuse(KindMarkUsed)
		}
		in.Path = was.Anchor.Path
	} else {
		h.checking.Lock()
		x, err := h.diffOf(ctx, q.Repo, string(c.ID))
		h.checking.Unlock()
		if err != nil {
			return nil, err
		}
		if x.head != q.HeadOID {
			return nil, refuse(KindMoved)
		}
		if q.BaseOID == "" {
			if in.Path, err = x.match(*q.Place); err != nil {
				return nil, err
			}
		} else {
			// A line chosen in the panel, among those lines gave of the diff of that base and
			// head: of the same diff it is the same line, and of another one nothing is known
			// (design.md 3.3).
			if x.base != q.BaseOID {
				return nil, refuse(KindMoved)
			}
			f, _, err := x.spot(*q.Place)
			if err != nil {
				return nil, err
			}
			in.Path = f.path
		}
		in.HeadOID = x.head
		if err := h.o.Writes.Take(); err != nil {
			return nil, err
		}
	}
	var out written
	err = h.o.Repos.Write(ctx, q.Repo, string(c.ID), func(w Writer) error {
		th, m, err := w.StartThread(ctx, actor.UserChrome, in)
		out = written{Thread: string(th.ID), Message: m.ID}
		return err
	})
	return out, err
}

// checked is what check says of one place: Path and HeadOID, or Refused.
type checked struct {
	Path    string `json:"path,omitempty"`
	HeadOID string `json:"head_oid,omitempty"`
	Refused Kind   `json:"refused,omitempty"`
}

func (h *host) check(ctx context.Context, q request) (any, error) {
	if err := h.takeCheck(); err != nil {
		return nil, err
	}
	if !h.checking.TryLock() {
		return nil, refuse(KindBusy)
	}
	defer h.checking.Unlock()
	var id string
	if err := h.readPR(ctx, q.Repo, q.PR, func(_ Reader, c app.PRChange) error {
		id = string(c.ID)
		return nil
	}); err != nil {
		return nil, err
	}
	x, err := h.diffOf(ctx, q.Repo, id)
	if err != nil {
		return nil, err
	}
	out := struct {
		Places []checked `json:"places"`
	}{make([]checked, 0, len(q.Places))}
	for _, p := range q.Places {
		path, err := x.match(p)
		if err != nil {
			out.Places = append(out.Places, checked{Refused: refusalOf(err).Kind})
			continue
		}
		out.Places = append(out.Places, checked{Path: path, HeadOID: x.head})
	}
	return out, nil
}

// takeCheck counts one check, unless there were checksPerMinute in the last minute.
func (h *host) takeCheck() error {
	if retry, ok := h.checks.Take(h.o.now(), ratewindow.Limit{N: checksPerMinute, Per: time.Minute}); !ok {
		return &Refusal{Kind: KindRate, RetryAfter: retry}
	}
	return nil
}

// listed is the diff of q's pull request for files and lines, which only the user's press in
// the panel asks for (ADR 0120 の 6): counted, refused for a closed pull request before git
// runs (nothing new is asked there), and waited for while another diff is read.
func (h *host) listed(ctx context.Context, q request) (*diffIndex, error) {
	if retry, ok := h.lists.Take(h.o.now(), ratewindow.Limit{N: listsPerMinute, Per: time.Minute}); !ok {
		return nil, &Refusal{Kind: KindRate, RetryAfter: retry}
	}
	var id string
	if err := h.readPR(ctx, q.Repo, q.PR, func(_ Reader, c app.PRChange) error {
		if c.ReadOnly {
			return refuse(KindClosed)
		}
		id = string(c.ID)
		return nil
	}); err != nil {
		return nil, err
	}
	h.checking.Lock()
	defer h.checking.Unlock()
	return h.diffOf(ctx, q.Repo, id)
}

func (h *host) files(ctx context.Context, q request) (any, error) {
	x, err := h.listed(ctx, q)
	if err != nil {
		return nil, err
	}
	return x.listFiles(maxOut - envelope)
}

// lines gives the lines of one file of the diff the panel shows: of another diff (its base
// or its head) nothing is given, so that a file is never read half of one and half of the
// next.
func (h *host) lines(ctx context.Context, q request) (any, error) {
	x, err := h.listed(ctx, q)
	if err != nil {
		return nil, err
	}
	if x.base != q.BaseOID || x.head != q.HeadOID {
		return nil, refuse(KindMoved)
	}
	f, err := x.file(q.Hash)
	if err != nil {
		return nil, err
	}
	return x.listLines(f, *q.From, maxOut-envelope)
}

// diffOf is the diff of the change id, read by git once while its base and head stay
// (h.checking is held).
func (h *host) diffOf(ctx context.Context, repo, id string) (*diffIndex, error) {
	var base, head string
	if err := h.o.Repos.Read(ctx, repo, func(r Reader) error {
		s, err := r.Summary(ctx, actor.UserChrome, id)
		base, head = s.BaseOID, s.HeadOID
		return err
	}); err != nil {
		return nil, err
	}
	repo = prRef{Repo: repo}.key().Repo
	for i, k := range h.diffs {
		if k.repo == repo && k.change == id && k.base == base && k.head == head {
			h.diffs = append(append(h.diffs[:i:i], h.diffs[i+1:]...), k)
			return k.x, nil
		}
	}
	var d app.RawDiff
	if err := h.o.Repos.Write(ctx, repo, id, func(w Writer) (err error) {
		d, err = w.RawDiff(ctx, id)
		return err
	}); err != nil {
		return nil, err
	}
	k := keptDiff{repo: repo, change: id, base: d.BaseOID, head: d.HeadOID, x: indexOf(d)}
	// Of the same change only the newest is of use.
	rest := []keptDiff{}
	for _, o := range h.diffs {
		if o.repo != repo || o.change != id {
			rest = append(rest, o)
		}
	}
	if len(rest) >= keptDiffs {
		rest = rest[len(rest)-keptDiffs+1:]
	}
	h.diffs = append(rest, k)
	return k.x, nil
}
