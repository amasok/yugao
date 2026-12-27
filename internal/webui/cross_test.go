package webui

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
	"github.com/amasok/yugao/internal/testsupport/await"
	"github.com/amasok/yugao/internal/webauthn"
)

// The cross-repo `yugao web` on a fake RepoSource (openspec/changes/archive/2026-12-15-web-anywhere design.md
// 3・5・6・7 章): one assertion for the screens of two repositories, a section that does
// not open, the sections' versions, and the paths of the screens.

const secretPath = "/Users/someone/secret/repo"

// crossChange is the one change id both fake repositories use (the ids of two repositories
// may be the same).
const crossChange = "chg_01HZZZZZZZZZZZZZZZZZZZZZZZ"

// fakePub is one repository's use cases: one publish screen of crossChange.
type fakePub struct {
	scope string // what its store's owner/name is (the screen's Repo)

	mu       sync.Mutex
	version  int
	approved []readmodel.Screen
	proofs   []*app.WebProof
	sends    int
	approve  func() error              // what ApproveVerified answers (nil: ok)
	link     bool                      // the one screen is link_pr (a LinkPreview), not publish_pr
	edit     bool                      // the one screen is edit_pr (an EditPreview), not publish_pr
	alter    func(in *app.WebScreenIn) // changes the screen made (nil: nothing); the fingerprint stays
	syncErr  error                     // what SyncLinked answers (nil: ok)
	sendErr  error                     // what Send answers (nil: sent)
	synced   int                       // SyncLinked's calls
	draft    bool                      // publish_pr's screen lets the draft be picked
	lane     review.Lane               // the change's lane (#221)
}

func (p *fakePub) fp() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	sum := sha256.Sum256([]byte(fmt.Sprintf("%s/%s/%d", p.scope, crossChange, p.version)))
	return hex.EncodeToString(sum[:])
}

func (p *fakePub) screen() app.WebScreenIn {
	in := p.made()
	p.mu.Lock()
	alter := p.alter
	p.mu.Unlock()
	if alter != nil {
		alter(&in)
	}
	return in
}

func (p *fakePub) made() app.WebScreenIn {
	if p.link {
		pv := readmodel.LinkPreview{ChangeID: crossChange, Repo: termsafe.TextOf(p.scope), Number: 3, Fingerprint: p.fp()}
		return app.WebScreenIn{Change: crossChange, Head: "feat/x", Kind: readmodel.ScreenLink, Preview: pv,
			Screen: readmodel.WebScreen{ApprovalScreen: readmodel.ApprovalScreen{Kind: readmodel.ScreenLink, Opens: true,
				Repo: termsafe.TextOf(p.scope)}}}
	}
	if p.edit {
		return app.WebScreenIn{Change: crossChange, Head: "feat/x", Kind: readmodel.ScreenEdit,
			Preview: readmodel.EditPreview{ChangeID: crossChange, Repo: termsafe.TextOf(p.scope), Number: 3},
			Screen: readmodel.WebScreen{ApprovalScreen: readmodel.ApprovalScreen{Kind: readmodel.ScreenEdit, Opens: true,
				Repo: termsafe.TextOf(p.scope)}}}
	}
	pv := readmodel.PublishPreview{ChangeID: crossChange, Repo: termsafe.TextOf(p.scope)}
	in := app.WebScreenIn{Change: crossChange, Head: "feat/" + strings.ReplaceAll(p.scope, "/", "-"), Kind: readmodel.ScreenPublish,
		Preview: pv, Screen: readmodel.WebScreen{ApprovalScreen: readmodel.ApprovalScreen{Kind: readmodel.ScreenPublish, Opens: true,
			Repo: termsafe.TextOf(p.scope)}}}
	if p.draft {
		in.Base = pv
		in.Screen.Choices = &readmodel.WebChoices{Draft: new(false)}
	}
	in.Lane = p.lane
	return in
}

func (p *fakePub) WebScreens(context.Context, actor.Actor) (app.WebScreenSet, error) {
	return app.WebScreenSet{Screens: []app.WebScreenIn{p.screen()}}, nil
}
func (p *fakePub) WebScreenAgain(_ context.Context, _ actor.Actor, change, kind string, _ app.WebPicks) (app.WebScreenIn, error) {
	return p.screen(), nil
}
func (p *fakePub) WebScreenPicked(_ context.Context, _ actor.Actor, base app.WebScreenIn, _ app.WebPicks) (app.WebScreenIn, error) {
	return base, nil
}
func (p *fakePub) ApprovalDigests(context.Context, actor.Actor, readmodel.Screen) (app.ChallengeItem, error) {
	kind := readmodel.ScreenPublish
	if p.link {
		kind = readmodel.ScreenLink
	}
	if p.edit {
		kind = readmodel.ScreenEdit
	}
	return app.ChallengeItem{Change: crossChange, Kind: kind, Fingerprint: p.fp()}, nil
}
func (p *fakePub) ApproveVerified(_ context.Context, _ actor.Actor, pv readmodel.Screen, proof *app.WebProof) ([]outbox.Op, error) {
	p.mu.Lock()
	fn := p.approve
	p.mu.Unlock()
	if fn != nil {
		if err := fn(); err != nil {
			return nil, err
		}
	}
	p.mu.Lock()
	p.approved = append(p.approved, pv)
	p.proofs = append(p.proofs, proof)
	p.mu.Unlock()
	return nil, nil
}
func (p *fakePub) ApproveVerifiedGroup(context.Context, actor.Actor, string, int, []readmodel.Screen, *app.WebProof) ([]outbox.Op, error) {
	return nil, errors.New("fakePub: no groups")
}
func (p *fakePub) Send(context.Context) (readmodel.SendResult, error) {
	p.mu.Lock()
	p.sends++
	err := p.sendErr
	p.mu.Unlock()
	if err != nil {
		return readmodel.SendResult{}, err
	}
	return readmodel.SendResult{Sent: 1, PRNumber: 7, Created: []readmodel.PublishMade{{ChangeID: crossChange, Number: 7}}}, nil
}
func (p *fakePub) SyncLinked(context.Context, actor.Actor, string) (readmodel.SyncResult, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.synced++
	return readmodel.SyncResult{}, p.syncErr
}

