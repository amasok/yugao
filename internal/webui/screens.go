package webui

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"net/http"
	"time"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// web is the browser's user: the only writer this package uses.
var web = actor.UserWeb

// screenSet is the list the browser was shown, kept in memory.
type screenSet struct {
	readAt      time.Time
	repo        string
	order       []*bound
	byID        map[string]*bound
	notYourTurn []string
	more        int
}

// bound is one screen as shown, with what its id is bound to (design.md 4.1): the whole
// fingerprint of its approval, the SHA-256 of the JSON shown, and the change's latest
// approval.
type bound struct {
	id          string
	in          app.WebScreenIn
	fingerprint string
	shown       [32]byte
	approvable  bool
	whyNotWeb   []string
}

// screenJSON is one screen in GET /api/screens.
type screenJSON struct {
	ID            string              `json:"id"`
	Change        string              `json:"change"`
	Head          string              `json:"head"`
	ApprovalFP    string              `json:"approval_fp,omitempty"`
	WebApprovable bool                `json:"web_approvable"`
	WhyNotWeb     []string            `json:"why_not_web,omitempty"`
	Screen        readmodel.WebScreen `json:"screen"`
}

type screensJSON struct {
	ReadAt      time.Time    `json:"read_at"`
	Repo        string       `json:"repo"`
	Screens     []screenJSON `json:"screens"`
	NotYourTurn []string     `json:"not_your_turn"`
	More        int          `json:"more,omitempty"`
}

// fpLen is how much of a fingerprint the browser is shown.
const fpLen = 12

func (s *Server) getScreens(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	set := s.set
	s.mu.Unlock()
	if set == nil {
		var err error
		if set, err = s.build(r.Context()); err != nil {
			s.logf("yugao web: 画面を作れません: %v", err)
			fail(w, http.StatusInternalServerError, "画面を作れません: "+termsafe.String(err.Error()))
			return
		}
	}
	writeJSON(w, http.StatusOK, set.json())
}

func (s *Server) postRefresh(w http.ResponseWriter, r *http.Request) {
	var body struct{}
	if err := decode(w, r, &body); err != nil {
		fail(w, http.StatusBadRequest, "要求の形が違います")
		return
	}
	s.mu.Lock()
	now := s.opt.Now()
	if !s.lastRefresh.IsZero() && now.Sub(s.lastRefresh) < RefreshGap {
		s.mu.Unlock()
		fail(w, http.StatusTooManyRequests, "作り直すのは 5 秒に 1 回までです")
		return
	}
	s.lastRefresh = now
	s.mu.Unlock()
	set, err := s.build(r.Context())
	if err != nil {
		s.logf("yugao web: 画面を作れません: %v", err)
		fail(w, http.StatusInternalServerError, "画面を作れません: "+termsafe.String(err.Error()))
		return
	}
	writeJSON(w, http.StatusOK, set.json())
}

// build makes the screens again (the TUI's Prepare*, as user:web) and binds each.
func (s *Server) build(ctx context.Context) (*screenSet, error) {
	s.buildMu.Lock()
	defer s.buildMu.Unlock()
	all, err := s.opt.Publish.WebScreens(ctx, web)
	if err != nil {
		return nil, err
	}
	set := &screenSet{readAt: s.opt.Now().UTC(), byID: map[string]*bound{}, notYourTurn: all.NotYourTurn, more: all.More}
	if set.notYourTurn == nil {
		set.notYourTurn = []string{}
	}
	for _, in := range all.Screens {
		b, err := s.bind(ctx, in)
		if err != nil {
			return nil, err
		}
		b.id = random(16)
		set.order = append(set.order, b)
		set.byID[b.id] = b
		if set.repo == "" && b.in.Screen.Repo != "" {
			set.repo = b.in.Screen.Repo
		}
	}
	s.mu.Lock()
	s.set = set
	s.mu.Unlock()
	return set, nil
}

// bind is in with what it is bound to, and whether the browser may approve it.
func (s *Server) bind(ctx context.Context, in app.WebScreenIn) (*bound, error) {
	b := &bound{in: in}
	shown, err := json.Marshal(in.Screen)
	if err != nil {
		return nil, err
	}
	b.shown = sha256.Sum256(shown)
	b.whyNotWeb = whyNotWeb(in)
	if in.Preview != nil && len(b.whyNotWeb) == 0 {
		item, err := s.opt.Publish.ApprovalDigests(ctx, web, in.Preview)
		if err != nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			b.whyNotWeb = []string{"承認の指紋を作れません: " + termsafe.String(err.Error())}
		} else {
			b.fingerprint = item.Fingerprint
		}
	}
	b.approvable = in.Preview != nil && len(b.whyNotWeb) == 0 && b.fingerprint != ""
	return b, nil
}

// whyNotWeb is why the browser may not approve a screen that opens (design.md 6.2): what
// it would sign is not all shown. The TUI approves those.
func whyNotWeb(in app.WebScreenIn) []string {
	sc := in.Screen
	if !sc.Opens {
		return nil // why_not says it
	}
	var why []string
	add := func(s string) { why = append(why, s) }
	if sc.HiddenItems != nil && *sc.HiddenItems > 0 {
		add("見せていない下書きがあります (hidden_items)")
	}
	cut, omitted := false, false
	for _, sd := range sc.Sends {
		if sd.Text != nil && sd.Text.Truncated {
			cut = true
		}
		if sd.Text != nil && sd.Text.BodyOmitted {
			omitted = true
		}
	}
	if cut {
		add("切った本文があります (truncated)")
	}
	if omitted {
		add("出していない本文があります (body_omitted)")
	}
	if sc.MoreItems > 0 {
		add("出しきれない送るものがあります (more_items)")
	}
	if p := sc.Push; p != nil {
		if p.MoreCommits > 0 {
			add("出しきれないコミットがあります (more_commits)")
		}
		if p.MorePushRuns > 0 {
			add("push のときに動くものを出しきれません (more_push_runs)")
		}
		// The TUI's mark (⚠ リポジトリの中): in the repository, and not one of the usual
		// settings every repository has. Its value is not shown to check.
		for _, pr := range p.PushRuns {
			if pr.InRepo && !pr.Usual {
				add("push のときに動くもののうち、リポジトリの中で決まったものがあります")
				break
			}
		}
	}
	if in.SignatureHeld && sc.Reapprove != nil && *sc.Reapprove {
		add("署名が合わずに保留になった操作の承認し直しです")
	}
	if len(why) > 0 {
		why = append(why, "TUI で承認してください")
	}
	return why
}

func (set *screenSet) json() screensJSON {
	out := screensJSON{ReadAt: set.readAt, Repo: set.repo, Screens: []screenJSON{}, NotYourTurn: set.notYourTurn, More: set.more}
	for _, b := range set.order {
		sj := screenJSON{ID: b.id, Change: b.in.Change, Head: b.in.Head, WebApprovable: b.approvable, WhyNotWeb: b.whyNotWeb,
			Screen: b.in.Screen}
		if len(b.fingerprint) >= fpLen {
			sj.ApprovalFP = b.fingerprint[:fpLen]
		}
		out.Screens = append(out.Screens, sj)
	}
	return out
}
