package chromehost

import (
	"context"
	"sync"
	"time"

	"github.com/amasok/yugao/internal/app"
)

// changed (design.md 4 章): the pull requests watched are read again when their store's
// version changed, and who watches them every other tick (the agents' record is outside the
// stores, and ends with time too); when what talks would give is not what it was, the
// extension is told to ask again.

// sign is what talks gives, to compare: the talks (or the kind of refusal) and who watches.
type sign struct {
	talks, watch string
}

// signOf is the sign of talks' answer; "" of one that says nothing of the pull request (it
// could not be read this time).
func signOf(t talksResult, err error) *sign {
	if err != nil {
		switch k := refusalOf(err).Kind; k {
		case KindFailed, KindUnavailable:
			return nil
		default:
			return &sign{talks: "refused:" + string(k)}
		}
	}
	w, err1 := encode(t.Watch)
	t.Watch = watch{}
	b, err2 := encode(t)
	if err1 != nil || err2 != nil {
		return nil
	}
	return &sign{talks: string(b), watch: string(w)}
}

// watchList are the pull requests watched.
type watchList struct {
	mu   sync.Mutex
	list []*watching
}

type watching struct {
	ref     prRef
	sign    *sign  // what the extension last knew (nil: nothing yet)
	version string // the store's when it was last read ("": read it again)
}

// set watches prs instead of those before; what the extension knows of one kept stays.
func (l *watchList) set(prs []prRef) {
	l.mu.Lock()
	defer l.mu.Unlock()
	was := map[prRef]*watching{}
	for _, w := range l.list {
		was[w.ref.key()] = w
	}
	l.list = nil
	seen := map[prRef]bool{}
	for _, p := range prs {
		if seen[p.key()] {
			continue
		}
		seen[p.key()] = true
		w := was[p.key()]
		if w == nil {
			w = &watching{ref: p}
		}
		l.list = append(l.list, w)
	}
}

func (l *watchList) len() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return len(l.list)
}

// saw keeps what talks just gave of p (when it is watched). The store is read again after: a
// write may have come between that reading and the last look.
func (l *watchList) saw(p prRef, s *sign) {
	if s == nil {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, w := range l.list {
		if w.ref.key() == p.key() {
			w.sign, w.version = s, ""
		}
	}
}

// byRepo are the pull requests watched, copied, by repository.
func (l *watchList) byRepo() map[string][]watching {
	l.mu.Lock()
	defer l.mu.Unlock()
	out := map[string][]watching{}
	for _, w := range l.list {
		k := w.ref.key().Repo
		out[k] = append(out[k], *w)
	}
	return out
}

// look keeps what a look at p found, read at the store's version, and reports whether it is
// news to the extension. was is what the look began with: when talks answered meanwhile,
// nothing is kept, and the next look tells.
func (l *watchList) look(was watching, s *sign, version string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, w := range l.list {
		if w.ref.key() != was.ref.key() || w.sign != was.sign {
			continue
		}
		if s == nil {
			w.version = "" // not read this time
			return false
		}
		news := w.sign != nil && *w.sign != *s
		w.sign, w.version = s, version
		return news
	}
	return false
}

// event is what the extension is told without asking.
type event struct {
	Event string `json:"event"`
	Repo  string `json:"repo"`
	PR    int    `json:"pr"`
}

// poll looks at the pull requests watched every tick until ctx is done. The error is the
// output's.
func (h *host) poll(ctx context.Context) error {
	t := time.NewTicker(h.o.tick)
	defer t.Stop()
	for n := 1; ; n++ {
		select {
		case <-ctx.Done():
			return nil
		case <-t.C:
		}
		for repo, ws := range h.watched.byRepo() {
			for _, p := range h.lookAt(ctx, repo, ws, n%2 == 0) {
				if ctx.Err() != nil {
					return nil
				}
				if err := h.send(event{Event: "changed", Repo: p.Repo, PR: p.PR}); err != nil {
					return err
				}
			}
		}
	}
}

// lookAt reads the pull requests ws of repo that may have changed (all, but for who watches
// them, when the store's version did; who watches them with watchers) and returns the news.
func (h *host) lookAt(ctx context.Context, repo string, ws []watching, watchers bool) []prRef {
	var news []prRef
	keep := func(w watching, s *sign, version string) {
		if h.watched.look(w, s, version) {
			news = append(news, w.ref)
		}
	}
	done := 0
	err := h.o.Repos.Read(ctx, repo, func(r Reader) error {
		v, err := r.Version(ctx)
		if err != nil {
			return err
		}
		for _, w := range ws {
			whole := w.version != v || w.sign == nil
			if !whole && !watchers {
				done++
				continue
			}
			var s *sign
			c, err := r.ChangeOfPR(ctx, w.ref.Repo, w.ref.PR)
			switch {
			case err != nil:
				s = signOf(talksResult{}, err)
			case whole:
				var t talksResult
				t, err = seePR(ctx, r, c)
				s = signOf(t, err)
			default:
				s = h.watchSign(ctx, r, c, w)
			}
			if s == nil && err != nil {
				return err // the store's version may be in it: Read says
			}
			keep(w, s, v)
			done++
		}
		return nil
	})
	if err != nil {
		s := signOf(talksResult{}, err)
		for _, w := range ws[done:] {
			keep(w, s, "")
		}
	}
	return news
}

// watchSign is w's sign with who watches the change c read now.
func (h *host) watchSign(ctx context.Context, r Reader, c app.PRChange, w watching) *sign {
	ws, err := watchOf(ctx, r, string(c.ID))
	if err != nil {
		return nil
	}
	s := signOf(talksResult{Watch: ws}, nil)
	if s == nil {
		return nil
	}
	return &sign{talks: w.sign.talks, watch: s.watch}
}