func (p *fakePub) SyncAbove(context.Context, actor.Actor) error { return nil }

func (p *fakePub) MergesLeft(context.Context) (bool, error) { return false, nil }

func (p *fakePub) approvedN() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return len(p.approved)
}

// fakeRepo is an opened repository.
type fakeRepo struct {
	pub   *fakePub
	clean *fakeCleaner // (nil: nothing cleans up)

	mu       sync.Mutex
	closed   bool
	pins     int
	changed  string
	released []string

	// When set (before the pin is taken), letting a pin go says so on unpinning, then
	// waits for unpinGate.
	unpinGate chan struct{}
	unpinning chan struct{}
}

// holdUnpins makes the pins taken from now on wait, when let go, until the func returned
// is called (the test's end calls it too). The channel returned gets one value each time
// a pin starts to be let go.
func (r *fakeRepo) holdUnpins(t *testing.T) (unpinning <-chan struct{}, letGo func()) {
	t.Helper()
	gate, ch := make(chan struct{}), make(chan struct{}, 8)
	r.mu.Lock()
	r.unpinGate, r.unpinning = gate, ch
	r.mu.Unlock()
	var once sync.Once
	letGo = func() { once.Do(func() { close(gate) }) }
	t.Cleanup(letGo)
	return ch, letGo
}

func (r *fakeRepo) Publisher() Publisher { return r.pub }
func (r *fakeRepo) Groups() GroupKeeper  { return nil }
func (r *fakeRepo) Cleanup() Cleaner {
	if r.clean == nil {
		return nil
	}
	return r.clean
}
func (r *fakeRepo) Use() (func(), bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return func() {}, !r.closed
}
func (r *fakeRepo) Pin() func() {
	r.mu.Lock()
	r.pins++
	gate, unpinning := r.unpinGate, r.unpinning
	r.mu.Unlock()
	var once sync.Once
	return func() {
		once.Do(func() {
			if gate != nil {
				unpinning <- struct{}{}
				<-gate
			}
			r.mu.Lock()
			r.pins--
			r.mu.Unlock()
		})
	}
}
func (r *fakeRepo) VersionChanged(context.Context) string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.changed
}
func (r *fakeRepo) Release(status string) {
	r.mu.Lock()
	r.closed = true
	r.released = append(r.released, status)
	r.mu.Unlock()
}
func (r *fakeRepo) Closed() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.closed
}
func (r *fakeRepo) pinned() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.pins
}
func (r *fakeRepo) setChanged(s string) {
	r.mu.Lock()
	r.changed = s
	r.mu.Unlock()
}

// fakeSource is the RepoSource: scopes → what opens them.
type fakeSource struct {
	mu       sync.Mutex
	list     SectionList
	listErr  error
	opens    map[string]*fakeRepo // what a scope opens (by the spelling listed)
	openErr  map[string]error
	openedAs []string // the scope Open was given
	made     map[string]*fakeRepo
	gate     chan struct{} // when set, Open waits for it
}

func (s *fakeSource) Sections(context.Context) (SectionList, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.list, s.listErr
}

func (s *fakeSource) Open(ctx context.Context, scope string) (Repo, error) {
	s.mu.Lock()
	gate := s.gate
	s.openedAs = append(s.openedAs, scope)
	s.mu.Unlock()
	if gate != nil {
		<-gate
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.openErr[scope]; err != nil {
		return nil, err
	}
	if r := s.made[scope]; r != nil && !r.Closed() {
		return r, nil // a second Open of an open one returns it
	}
	r := s.opens[scope]
	if r == nil {
		return nil, &app.StoreStateError{Status: readmodel.CrossUnreadable, Reason: termsafe.TextOf("開けません")}
	}
	s.made[scope] = r
	return r, nil
}

func (s *fakeSource) openCalls() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.openedAs)
}

// spyProver keeps what the server asks of the one prover.
type spyProver struct {
	*app.WebProver
	mu     sync.Mutex
	parts  []map[string][]app.ChallengeItem
	proofs int
}

