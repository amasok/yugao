package app

import (
	"context"
	"errors"
	"maps"
	"slices"
	"strconv"
	"time"

	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// Events reads the stores' events with a cursor (`yugao events`, MCP list_events; #197,
// openspec/changes/archive/2026-12-17-external-tools design.md 3 章・4 章). It only reads: the stores are
// opened only to read (never made or migrated), nothing is written, no git, no GitHub.
// A line names the registration's owner/name, the change's name and its pull request's
// number, kinds and counts: no text the store holds (7.1).
type Events struct {
	stores EventStores
	clock  Clock
	poll   time.Duration // how often a follow looks at the stores (1 second)
	reload time.Duration // how often a follow reads the registration again (10 seconds)
}

// EventStores are the stores a reading reads: the registration, or the one repository.
type EventStores interface {
	// Load is the stores in range now.
	Load(ctx context.Context) (EventStoreSet, error)
}

// EventStoreSet are the stores in range.
type EventStoreSet struct {
	// Entries are the stores to read, each of a registration's owner/name.
	Entries []EventEntry
	// Notes are about the registrations not read (registered twice, without owner/name,
	// not registered): one line each, words of a fixed set.
	Notes []termsafe.Text
	// Whole is whether Entries and Kept are the whole registration: a position of a cursor
	// whose store is neither is dropped (its repository was removed). Otherwise every
	// position not in range is carried as it is.
	Whole bool
	// Kept are the owner/names registered but not read (twice): their positions are carried.
	Kept []string
}

// EventEntry is one store in range.
type EventEntry struct {
	Scope string // the registration's owner/name
	// Open opens the store only to read. Its errors are *StoreStateError (a reason of a
	// fixed set, never a path) or ctx's.
	Open func(ctx context.Context) (EventSource, error)
}

// EventSource is one store opened to read.
type EventSource interface {
	// ReadEvents reads, in one read transaction, the store's epoch, its oldest and
	// greatest seq (from), then at most limit events after the seq from returns, and the
	// changes they name. A store of another version is a *StoreStateError.
	ReadEvents(ctx context.Context, limit int, from func(EventMeta) int64) (EventBatch, error)
	// DataVersion changes when another connection writes the store.
	DataVersion(ctx context.Context) (int64, error)
	// Replaced reports whether the store's file is no longer the one opened.
	Replaced() bool
	Close() error
}

// EventMeta is what tells where a store's events are.
type EventMeta struct {
	Epoch  string
	Oldest int64 // 0: no event kept
	Max    int64 // the greatest seq ever given (0: none)
}

// EventBatch is what ReadEvents read.
type EventBatch struct {
	EventMeta
	Events  []review.Event
	Last    int64 // the seq of the last row read (rows that do not read as events too)
	More    bool  // there are rows after Last
	Changes map[review.ChangeID]review.EventChange
}

// The bounds of a reading.
const (
	MaxEventLimit     = 10000 // one page of `yugao events` (store.MaxEventsRead)
	MaxEventWait      = 600 * time.Second
	eventPoll         = time.Second
	eventReload       = 10 * time.Second
	eventStoreTimeout = 5 * time.Second
)

var (
	errEventLimit = i18n.Errorf(tEventLimit)
	errEventWait  = i18n.Errorf(tEventWait)
)

// NewEvents reads the events of stores.
func NewEvents(stores EventStores, clock Clock) *Events {
	return &Events{stores: stores, clock: clock, poll: eventPoll, reload: eventReload}
}

// EventPage is what one reading gives.
type EventPage struct {
	// Lines are the gaps and the events, in order; each has the position after it.
	Lines []readmodel.EventLine
	// Cursor is the position after Lines (the last line's cursor, or where reading starts
	// when there is no line).
	Cursor string
	// Start is the position before Lines: where a reader that keeps none of them goes on.
	Start string
	// More is whether there are events after Cursor already.
	More bool
	// Notes are about the stores not read: one line each, the owner/name and a reason of a
	// fixed set. A follow tells each once, until it changes.
	Notes []termsafe.Text
}

// Read reads at most limit lines after since ("" now: then only the positions are read,
// every store at its end). A since not of the form is an InputError (field since) before
// anything is read.
func (e *Events) Read(ctx context.Context, since string, limit int) (EventPage, error) {
	r, err := e.reader(since, limit, false)
	if err != nil {
		return EventPage{}, err
	}
	defer r.close()
	return r.step(ctx, limit, false)
}

// Wait is Read that waits, at most timeout (0 to 600 seconds; 0 is Read), until there is a
// line after since. When none comes, the page has no line and the position read last.
func (e *Events) Wait(ctx context.Context, since string, limit int, timeout time.Duration) (EventPage, error) {
	if timeout < 0 || timeout > MaxEventWait {
		return EventPage{}, inputErr("wait_sec", errEventWait)
	}
	if timeout == 0 {
		return e.Read(ctx, since, limit)
	}
	f, err := e.Follow(since, limit)
	if err != nil {
		return EventPage{}, err
	}
	defer f.Stop()
	wctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	for {
		p, err := f.Next(wctx)
		if err != nil {
			if ctx.Err() != nil {
				return EventPage{}, ctx.Err()
			}
			if wctx.Err() != nil {
				return EventPage{Cursor: f.last, Start: f.last}, nil
			}
			return EventPage{}, err
		}
		if len(p.Lines) > 0 {
			return p, nil
		}
	}
}

// EventFollow reads the events as they come (`yugao events --follow`, design.md 3.4): the
// stores are kept open and looked at every second (data_version), opened again when their
// file was replaced or their version did not fit, and the registration is read again every
// 10 seconds.
type EventFollow struct {
	r     *eventReader
	limit int
	last  string // the cursor given last
	first bool
}

// Follow follows after since ("" now), at most limit lines a page.
func (e *Events) Follow(since string, limit int) (*EventFollow, error) {
	r, err := e.reader(since, limit, true)
	if err != nil {
		return nil, err
	}
	return &EventFollow{r: r, limit: limit, last: since, first: true}, nil
}

// Next is the next page: at once the first time; then when there are lines, notes, or a
// cursor other than the one given last (a store came or went). It ends with ctx's error.
func (f *EventFollow) Next(ctx context.Context) (EventPage, error) {
	for {
		p, err := f.r.step(ctx, f.limit, !f.first)
		if err != nil {
			return EventPage{}, err
		}
		first := f.first
		f.first = false
		if first || len(p.Lines) > 0 || len(p.Notes) > 0 || p.Cursor != f.last {
			f.last = p.Cursor
			return p, nil
		}
		if p.More {
			continue
		}
		t := time.NewTimer(f.r.e.poll)
		select {
		case <-ctx.Done():
			t.Stop()
			return EventPage{}, ctx.Err()
		case <-t.C:
		}
	}
}

// Cursor is the position given last.
func (f *EventFollow) Cursor() string { return f.last }

// Stop closes the stores kept open (not Close: a name of the user's use cases that the
// agents' entry points may not call, archtest's agentface).
func (f *EventFollow) Stop() { f.r.close() }

// eventReader is the positions and the stores of one reading or follow.
type eventReader struct {
	e      *Events
	keep   bool // keep the stores open between steps (a follow)
	cur    readmodel.Cursor
	set    EventStoreSet
	setAt  time.Time
	loaded bool
	open   map[string]*eventOpen // by key
	told   map[string]string     // the note last told, by key ("set" for the registration's)
}

type eventOpen struct {
	src   EventSource
	dv    int64
	dvOK  bool
	more  bool // the last read left events to read
	epoch string
}

func (e *Events) reader(since string, limit int, keep bool) (*eventReader, error) {
	if limit < 1 || limit > MaxEventLimit {
		return nil, inputErr("limit", errEventLimit)
	}
	cur := readmodel.Cursor{}
	if since != "" {
		c, err := readmodel.ParseCursor(since)
		if err != nil {
			return nil, inputErr("since", err)
		}
		cur = c
	}
	return &eventReader{e: e, keep: keep, cur: cur, open: map[string]*eventOpen{}, told: map[string]string{}}, nil
}

func (r *eventReader) close() {
	for k, o := range r.open {
		o.src.Close()
		delete(r.open, k)
	}
}

// storeRead is what was read of one store in a step.
type storeRead struct {
	key, scope string
	epoch      string
	base       int64 // the position the events are read after
	gap        bool  // a gap line comes first
	batch      EventBatch
	left       int // events read that did not go out (the page's limit)
}

// step reads once: the stores that may have changed when onlyChanged, else all.
func (r *eventReader) step(ctx context.Context, limit int, onlyChanged bool) (EventPage, error) {
	var page EventPage
	now := r.e.clock.Now()
	if !r.loaded || (r.keep && now.Sub(r.setAt) >= r.e.reload) {
		set, err := r.e.stores.Load(ctx)
		if err != nil {
			return EventPage{}, err
		}
		r.set, r.setAt, r.loaded = set, now, true
		onlyChanged = false
		page.Notes = append(page.Notes, r.tell("set", set.Notes)...)
	}
	entries := map[string]EventEntry{}
	for _, en := range r.set.Entries {
		k := readmodel.EventKey(en.Scope)
		if _, dup := entries[k]; dup {
			continue // two owner/names of one key (a chance of 1 in 2^32): the first is read
		}
		entries[k] = en
	}
	if r.set.Whole {
		kept := map[string]bool{}
		for _, s := range r.set.Kept {
			kept[readmodel.EventKey(s)] = true
		}
		for k := range r.cur {
			if _, ok := entries[k]; !ok && !kept[k] {
				delete(r.cur, k)
			}
		}
	}
	for k, o := range r.open {
		if _, ok := entries[k]; !ok {
			o.src.Close()
			delete(r.open, k)
		}
	}
	var reads []*storeRead
	for _, k := range slices.Sorted(maps.Keys(entries)) {
		en := entries[k]
		sr, note, err := r.readStore(ctx, k, en, limit, onlyChanged)
		if err != nil {
			return EventPage{}, err
		}
		if note != "" {
			page.Notes = append(page.Notes, r.tell(k, []termsafe.Text{termsafe.TextOf(tEventStoreNote.F(i18n.Default(),
				termsafe.Visible(en.Scope), note))})...)
		} else {
			delete(r.told, k)
		}
		if sr != nil {
			reads = append(reads, sr)
		}
	}
	// Positions that move without a line: stores new to the cursor (their end), and stores
	// whose rows after the position were none that read as events.
	for _, sr := range reads {
		if !sr.gap && len(sr.batch.Events) == 0 {
			r.cur[sr.key] = readmodel.CursorAt{Epoch: sr.epoch, Seq: max(sr.base, sr.batch.Last)}
		}
	}
	page.Cursor = r.cur.String()
	page.Start = page.Cursor
	lines := 0
	var live []*storeRead
	for _, sr := range reads {
		if !sr.gap {
			if len(sr.batch.Events) > 0 {
				live = append(live, sr)
			}
			continue
		}
		if lines >= limit {
			page.More = true
			continue
		}
		r.cur[sr.key] = readmodel.CursorAt{Epoch: sr.epoch, Seq: sr.base}
		page.Cursor = r.cur.String()
		page.Lines = append(page.Lines, readmodel.EventGapLine(sr.scope, page.Cursor, now))
		lines++
		if len(sr.batch.Events) > 0 {
			live = append(live, sr)
		} else {
			r.cur[sr.key] = readmodel.CursorAt{Epoch: sr.epoch, Seq: max(sr.base, sr.batch.Last)}
			page.Cursor = r.cur.String()
		}
	}
	// The k-way merge: each store's events in the order of seq, the heads compared by at,
	// then by key.
	heads := make([]int, len(live))
	for lines < limit {
		best := -1
		for i, sr := range live {
			if heads[i] >= len(sr.batch.Events) {
				continue
			}
			if best < 0 || eventBefore(sr.batch.Events[heads[i]], sr.key, live[best].batch.Events[heads[best]], live[best].key) {
				best = i
			}
		}
		if best < 0 {
			break
		}
		sr := live[best]
		ev := sr.batch.Events[heads[best]]
		heads[best]++
		seq := ev.Seq
		if heads[best] == len(sr.batch.Events) {
			seq = max(seq, sr.batch.Last) // rows after it that did not read as events
		}
		r.cur[sr.key] = readmodel.CursorAt{Epoch: sr.epoch, Seq: seq}
		page.Cursor = r.cur.String()
		page.Lines = append(page.Lines, eventLine(sr, ev, page.Cursor))
		lines++
	}
	for i, sr := range live {
		sr.left = len(sr.batch.Events) - heads[i]
	}
	for _, sr := range reads {
		// Not all of what was read went out (the gap line too), or the store has more.
		at := r.cur[sr.key]
		more := at.Epoch != sr.epoch || sr.left > 0 || sr.batch.More
		if o := r.open[sr.key]; o != nil {
			o.more = more
		}
		page.More = page.More || more
	}
	if !r.keep {
		r.close()
	}
	return page, nil
}

// readStore reads the store of key (nil when it is not read: its position is carried),
// with a note when it cannot be read ("" none). Only ctx's end is an error.
func (r *eventReader) readStore(ctx context.Context, key string, en EventEntry, limit int, onlyChanged bool) (*storeRead, string, error) {
	o := r.open[key]
	if o != nil && o.src.Replaced() {
		o.src.Close()
		delete(r.open, key)
		o = nil
	}
	sctx, cancel := context.WithTimeout(ctx, eventStoreTimeout)
	defer cancel()
	if o == nil {
		if en.Open == nil {
			return nil, tEventUnreadable.In(i18n.Default()), nil
		}
		src, err := en.Open(sctx)
		if err != nil {
			return nil, eventReason(ctx, err), ctx.Err()
		}
		o = &eventOpen{src: src}
		r.open[key] = o
		onlyChanged = false
	}
	if onlyChanged {
		if v, err := o.src.DataVersion(sctx); err == nil {
			same := o.dvOK && v == o.dv
			o.dv, o.dvOK = v, true
			if _, known := r.cur[key]; same && known && !o.more {
				return nil, "", nil
			}
		}
	} else if v, err := o.src.DataVersion(sctx); err == nil {
		o.dv, o.dvOK = v, true
	}
	sr := &storeRead{key: key, scope: en.Scope}
	b, err := o.src.ReadEvents(sctx, limit, func(m EventMeta) int64 {
		sr.epoch = m.Epoch
		sr.base, sr.gap = eventFrom(r.cur, key, m)
		return sr.base
	})
	if err != nil {
		// Opened again at the next step (a version that fits by then is read).
		o.src.Close()
		delete(r.open, key)
		return nil, eventReason(ctx, err), ctx.Err()
	}
	if !readmodel.ValidEpoch(sr.epoch) {
		o.src.Close()
		delete(r.open, key)
		return nil, tEventUnreadable.In(i18n.Default()), nil
	}
	sr.batch = b
	return sr, "", nil
}

// eventFrom is where store key is read from, its meta m, and whether events were lost
// (design.md 3.3): the epoch differs (made again) or the position is past the greatest seq
// (restored) → its beginning; events after the position are gone → its oldest kept; a
// store not in the cursor → its end, without a gap.
func eventFrom(cur readmodel.Cursor, key string, m EventMeta) (int64, bool) {
	p, ok := cur[key]
	switch {
	case !ok:
		return m.Max, false
	case p.Epoch != m.Epoch, p.Seq > m.Max:
		return 0, true
	case m.Oldest == 0 && p.Seq < m.Max:
		return m.Max, true
	case m.Oldest > 0 && p.Seq < m.Oldest-1:
		return m.Oldest - 1, true
	}
	return p.Seq, false
}

// eventBefore reports whether event a of the store of key ka comes before b of kb.
func eventBefore(a review.Event, ka string, b review.Event, kb string) bool {
	if !a.At.Equal(b.At) {
		return a.At.Before(b.At)
	}
	return ka < kb
}

// eventLine is the line of ev of store sr, cursor the position after it.
func eventLine(sr *storeRead, ev review.Event, cursor string) readmodel.EventLine {
	in := readmodel.EventIn{Event: ev, Repo: sr.scope, Change: string(ev.ChangeID), Cursor: cursor}
	if c, ok := sr.batch.Changes[ev.ChangeID]; ok {
		in.Change, in.Number, in.Refs, in.Lane = eventChangeName(ev.ChangeID, c), c.PRNumber, c.Refs, c.Lane
	}
	return readmodel.EventLineOf(in)
}

// eventChangeName is the name `<change>` takes of change id: the head branch of one's own
// live change, pr:<number> of another person's open pull request, else its id.
func eventChangeName(id review.ChangeID, c review.EventChange) string {
	switch {
	case c.Role == review.RoleMine && (c.State == review.StateOpen || c.State == review.StatePublished) &&
		c.HeadBranch != "" && termsafe.Visible(c.HeadBranch) == c.HeadBranch:
		return c.HeadBranch
	case c.Role == review.RoleTheirs && c.State == review.StateOpen && c.PRNumber > 0:
		return "pr:" + strconv.Itoa(c.PRNumber)
	}
	return string(id)
}

// eventReason is the reason of err (a store that cannot be read) in words of a fixed set.
func eventReason(ctx context.Context, err error) string {
	if ctx.Err() != nil {
		return ""
	}
	var se *StoreStateError
	if errors.As(err, &se) && se.Reason != "" {
		return se.Reason.String()
	}
	return tEventUnreadable.In(i18n.Default())
}

// tell is notes, unless they are what was told last for key.
func (r *eventReader) tell(key string, notes []termsafe.Text) []termsafe.Text {
	var s string
	for _, n := range notes {
		s += n.String() + "\n"
	}
	if r.told[key] == s {
		return nil
	}
	if s == "" {
		delete(r.told, key)
	} else {
		r.told[key] = s
	}
	return notes
}

var (
	tEventLimit      = i18n.New("limit は 1〜10000 です", "limit is 1 to 10000")
	tEventWait       = i18n.New("wait_sec は 0〜600 です", "wait_sec is 0 to 600")
	tEventStoreNote  = i18n.New("%s: 出来事を読みません (%s)", "%s: events not read (%s)")
	tEventUnreadable = i18n.New("store を読めません", "the store cannot be read")
)
