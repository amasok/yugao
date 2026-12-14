package webui

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
	"github.com/amasok/yugao/internal/webauthn"
)

// The approval (design.md 4.2・4.3, design-web.md 2・3 章): begin makes the chosen
// screens again, compares them with what their ids are bound to, and makes the passkey's
// challenge; finish checks the passkey's answer once, within ChallengeTTL, and approves
// each screen with ApproveVerified on the server's context, then sends.

// The words the page shows (design-web.md 2 章).
const (
	msgChanged    = "中身が変わりました。見直してください"
	msgBadProof   = "本人確認の結果が正しくありません"
	msgCopiedKey  = "鍵が写された疑いがあります。TUI の W で鍵を確かめてください"
	msgNoSession  = "本人確認ができませんでした。もう一度押してください"
	msgBusy       = "ほかの承認を進めています。終わってからもう一度押してください"
	msgNotWebable = "この画面はブラウザで承認できません。TUI で承認してください"
)

// session is one passkey's challenge: the screens it approves.
type session struct {
	id      string
	input   app.ChallengeInput
	ch      []byte
	created time.Time
	items   []sessionItem
}

type sessionItem struct {
	id      string // the screen's id
	change  string
	head    string
	kind    string
	preview any
}

type beginRequest struct {
	ScreenIDs []string `json:"screen_ids"`
}

type beginItem struct {
	ID         string `json:"id"`
	Change     string `json:"change"`
	Head       string `json:"head"`
	Kind       string `json:"kind"`
	ApprovalFP string `json:"approval_fp"`
}

type excluded struct {
	ID      string `json:"id"`
	Message string `json:"message"`
}

type beginResponse struct {
	Session          string      `json:"session,omitempty"`
	Challenge        string      `json:"challenge,omitempty"`
	RPID             string      `json:"rp_id,omitempty"`
	AllowCredentials []string    `json:"allow_credentials,omitempty"`
	Items            []beginItem `json:"items"`
	Merge            bool        `json:"merge,omitempty"`
	Excluded         []excluded  `json:"excluded"`
}