func (s *spyProver) NewChallengeInput(parts map[string][]app.ChallengeItem) (app.ChallengeInput, error) {
	cp := map[string][]app.ChallengeItem{}
	for k, v := range parts {
		cp[k] = append([]app.ChallengeItem(nil), v...)
	}
	s.mu.Lock()
	s.parts = append(s.parts, cp)
	s.mu.Unlock()
	return s.WebProver.NewChallengeInput(parts)
}

func (s *spyProver) NewWebProof(r webauthn.Result, in app.ChallengeInput, seen app.WebSeen) (*app.WebProof, error) {
	s.mu.Lock()
	s.proofs++
	s.mu.Unlock()
	return s.WebProver.NewWebProof(r, in, seen)
}

// countCreds counts the raises of the sign count.
type countCreds struct {
	*memCreds
	raised atomic.Int32
}

func (c *countCreds) RaiseSignCount(id []byte, n uint32) error {
	c.raised.Add(1)
	return c.memCreds.RaiseSignCount(id, n)
}

type crossFixture struct {
	*fixture
	src   *fakeSource
	api   *fakeRepo // acme/api
	web   *fakeRepo // acme/web
	spy   *spyProver
	count *countCreds
}

func newCross(t *testing.T, opts ...func(*Options)) *crossFixture {
	t.Helper()
	mk := func(scope string) *fakeRepo { return &fakeRepo{pub: &fakePub{scope: scope}} }
	cf := &crossFixture{api: mk("acme/api"), web: mk("acme/web")}
	cf.src = &fakeSource{
		list: SectionList{Sections: []SectionIn{{Scope: "acme/api", Status: readmodel.CrossOK, Approvals: 1},
			{Scope: "acme/web", Status: readmodel.CrossOK, Approvals: 1}}},
		opens:   map[string]*fakeRepo{"acme/api": cf.api, "acme/web": cf.web},
		openErr: map[string]error{},
		made:    map[string]*fakeRepo{},
	}
	f := &fixture{t: t, now: &clock{t: time.Now()}, key: newSoftKey(t)}
	f.creds = &memCreds{counts: map[string]uint32{}, list: []webauthn.Credential{f.key.cred()}}
	cf.count = &countCreds{memCreds: f.creds}
	cf.spy = &spyProver{WebProver: app.NewWebProver(cf.count, rand.Reader)}
	o := Options{Repos: cf.src, Credentials: cf.count, Prover: cf.spy, Now: f.now.Now, VersionPoll: 10 * time.Millisecond}
	for _, fn := range opts {
		fn(&o)
	}
	f.srv = f.start(o)
	f.hc, f.csrf = f.login(f.srv)
	cf.fixture = f
	return cf
}

// open opens a section as the page does, and returns the screens.
func (c *crossFixture) open(scope string) screensJSON {
	c.t.Helper()
	code, b := c.post("/api/repos/open", map[string]string{"scope": scope})
	if code != http.StatusOK {
		c.t.Fatalf("open %s = %d %s", scope, code, b)
	}
	var out screensJSON
	if err := json.Unmarshal(b, &out); err != nil {
		c.t.Fatal(err)
	}
	return out
}

func (c *crossFixture) screenOf(scope string) screenJSON {
	c.t.Helper()
	for _, s := range c.screens().Screens {
		if s.Scope == scope {
			return s
		}
	}
	c.t.Fatalf("no screen of %s in %+v", scope, c.screens())
	return screenJSON{}
}

func (c *crossFixture) section(scope string) sectionJSON {
	c.t.Helper()
	for _, s := range c.screens().Sections {
		if s.Scope == scope {
			return s
		}
	}
	c.t.Fatalf("no section %s", scope)
	return sectionJSON{}
}

func (c *crossFixture) openBoth() (idAPI, idWeb string) {
	c.t.Helper()
	c.open("acme/api")
	c.open("acme/web")
	return c.screenOf("acme/api").ID, c.screenOf("acme/web").ID
}

func resultOf(t *testing.T, out finishOut, scope string) result {
	t.Helper()
	for _, r := range out.Results {
		if r.Scope == scope {
			return r
		}
	}
	t.Fatalf("no result of %s in %+v", scope, out)
	return result{}
}

// The answer of an approval comes only after its repositories were let go and the server is
// no longer busy (#405): while a pin is still being let go, the finish has not answered and
// the results are not done; once it is let go, whoever has the answer finds no pin.
func TestCrossAnswerComesAfterPinsAreLetGo(t *testing.T) {
	t.Parallel()
	c := newCross(t)
	unpinning, letGo := c.api.holdUnpins(t)
	idAPI, idWeb := c.openBoth()
	code, b := c.begin(idAPI, idWeb)
	if code != http.StatusOK {
		t.Fatalf("begin = %d %+v", code, b)
	}
	req := c.newReq(c.srv, http.MethodPost, "/api/approve/finish", marshal(t, c.key.answer(c.srv.Origin(), b)))
	answered := make(chan int, 1)
	go func() {
		resp, err := c.hc.Do(req)
		if err != nil {
			answered <- 0
			return
		}
		resp.Body.Close()
		answered <- resp.StatusCode
	}()
	await.Recv(t, "the approval letting its pin go", unpinning)
	// The approval itself is over (the pin is let go after it), and the answer still waits.
	code, raw := c.req(c.hc, c.srv, http.MethodGet, "/api/results/"+b.Session, nil)
	var res finishOut
	if err := json.Unmarshal(raw, &res); err != nil || code != http.StatusOK {
		t.Fatalf("results = %d %s (%v)", code, raw, err)
	}
	if res.Done {
		t.Error("the results are done while a repository is still pinned")
	}
	select {
	case code := <-answered:
		t.Errorf("finish answered %d while a repository is still pinned", code)
	default:
	}
	if c.api.pinned() != 1 {
		t.Errorf("api's pins = %d", c.api.pinned())
	}
	letGo()
	if code := await.Recv(t, "the finish's answer", answered); code != http.StatusOK {
		t.Fatalf("finish = %d", code)
	}
	if c.api.pinned() != 0 || c.web.pinned() != 0 {
		t.Errorf("pins after the answer: %d %d", c.api.pinned(), c.web.pinned())
	}
	// Not busy any more: a pick or a begin right after the answer is not refused as busy.
	if code, out := c.begin(idAPI); code == http.StatusConflict && out.Error == ja(msgBusy) {
		t.Errorf("begin right after the answer = %d %s", code, out.Error)
	}
}

// One assertion approves the screens of two repositories whose changes have the same id:
// each repository gets its own screen, the sign count rises once, and the challenge's parts
// are one a repository.
func TestCrossOneAssertionTwoRepositories(t *testing.T) {
	t.Parallel()
	c := newCross(t)
	idAPI, idWeb := c.openBoth()
	code, b := c.begin(idAPI, idWeb)
	if code != http.StatusOK || len(b.Items) != 2 {
		t.Fatalf("begin = %d %+v", code, b)
	}
	if c.api.pinned() != 1 || c.web.pinned() != 1 {
		t.Errorf("pins = %d, %d", c.api.pinned(), c.web.pinned())
	}
	c.spy.mu.Lock()
	if len(c.spy.parts) != 1 || len(c.spy.parts[0]) != 2 || len(c.spy.parts[0]["acme/api"]) != 1 || len(c.spy.parts[0]["acme/web"]) != 1 {
		t.Errorf("parts = %+v", c.spy.parts)
	}
	if got := c.spy.parts[0]["acme/api"][0].Fingerprint; got != c.api.pub.fp() {
		t.Errorf("api's part has %s", got)
	}
	if got := c.spy.parts[0]["acme/web"][0].Fingerprint; got != c.web.pub.fp() {
		t.Errorf("web's part has %s", got)
	}
	c.spy.mu.Unlock()
	code, out := c.finish(b)
	if code != http.StatusOK || !out.Done || len(out.Results) != 2 {
		t.Fatalf("finish = %d %+v", code, out)
	}
	for _, scope := range []string{"acme/api", "acme/web"} {
		if r := resultOf(t, out, scope); !r.Approved || r.SentState != "sent" {
			t.Errorf("%s = %+v", scope, r)
		}
	}
	if c.count.raised.Load() != 1 || c.spy.proofs != 1 {
		t.Errorf("sign count raised %d times, %d proofs", c.count.raised.Load(), c.spy.proofs)
	}
	for scope, r := range map[string]*fakeRepo{"acme/api": c.api, "acme/web": c.web} {
		if r.pub.approvedN() != 1 || r.pub.sends != 1 {
			t.Errorf("%s approved %d, sent %d", scope, r.pub.approvedN(), r.pub.sends)
		}
		if pv, ok := r.pub.approved[0].(readmodel.PublishPreview); !ok || pv.Repo.String() != scope {
			t.Errorf("%s was given %+v", scope, r.pub.approved[0])
		}
		if r.pinned() != 0 {
			t.Errorf("%s is still pinned", scope)
		}
	}
	// One proof for both.
	if c.api.pub.proofs[0] != c.web.pub.proofs[0] {
		t.Error("two proofs")
	}
	// The answer is used once.
	if code, _ := c.finish(b); code != http.StatusBadRequest {
		t.Errorf("second finish = %d", code)
	}
	if c.api.pub.approvedN() != 1 || c.web.pub.approvedN() != 1 {
		t.Error("approved twice")
	}
}

// A repository whose screen names another repository is not approved with its section's
// part (the screen of acme/api cannot be a part of evil/other).
func TestCrossScreenOfAnotherRepositoryIsLeftOut(t *testing.T) {
	t.Parallel()
	c := newCross(t)
	c.api.pub.scope = "evil/other" // its store sends elsewhere than the section
	idAPI, idWeb := c.openBoth()
	_ = idAPI
	_, b := c.begin(c.screenOf("acme/api").ID, idWeb)
	if len(b.Items) != 1 || b.Items[0].Scope != "acme/web" || len(b.Excluded) != 1 || b.Excluded[0].Message != ja(msgChanged) {
		t.Fatalf("begin = %+v", b)
	}
	c.spy.mu.Lock()
	defer c.spy.mu.Unlock()
	if _, ok := c.spy.parts[0]["evil/other"]; ok || len(c.spy.parts[0]) != 1 {
		t.Errorf("parts = %+v", c.spy.parts)
	}
}