func (s *Server) postBegin(w http.ResponseWriter, r *http.Request) {
	var req beginRequest
	if err := decode(w, r, &req); err != nil {
		fail(w, http.StatusBadRequest, "要求の形が違います")
		return
	}
	if len(req.ScreenIDs) == 0 || len(req.ScreenIDs) > app.MaxWebScreens {
		fail(w, http.StatusBadRequest, fmt.Sprintf("選べるのは 1〜%d 画面です", app.MaxWebScreens))
		return
	}
	s.mu.Lock()
	if s.busy {
		s.mu.Unlock()
		fail(w, http.StatusConflict, msgBusy)
		return
	}
	set := s.set
	s.mu.Unlock()
	if set == nil {
		fail(w, http.StatusConflict, msgChanged)
		return
	}
	var chosen []*bound
	seenID, seenChange := map[string]bool{}, map[string]bool{}
	for _, id := range req.ScreenIDs {
		b, ok := set.byID[id]
		switch {
		case !ok:
			fail(w, http.StatusConflict, "一覧にない画面です。一覧を読み直してください")
			return
		case seenID[id]:
			fail(w, http.StatusBadRequest, "同じ画面を 2 回選んでいます")
			return
		case seenChange[b.in.Change]:
			fail(w, http.StatusBadRequest, "1 つの変更から選べるのは 1 画面だけです")
			return
		case !b.approvable:
			fail(w, http.StatusBadRequest, msgNotWebable)
			return
		}
		seenID[id], seenChange[b.in.Change] = true, true
		chosen = append(chosen, b)
	}
	// Each begin makes its screens again and a challenge: once in RefreshGap, as the
	// refresh (a choice refused above is not counted, so that it can be fixed at once).
	s.mu.Lock()
	now := s.opt.Now()
	if tooSoon(s.lastBegin, now) {
		s.mu.Unlock()
		fail(w, http.StatusTooManyRequests, "承認を始めるのは 5 秒に 1 回までです")
		return
	}
	s.lastBegin = now
	s.mu.Unlock()
	// 1: each screen made again and compared with what its id is bound to.
	resp := beginResponse{Items: []beginItem{}, Excluded: []excluded{}}
	var items []app.ChallengeItem
	var sitems []sessionItem
	repo := ""
	for _, b := range chosen {
		again, err := s.opt.Publish.WebScreenAgain(r.Context(), web, b.in.Change, b.in.Kind)
		if err != nil {
			if r.Context().Err() != nil {
				return
			}
			s.logf("yugao web: 画面を作り直せません (%s): %v", b.in.Head, err)
			resp.Excluded = append(resp.Excluded, excluded{ID: b.id, Message: msgChanged})
			continue
		}
		nb, err := s.bind(r.Context(), again)
		if err != nil || !nb.approvable || nb.fingerprint != b.fingerprint || nb.shown != b.shown ||
			again.LastApproval != b.in.LastApproval {
			resp.Excluded = append(resp.Excluded, excluded{ID: b.id, Message: msgChanged})
			continue
		}
		pr := repoOf(again.Preview)
		if pr == "" || (repo != "" && !strings.EqualFold(repo, pr)) {
			resp.Excluded = append(resp.Excluded, excluded{ID: b.id, Message: msgChanged})
			continue
		}
		repo = pr
		items = append(items, app.ChallengeItem{Change: again.Change, Kind: again.Kind, Fingerprint: nb.fingerprint})
		sitems = append(sitems, sessionItem{id: b.id, change: again.Change, head: again.Head, kind: again.Kind,
			preview: again.Preview})
		resp.Items = append(resp.Items, beginItem{ID: b.id, Change: again.Change, Head: again.Head, Kind: again.Kind,
			ApprovalFP: nb.fingerprint[:fpLen]})
		if again.Kind == readmodel.ScreenMerge {
			resp.Merge = true
		}
	}
	if len(items) == 0 {
		writeJSON(w, http.StatusOK, resp)
		return
	}
	creds, err := s.opt.Credentials.Load()
	if err != nil {
		s.logf("yugao web: 本人確認の鍵を読めません: %v", err)
		fail(w, http.StatusInternalServerError, termsafe.ErrorText(err).String())
		return
	}
	if len(creds) == 0 {
		fail(w, http.StatusConflict, app.ErrNoWebCredentials.Error())
		return
	}
	in, err := s.opt.Publish.NewChallengeInput(repo, items)
	if err != nil {
		fail(w, http.StatusBadRequest, termsafe.ErrorText(err).String())
		return
	}
	ch, err := in.Challenge()
	if err != nil {
		fail(w, http.StatusInternalServerError, termsafe.ErrorText(err).String())
		return
	}
	sess := &session{id: random(32), input: in, ch: ch, created: s.opt.Now(), items: sitems}
	s.mu.Lock()
	if s.busy {
		s.mu.Unlock()
		fail(w, http.StatusConflict, msgBusy)
		return
	}
	s.session = sess // one at a time: an earlier challenge is dropped
	s.mu.Unlock()
	enc := base64.RawURLEncoding.EncodeToString
	resp.Session, resp.Challenge, resp.RPID = sess.id, enc(ch), "localhost"
	for _, c := range creds {
		resp.AllowCredentials = append(resp.AllowCredentials, enc(c.ID))
	}
	writeJSON(w, http.StatusOK, resp)
}

type cancelRequest struct {
	Session string `json:"session"`
}

// postCancel drops the session the page gave up (its confirmation or Touch ID cancelled)
// and lets the begin's gap go, so that pressing again at once is not refused (issue #83).
// The gap is let go at most once in RefreshGap: begins stay at most two in it. The answer
// is the same whatever the session was.
func (s *Server) postCancel(w http.ResponseWriter, r *http.Request) {
	var req cancelRequest
	if err := decode(w, r, &req); err != nil {
		fail(w, http.StatusBadRequest, "要求の形が違います")
		return
	}
	s.mu.Lock()
	if sess := s.session; sess != nil && !s.busy && equal(req.Session, sess.id) {
		s.session = nil
		if now := s.opt.Now(); !tooSoon(s.lastFreed, now) {
			s.lastBegin, s.lastFreed = time.Time{}, now
		}
	}
	s.mu.Unlock()
	writeJSON(w, http.StatusOK, struct{}{})
}