// One screen changed after it was shown is left out; the other is approved.
func TestCrossOneScreenChangedAfterShown(t *testing.T) {
	t.Parallel()
	c := newCross(t)
	idAPI, idWeb := c.openBoth()
	c.web.pub.mu.Lock()
	c.web.pub.version++
	c.web.pub.mu.Unlock()
	_, b := c.begin(idAPI, idWeb)
	if len(b.Items) != 1 || b.Items[0].Scope != "acme/api" || len(b.Excluded) != 1 || b.Excluded[0].ID != idWeb ||
		b.Excluded[0].Message != ja(msgChanged) {
		t.Fatalf("begin = %+v", b)
	}
	_, out := c.finish(b)
	if !resultOf(t, out, "acme/api").Approved || c.web.pub.approvedN() != 0 || c.web.pub.sends != 0 {
		t.Errorf("out = %+v, web approved %d", out, c.web.pub.approvedN())
	}
}

// One that changes between the begin and the approval is refused by its repository: the
// other is approved and sent, and the one refused is not sent.
func TestCrossOneRefusedInApproval(t *testing.T) {
	t.Parallel()
	c := newCross(t)
	idAPI, idWeb := c.openBoth()
	c.web.pub.approve = func() error { return app.ErrChangedSinceProof }
	_, b := c.begin(idAPI, idWeb)
	_, out := c.finish(b)
	if r := resultOf(t, out, "acme/web"); r.Approved || r.Message == "" {
		t.Errorf("web = %+v", r)
	}
	if r := resultOf(t, out, "acme/api"); !r.Approved {
		t.Errorf("api = %+v", r)
	}
	if c.web.pub.sends != 0 || c.api.pub.sends != 1 {
		t.Errorf("sends = %d, %d", c.api.pub.sends, c.web.pub.sends)
	}
	if c.count.raised.Load() != 1 {
		t.Errorf("raised %d", c.count.raised.Load())
	}
}

// One section's version changes after the begin: that section only is closed, its item is
// "closed", the other is approved, and the server goes on.
func TestCrossVersionChangeClosesOnlyThatSection(t *testing.T) {
	t.Parallel()
	c := newCross(t)
	idAPI, idWeb := c.openBoth()
	_, b := c.begin(idAPI, idWeb)
	c.api.setChanged(readmodel.CrossOlder)
	await.Until(t, "the section closed", c.api.Closed)
	// Its pin does not keep it open past the version change; the session is still there.
	_, out := c.finish(b)
	r := resultOf(t, out, "acme/api")
	if r.Approved || r.Message != ja(msgClosed) || c.api.pub.approvedN() != 0 || c.api.pub.sends != 0 {
		t.Errorf("api = %+v", r)
	}
	if !resultOf(t, out, "acme/web").Approved {
		t.Errorf("web = %+v", out)
	}
	if sec := c.section("acme/api"); sec.Open || sec.Status != readmodel.CrossOlder || sec.Reason == "" {
		t.Errorf("api's section = %+v", sec)
	}
	if sec := c.section("acme/web"); !sec.Open {
		t.Errorf("web's section = %+v", sec)
	}
	if got := c.api.released; len(got) != 1 || got[0] != readmodel.CrossOlder {
		t.Errorf("released %v", got)
	}
	// Its screen is gone from the list: a begin with its old id is refused.
	if code, _ := c.begin(idAPI); code != http.StatusConflict {
		t.Errorf("begin of a closed section's screen = %d", code)
	}
	// A newer store has its own words.
	c.web.setChanged(readmodel.CrossNewer)
	await.Until(t, "the other section closed", c.web.Closed)
	if sec := c.section("acme/web"); sec.Status != readmodel.CrossNewer || !strings.Contains(sec.Reason, "新しい") {
		t.Errorf("web's section = %+v", sec)
	}
}

// A repository let go by the wiring (to make room) between the begin and the approval is
// "closed": nothing is approved or sent there.
func TestCrossReleasedBetweenBeginAndFinish(t *testing.T) {
	t.Parallel()
	c := newCross(t, func(o *Options) { o.VersionPoll = time.Hour })
	idAPI, idWeb := c.openBoth()
	_, b := c.begin(idAPI, idWeb)
	c.web.Release("")
	_, out := c.finish(b)
	if r := resultOf(t, out, "acme/web"); r.Approved || r.Message != ja(msgClosed) {
		t.Errorf("web = %+v", r)
	}
	if !resultOf(t, out, "acme/api").Approved || c.web.pub.approvedN() != 0 || c.web.pub.sends != 0 {
		t.Errorf("out = %+v", out)
	}
	// And a begin of the released one's screen at once is excluded as closed or gone.
	if code, b2 := c.begin(idWeb); code == http.StatusOK && len(b2.Items) != 0 {
		t.Errorf("begin of a released screen = %+v", b2)
	}
}