// repoOf is the repository (owner/name) of a screen's data.
func repoOf(preview any) string {
	switch pv := preview.(type) {
	case readmodel.PublishPreview:
		return string(pv.Repo)
	case readmodel.RespondPreview:
		return pv.Repo
	case readmodel.MergePreview:
		return pv.Repo
	case readmodel.ReviewPreview:
		return pv.Repo
	}
	return ""
}

type finishRequest struct {
	Session           string `json:"session"`
	CredentialID      string `json:"credential_id"`
	ClientDataJSON    string `json:"client_data_json"`
	AuthenticatorData string `json:"authenticator_data"`
	Signature         string `json:"signature"`
}

// result is one screen's outcome.
type result struct {
	ID        string `json:"id"`
	Head      string `json:"head"`
	Kind      string `json:"kind"`
	Approved  bool   `json:"approved"`
	SentState string `json:"sent_state,omitempty"` // sent, queued, stopped
	Message   string `json:"message"`
}

// outcome is a session's results, filled on the server's context.
type outcome struct {
	done    chan struct{}
	results []result
}

type resultsResponse struct {
	Done    bool     `json:"done"`
	Results []result `json:"results"`
}

func (s *Server) postFinish(w http.ResponseWriter, r *http.Request) {
	var req finishRequest
	if err := decode(w, r, &req); err != nil {
		fail(w, http.StatusBadRequest, "要求の形が違います")
		return
	}
	// The challenge is used once, whatever comes of it.
	s.mu.Lock()
	sess := s.session
	if sess == nil || !equal(req.Session, sess.id) {
		s.mu.Unlock()
		fail(w, http.StatusBadRequest, msgNoSession)
		return
	}
	s.session = nil
	if s.busy {
		s.mu.Unlock()
		fail(w, http.StatusConflict, msgBusy)
		return
	}
	if age := s.opt.Now().Sub(sess.created); age < 0 || age > ChallengeTTL {
		s.mu.Unlock()
		fail(w, http.StatusBadRequest, msgNoSession)
		return
	}
	s.busy = true
	s.mu.Unlock()
	release := func() {
		s.mu.Lock()
		s.busy = false
		s.mu.Unlock()
	}
	in, err := assertion(req, sess.ch)
	if err != nil {
		release()
		s.logf("yugao web: 本人確認の応答を読めません: %v", err)
		fail(w, http.StatusBadRequest, msgBadProof)
		return
	}
	creds, err := s.opt.Credentials.Load()
	if err != nil {
		release()
		s.logf("yugao web: 本人確認の鍵を読めません: %v", err)
		fail(w, http.StatusBadRequest, msgBadProof)
		return
	}
	res, err := webauthn.VerifyAssertion(s.webauthnConfig(), creds, in)
	if err != nil {
		release()
		s.logf("yugao web: 本人確認の結果が正しくありません: %v", err)
		if errors.Is(err, webauthn.ErrSignCount) {
			fail(w, http.StatusBadRequest, msgCopiedKey)
			return
		}
		fail(w, http.StatusBadRequest, msgBadProof)
		return
	}
	proof, err := s.opt.Publish.NewWebProof(res, sess.input)
	if err != nil {
		release()
		s.logf("yugao web: 本人確認の結果を使えません: %v", err)
		if errors.Is(err, webauthn.ErrSignCount) {
			fail(w, http.StatusBadRequest, msgCopiedKey)
			return
		}
		fail(w, http.StatusBadRequest, msgBadProof)
		return
	}
	out := &outcome{done: make(chan struct{})}
	s.mu.Lock()
	if s.results == nil { // stopped meanwhile
		s.mu.Unlock()
		release()
		fail(w, http.StatusServiceUnavailable, "止まっています")
		return
	}
	s.results[sess.id] = out
	s.resultOrder = append(s.resultOrder, sess.id)
	if len(s.resultOrder) > maxResults {
		delete(s.results, s.resultOrder[0])
		s.resultOrder = s.resultOrder[1:]
	}
	s.work.Add(1) // under mu: the stop waits for it once it has dropped results
	s.mu.Unlock()
	// The server's context: closing the browser does not stop an approval or a send.
	go func() {
		defer s.work.Done()
		defer release()
		s.approve(s.ctx, sess, proof, out)
	}()
	select {
	case <-out.done:
		writeJSON(w, http.StatusOK, resultsResponse{Done: true, Results: out.results})
	case <-r.Context().Done():
	}
}