// The session's pins are let go when the page cancels, and when another begin replaces it.
func TestCrossPinsAreLetGo(t *testing.T) {
	t.Parallel()
	c := newCross(t, func(o *Options) { o.VersionPoll = time.Hour })
	idAPI, idWeb := c.openBoth()
	_, b := c.begin(idAPI, idWeb)
	if c.api.pinned() != 1 || c.web.pinned() != 1 {
		t.Fatalf("pins %d %d", c.api.pinned(), c.web.pinned())
	}
	_, b2 := c.begin(idAPI) // replaces the first
	if c.api.pinned() != 1 || c.web.pinned() != 0 {
		t.Errorf("after the second begin: %d %d", c.api.pinned(), c.web.pinned())
	}
	// The first's answer no longer does anything.
	if code, _ := c.finish(b); code != http.StatusBadRequest {
		t.Errorf("finish of a dropped session = %d", code)
	}
	if c.api.pub.approvedN() != 0 {
		t.Error("approved with a dropped session")
	}
	if code, _ := c.post("/api/approve/cancel", map[string]string{"session": b2.Session}); code != http.StatusOK {
		t.Errorf("cancel = %d", code)
	}
	if c.api.pinned() != 0 {
		t.Errorf("pinned after cancel: %d", c.api.pinned())
	}
}

// The request that opens a section passes the same guards as every POST, and a refused one
// opens nothing.
func TestCrossOpenGuards(t *testing.T) {
	t.Parallel()
	c := newCross(t)
	body := map[string]string{"scope": "acme/api"}
	for name, edit := range map[string]func(*http.Request){
		"no CSRF":      func(r *http.Request) { r.Header.Del("X-Yugao-CSRF") },
		"wrong CSRF":   func(r *http.Request) { r.Header.Set("X-Yugao-CSRF", "x"+c.csrf) },
		"no Origin":    func(r *http.Request) { r.Header.Del("Origin") },
		"other Origin": func(r *http.Request) { r.Header.Set("Origin", "http://evil.example") },
		"two Origins":  func(r *http.Request) { r.Header.Add("Origin", c.srv.Origin()) },
		"form":         func(r *http.Request) { r.Header.Set("Content-Type", "application/x-www-form-urlencoded") },
		"text/plain":   func(r *http.Request) { r.Header.Set("Content-Type", "text/plain") },
		"cross-site":   func(r *http.Request) { r.Header.Set("Sec-Fetch-Site", "cross-site") },
		"same-site":    func(r *http.Request) { r.Header.Set("Sec-Fetch-Site", "same-site") },
		"other host":   func(r *http.Request) { r.Host = "evil.example:" + fmt.Sprint(c.srv.Port()) },
		"rebinding IP": func(r *http.Request) { r.Host = fmt.Sprintf("127.0.0.1:%d", c.srv.Port()) },
	} {
		if code, _ := c.post("/api/repos/open", body, edit); code != http.StatusForbidden && code != http.StatusMisdirectedRequest {
			t.Errorf("%s: %d", name, code)
		}
	}
	// No cookie.
	jar, _ := cookiejar.New(nil)
	bare := &http.Client{Jar: jar, Timeout: time.Minute}
	bb, _ := json.Marshal(body)
	resp, err := bare.Do(c.newReq(c.srv, http.MethodPost, "/api/repos/open", bb))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Errorf("no cookie: %d", resp.StatusCode)
	}
	// Other methods.
	for _, m := range []string{http.MethodGet, http.MethodPut, http.MethodDelete} {
		code, _ := c.req(c.hc, c.srv, m, "/api/repos/open", bb)
		if code != http.StatusMethodNotAllowed {
			t.Errorf("%s: %d", m, code)
		}
	}
	if n := c.src.openCalls(); n != 0 {
		t.Errorf("Open was called %d times", n)
	}
}

// The server of one repository has no route to open a section.
func TestCrossOpenIsNotRoutedForOneRepository(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	if code, _ := f.post("/api/repos/open", map[string]string{"scope": "octo/hello"}); code != http.StatusNotFound {
		t.Errorf("open on one repository's server = %d", code)
	}
}

// What the browser sends is only looked up among the listed sections: the repository is
// opened under the listed spelling, and nothing else is opened.
func TestCrossOpenLooksTheScopeUp(t *testing.T) {
	t.Parallel()
	c := newCross(t)
	long := strings.Repeat("a", 300) + "/x"
	for _, scope := range []string{"acme/none", "../acme/api", "/acme/api", "acme/api/", " acme/api", "acme/api\x00", "acme\\api", long} {
		code, _ := c.post("/api/repos/open", map[string]string{"scope": scope})
		if code != http.StatusNotFound && code != http.StatusBadRequest {
			t.Errorf("%q = %d", scope, code)
		}
	}
	for _, body := range []string{`{}`, `{"scope":""}`, `{"scope":1}`, `{"scope":"acme/api","x":1}`, `[]`, `{"scope":"acme/api"}{}`, ``} {
		if code, _ := c.req(c.hc, c.srv, http.MethodPost, "/api/repos/open", []byte(body), c.jsonPost()); code != http.StatusBadRequest {
			t.Errorf("body %q = %d", body, code)
		}
	}
	if n := c.src.openCalls(); n != 0 {
		t.Fatalf("Open was called with %v", c.src.openedAs)
	}
	c.open("ACME/Api")
	c.src.mu.Lock()
	defer c.src.mu.Unlock()
	if len(c.src.openedAs) != 1 || c.src.openedAs[0] != "acme/api" {
		t.Errorf("Open was given %v", c.src.openedAs)
	}
}

func (c *crossFixture) jsonPost() func(*http.Request) { return func(*http.Request) {} }