// assertion is the request's answer, decoded, for the challenge ch.
func assertion(req finishRequest, ch []byte) (webauthn.AssertionInput, error) {
	dec := base64.RawURLEncoding.DecodeString
	in := webauthn.AssertionInput{Challenge: ch}
	var err error
	if in.CredentialID, err = dec(req.CredentialID); err != nil {
		return in, err
	}
	if in.ClientDataJSON, err = dec(req.ClientDataJSON); err != nil {
		return in, err
	}
	if in.AuthenticatorData, err = dec(req.AuthenticatorData); err != nil {
		return in, err
	}
	if in.Signature, err = dec(req.Signature); err != nil {
		return in, err
	}
	return in, nil
}

// approve approves each screen of sess with proof, one transaction each (one refused, the
// others go on: design.md 8 章の 5), then sends what was approved.
func (s *Server) approve(ctx context.Context, sess *session, proof *app.WebProof, out *outcome) {
	defer close(out.done)
	var results []result
	approved := 0
	for _, it := range sess.items {
		rs := result{ID: it.id, Head: it.head, Kind: it.kind}
		if _, err := s.opt.Publish.ApproveVerified(ctx, web, it.preview, proof); err != nil {
			s.logf("yugao web: 承認していません (%s): %v", it.head, err)
			rs.Message = "承認していません: " + approveWords(err)
		} else {
			rs.Approved = true
			approved++
		}
		results = append(results, rs)
	}
	// What the browser showed is stale now.
	s.mu.Lock()
	s.set = nil
	s.mu.Unlock()
	if approved > 0 {
		state, msg := s.send(ctx)
		for i := range results {
			if results[i].Approved {
				results[i].SentState = state
				results[i].Message = "承認しました → " + msg
			}
		}
	}
	out.results = results
}

// send sends what is queued: how it went, in words.
func (s *Server) send(ctx context.Context) (string, string) {
	res, err := s.opt.Publish.Send(ctx)
	switch {
	case errors.Is(err, app.ErrSendBusy) || (err == nil && res.Busy):
		return "queued", "ほかのプロセスが送っています。TUI を開くか r で送ります"
	case err != nil:
		s.logf("yugao web: 送れません: %v", err)
		return "queued", "積みました。送れませんでした (TUI を開くか r で送ります): " + termsafe.ErrorText(err).String()
	case res.Stopped != "":
		return "stopped", "途中で止まりました: " + termsafe.String(res.Stopped)
	case res.PRNumber > 0:
		return "sent", fmt.Sprintf("送りました (PR #%d)", res.PRNumber)
	}
	return "sent", "送りました"
}

// approveWords is why a screen was not approved, in the page's words.
func approveWords(err error) string {
	switch {
	case errors.Is(err, app.ErrChanged):
		return msgChanged
	case errors.Is(err, app.ErrNotInChallenge), errors.Is(err, app.ErrWebProof):
		return msgBadProof
	}
	return termsafe.ErrorText(err).String()
}

func (s *Server) getResults(w http.ResponseWriter, id string) {
	s.mu.Lock()
	out := s.results[id]
	s.mu.Unlock()
	if out == nil || id == "" {
		fail(w, http.StatusNotFound, "その承認の結果はありません")
		return
	}
	select {
	case <-out.done:
		writeJSON(w, http.StatusOK, resultsResponse{Done: true, Results: out.results})
	default:
		writeJSON(w, http.StatusOK, resultsResponse{Done: false, Results: []result{}})
	}
}