// A section that does not open keeps the wiring's status and words; the answer and the
// list tell no path, and the section opens later once it can.
func TestCrossSectionsThatDoNotOpen(t *testing.T) {
	t.Parallel()
	c := newCross(t)
	c.src.mu.Lock()
	c.src.openErr["acme/api"] = &app.StoreStateError{Status: readmodel.WebHeld, Reason: termsafe.TextOf("ほかの yugao web が使っています")}
	c.src.openErr["acme/web"] = errors.New("open " + secretPath + "/.git/yugao/yugao.db: permission denied")
	c.src.mu.Unlock()
	for _, scope := range []string{"acme/api", "acme/web"} {
		code, b := c.post("/api/repos/open", map[string]string{"scope": scope})
		if code != http.StatusOK || strings.Contains(string(b), secretPath) {
			t.Fatalf("%s: %d %s", scope, code, b)
		}
	}
	if sec := c.section("acme/api"); sec.Open || sec.Status != readmodel.WebHeld || sec.Reason == "" {
		t.Errorf("api = %+v", sec)
	}
	if sec := c.section("acme/web"); sec.Open || sec.Status != readmodel.CrossUnreadable {
		t.Errorf("web = %+v", sec)
	}
	// A refresh reads the list again: a state only opening found stays.
	c.now.add(RefreshGap)
	if code, b := c.post("/api/screens/refresh", struct{}{}); code != http.StatusOK || strings.Contains(string(b), secretPath) {
		t.Fatalf("refresh = %d %s", code, b)
	}
	if sec := c.section("acme/api"); sec.Status != readmodel.WebHeld {
		t.Errorf("after the refresh: %+v", sec)
	}
	// Nothing was made of the ones that did not open: a begin has no screen to choose.
	if n := len(c.screens().Screens); n != 0 {
		t.Errorf("%d screens", n)
	}
	// Once the other process lets go, opening it again works.
	c.src.mu.Lock()
	delete(c.src.openErr, "acme/api")
	c.src.mu.Unlock()
	if s := c.open("acme/api"); !c.section("acme/api").Open || len(s.Screens) != 1 {
		t.Errorf("not opened again: %+v", s)
	}
}

// Past the limit is a status too, and the sections' own limit and mismatch words are kept.
func TestCrossLimitAndMismatchStatuses(t *testing.T) {
	t.Parallel()
	c := newCross(t)
	c.src.mu.Lock()
	c.src.openErr["acme/api"] = &app.StoreStateError{Status: readmodel.WebLimit, Reason: termsafe.TextOf("20 まで")}
	c.src.openErr["acme/web"] = &app.StoreStateError{Status: readmodel.CrossMismatch, Reason: termsafe.TextOf("登録と store が合いません")}
	c.src.mu.Unlock()
	c.open("acme/api")
	c.open("acme/web")
	if s := c.section("acme/api"); s.Status != readmodel.WebLimit || s.Open {
		t.Errorf("api = %+v", s)
	}
	if s := c.section("acme/web"); s.Status != readmodel.CrossMismatch || s.Open {
		t.Errorf("web = %+v", s)
	}
}

// A listing that fails does not show where, and a reason from the wiring is cleaned of
// control characters.
func TestCrossListFailureAndReasonsAreSafe(t *testing.T) {
	t.Parallel()
	c := newCross(t)
	c.src.mu.Lock()
	c.src.listErr = errors.New("read " + secretPath + ": denied")
	c.src.mu.Unlock()
	code, b := c.req(c.hc, c.srv, http.MethodGet, "/api/screens", nil)
	if code != http.StatusInternalServerError || strings.Contains(string(b), secretPath) {
		t.Errorf("screens = %d %s", code, b)
	}
	c2 := newCross(t)
	c2.src.mu.Lock()
	c2.src.list = SectionList{Sections: []SectionIn{{Scope: "acme/api", Status: readmodel.CrossUnreadable, Reason: "bad\x1b]52;c;aGk=\x07 reason"}},
		Note: "note\x1b[2J"}
	c2.src.mu.Unlock()
	_, b = c2.req(c2.hc, c2.srv, http.MethodGet, "/api/screens", nil)
	if strings.ContainsAny(string(b), "\x1b\x07") || strings.Contains(string(b), `\u001b`) || strings.Contains(string(b), `\u0007`) {
		t.Errorf("control characters in %s", b)
	}
}

// Many opens of one section at once leave it open once: the repository is not let go and
// opened again by the second.
func TestCrossConcurrentOpenOfOneSection(t *testing.T) {
	t.Parallel()
	c := newCross(t)
	var wg sync.WaitGroup
	codes := make([]int, 12)
	for i := range codes {
		wg.Add(1)
		go func() {
			defer wg.Done()
			b, _ := json.Marshal(map[string]string{"scope": "acme/api"})
			resp, err := c.hc.Do(c.newReq(c.srv, http.MethodPost, "/api/repos/open", b))
			if err != nil {
				t.Error(err)
				return
			}
			io.Copy(io.Discard, resp.Body)
			resp.Body.Close()
			codes[i] = resp.StatusCode
		}()
	}
	wg.Wait()
	for i, code := range codes {
		if code != http.StatusOK {
			t.Errorf("open %d = %d", i, code)
		}
	}
	c.api.mu.Lock()
	rel := len(c.api.released)
	c.api.mu.Unlock()
	if rel != 0 || c.api.Closed() {
		t.Errorf("the repository was let go %d times", rel)
	}
	if s := c.screens(); len(s.Screens) != 1 || !c.section("acme/api").Open {
		t.Errorf("screens = %+v", s.Screens)
	}
	// The one id of the screen stays usable: the opens did not make it again.
	id := c.screenOf("acme/api").ID
	if code, b := c.begin(id); code != http.StatusOK || len(b.Items) != 1 {
		t.Errorf("begin = %d %+v", code, b)
	}
}

// A slow open and a stopping server: the repository that opens after the stop is let go.
func TestCrossOpenFinishingAfterStopIsReleased(t *testing.T) {
	t.Parallel()
	c := newCross(t)
	gate := make(chan struct{})
	c.src.mu.Lock()
	c.src.gate = gate
	c.src.mu.Unlock()
	done := make(chan int, 1)
	go func() {
		b, _ := json.Marshal(map[string]string{"scope": "acme/api"})
		resp, err := c.hc.Do(c.newReq(c.srv, http.MethodPost, "/api/repos/open", b))
		if err != nil {
			done <- 0
			return
		}
		resp.Body.Close()
		done <- resp.StatusCode
	}()
	await.Until(t, "the open", func() bool { return c.src.openCalls() > 0 })
	c.srv.Close()
	close(gate)
	<-done
	await.Until(t, "the repository opened after the stop let go", c.api.Closed)
}

// Stopping the server lets every open repository go.
func TestCrossStopReleasesEveryRepository(t *testing.T) {
	t.Parallel()
	c := newCross(t)
	idAPI, idWeb := c.openBoth()
	c.begin(idAPI, idWeb)
	c.srv.Close()
	if !c.api.Closed() || !c.web.Closed() {
		t.Errorf("closed: %v %v", c.api.Closed(), c.web.Closed())
	}
	if c.api.pinned() != 0 || c.web.pinned() != 0 {
		t.Errorf("pins: %d %d", c.api.pinned(), c.web.pinned())
	}
}

// A screen's own path: only the exact form is the page; the others are not found, before
// anything is opened.
func TestCrossScreenPaths(t *testing.T) {
	t.Parallel()
	c := newCross(t)
	good := "/c/acme%2Fapi/" + crossChange
	for path, want := range map[string]int{
		good:                                    http.StatusOK,
		"/c/acme%2fapi/" + crossChange:          http.StatusNotFound, // lower case escape
		good + "?x=1":                           http.StatusNotFound,
		"/c/acme%252Fapi/" + crossChange:        http.StatusNotFound, // double encoded
		"/c/acme/api/" + crossChange:            http.StatusNotFound,
		"/c/acme%2Fapi%2F..%2Fx/" + crossChange: http.StatusNotFound,
		"/c/..%2Fapi/" + crossChange:            http.StatusNotFound,
		"/c/acme%2F../" + crossChange:           http.StatusNotFound,
		"/c/acme%2Fapi/../" + crossChange:       http.StatusNotFound,
		"/c/acme%2Fapi/" + crossChange + "/":    http.StatusNotFound,
		"/c/acme%2Fapi/" + crossChange + "%2F":  http.StatusNotFound,
		"/c/acme%2Fapi/chg_x":                   http.StatusNotFound,
		"/c/acme%2Fapi/":                        http.StatusNotFound,
		"/c/%2Fapi/" + crossChange:              http.StatusNotFound,
		"/c/acme%2F/" + crossChange:             http.StatusNotFound,
		"/c/acme%2Fapi.git/" + crossChange:      http.StatusNotFound,
		"/c/acme%2F%2Fapi/" + crossChange:       http.StatusNotFound,
		"/c/acme%2Fapi/" + crossChange + "%00":  http.StatusNotFound,
		"/c/":                                   http.StatusNotFound,
		"/c":                                    http.StatusNotFound,
	} {
		code, b := c.req(c.hc, c.srv, http.MethodGet, path, nil)
		if code != want {
			t.Errorf("GET %s = %d, want %d", path, code, want)
		}
		if want == http.StatusNotFound && strings.Contains(string(b), "acme") {
			t.Errorf("GET %s echoes the path: %s", path, b)
		}
	}
	if code, _ := c.post(good, struct{}{}); code != http.StatusMethodNotAllowed {
		t.Errorf("POST of the page = %d", code)
	}
	if code, _ := c.post("/c/acme%2fapi/"+crossChange, struct{}{}); code != http.StatusNotFound {
		t.Errorf("POST of a bad path = %d", code)
	}
	// Reading the page opens nothing.
	if n := c.src.openCalls(); n != 0 {
		t.Errorf("Open was called %d times by reading pages", n)
	}
	// And it is behind the cookie.
	jar, _ := cookiejar.New(nil)
	bare := &http.Client{Jar: jar, Timeout: time.Minute}
	resp, err := bare.Do(c.newReq(c.srv, http.MethodGet, good, nil))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Errorf("no cookie: %d", resp.StatusCode)
	}
}
