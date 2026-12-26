package webui

import (
	"bytes"
	"context"
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"io"
	"net/http"
	"net/http/cookiejar"
	"os/exec"
	"path/filepath"
	"regexp"
	"sync"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/github"
	"github.com/amasok/yugao/internal/gitrepo"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/testsupport/fakegithub"
	"github.com/amasok/yugao/internal/testsupport/gitfixture"
	"github.com/amasok/yugao/internal/testsupport/testenv"
	"github.com/amasok/yugao/internal/webauthn"
	"github.com/amasok/yugao/internal/wire"
)

// A repository whose origin is github.com/octo/hello, pushed to a bare repository in a
// temporary folder, with a fake GitHub, the services the TUI gets, a software passkey and
// a running `yugao web` on them.

const originURL = "https://github.com/octo/hello.git"

var bg = context.Background()

type fixture struct {
	t      *testing.T
	repo   *gitfixture.Repo
	bare   string
	fake   *fakegithub.Server
	pulls  *fakegithub.Pulls
	s      *wire.Services
	change string
	key    *softKey
	creds  *memCreds
	srv    *Server
	hc     *http.Client
	csrf   string
	now    *clock
	// pages are the ids of the pages loaded, by their *http.Client. A begin opens its screens
	// first, as the page makes the user do, unless asIs (opened_test.go).
	pages sync.Map
	asIs  bool
}

type clock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *clock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

func (c *clock) add(d time.Duration) {
	c.mu.Lock()
	c.t = c.t.Add(d)
	c.mu.Unlock()
}

func newFixture(t *testing.T, opts ...func(*Options)) *fixture {
	t.Helper()
	return newFixtureOf(t, nil, opts...)
}

// newFixtureOf is newFixture with the services opened with more too.
func newFixtureOf(t *testing.T, more []wire.Option, opts ...func(*Options)) *fixture {
	t.Helper()
	r := gitfixture.New(t)
	r.Write("a.go", "1\n2\n3\n")
	r.Commit("base")
	r.Git("remote", "add", "origin", originURL)
	r.Git("update-ref", "refs/remotes/origin/main", r.OID("main"))
	r.Feature("feat/x", "a.go", "1\ntwo\n3\n")
	bare := filepath.Join(t.TempDir(), "remote.git")
	if out, err := exec.Command("git", "init", "-q", "--bare", bare).CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	// GitHub has the base: an approval to publish binds a base GitHub has (ADR 0100).
	r.Git("push", "-q", bare, "main:refs/heads/main")
	gitrepo.RedirectRepoForTests(t, r.Dir, originURL, bare)
	f := &fixture{t: t, repo: r, bare: bare, fake: fakegithub.New(t), now: &clock{t: time.Now()}}
	f.pulls = f.fake.ServePulls("octo", "hello")
	s, err := wire.Open(bg, r.Dir, append([]wire.Option{wire.WithGitHubClient(func(context.Context) (*github.Client, error) {
		return github.New("gho_test", github.WithEndpoint(f.fake.URL+"/graphql"), github.WithHTTPClient(f.fake.Client()))
	}), wire.WithWriteGap(time.Millisecond), wire.WithEnv(testenv.New(t))}, more...)...)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	f.s = s
	c, err := s.Review.StartReview(bg, actor.AgentCLI, app.StartInput{Head: "feat/x", Title: "二を英語に", Body: "a.go の 2 行目"})
	if err != nil {
		t.Fatal(err)
	}
	f.change = string(c.ID)
	f.key = newSoftKey(t)
	f.creds = &memCreds{counts: map[string]uint32{}, list: []webauthn.Credential{f.key.cred()}}
	o := Options{Publish: s.Publish, Groups: s.Groups, Credentials: f.creds, Now: f.now.Now}
	if s.Cleanup != nil {
		o.Cleanup = s.Cleanup
	}
	for _, fn := range opts {
		fn(&o)
	}
	f.srv = f.start(o)
	f.hc, f.csrf = f.login(f.srv)
	return f
}

func (f *fixture) start(o Options) *Server {
	f.t.Helper()
	srv, err := Start(bg, o)
	if err != nil {
		f.t.Fatal(err)
	}
	f.t.Cleanup(srv.Close)
	return srv
}

var metaCSRF = regexp.MustCompile(`<meta name="yugao-csrf" content="([A-Za-z0-9_-]+)">`)

var metaPage = regexp.MustCompile(`<meta name="yugao-page" content="([A-Za-z0-9_-]+)">`)

var metaRefresh = regexp.MustCompile(`^<!doctype html><meta http-equiv="refresh" content="0;url=([^"]+)">$`)

// followRefresh moves as the browser does after a token's page (a meta refresh to a path of
// the same origin): the page the path answers, or body itself when it is no such page.
func followRefresh(t *testing.T, hc *http.Client, origin string, body []byte) []byte {
	t.Helper()
	m := metaRefresh.FindSubmatch(body)
	if m == nil {
		return body
	}
	resp, err := hc.Get(origin + string(m[1]))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET %s = %d %s", m[1], resp.StatusCode, b)
	}
	return b
}

// login opens the server's URL as the browser does: the token goes into the cookie, and
// the page gives the CSRF token.
func (f *fixture) login(srv *Server) (*http.Client, string) {
	f.t.Helper()
	jar, _ := cookiejar.New(nil)
	hc := &http.Client{Jar: jar, Timeout: time.Minute}
	resp, err := hc.Get(srv.URL())
	if err != nil {
		f.t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		f.t.Fatalf("GET %s = %d %s", srv.URL(), resp.StatusCode, body)
	}
	body = followRefresh(f.t, hc, srv.Origin(), body)
	m := metaCSRF.FindSubmatch(body)
	if m == nil {
		f.t.Fatalf("no CSRF token in %s", body)
	}
	id := metaPage.FindSubmatch(body)
	if id == nil {
		f.t.Fatalf("no id of the page in %s", body)
	}
	f.pages.Store(hc, string(id[1]))
	return hc, string(m[1])
}

// reload loads the page again in hc: its POSTs are the new page's from here.
func (f *fixture) reload(hc *http.Client, srv *Server) string {
	f.t.Helper()
	code, body := f.req(hc, srv, http.MethodGet, "/", nil)
	id := metaPage.FindSubmatch(body)
	if code != http.StatusOK || id == nil {
		f.t.Fatalf("GET / = %d %s", code, body)
	}
	f.pages.Store(hc, string(id[1]))
	return string(id[1])
}

// openScreen opens the screen id on the page of hc.
func (f *fixture) openScreen(hc *http.Client, srv *Server, id string) (int, []byte) {
	f.t.Helper()
	b, _ := json.Marshal(openScreenRequest{ScreenID: id})
	return f.req(hc, srv, http.MethodPost, "/api/screens/open", b)
}

// req is a request to the server with every guard passed; edit changes it.
func (f *fixture) req(hc *http.Client, srv *Server, method, path string, body []byte, edit ...func(*http.Request)) (int, []byte) {
	f.t.Helper()
	if path == "/api/approve/begin" && !f.asIs {
		var in struct {
			Screens []beginScreen `json:"screens"`
		}
		_ = json.Unmarshal(body, &in)
		for _, sc := range in.Screens {
			f.openScreen(hc, srv, sc.ID)
		}
	}
	if id, ok := f.pages.Load(hc); ok && method == http.MethodPost {
		edit = append([]func(*http.Request){func(r *http.Request) { r.Header.Set(pageHeader, id.(string)) }}, edit...)
	}
	resp, err := hc.Do(f.newReq(srv, method, path, body, edit...))
	if err != nil {
		f.t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, b
}

// newReq is the request a page of srv makes (a POST with its headers), after edit.
func (f *fixture) newReq(srv *Server, method, path string, body []byte, edit ...func(*http.Request)) *http.Request {
	f.t.Helper()
	r, err := http.NewRequest(method, srv.Origin()+path, bytes.NewReader(body))
	if err != nil {
		f.t.Fatal(err)
	}
	if method == http.MethodPost {
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Origin", srv.Origin())
		r.Header.Set("X-Yugao-CSRF", f.csrf)
		r.Header.Set("Sec-Fetch-Site", "same-origin")
		if id, ok := f.pages.Load(f.hc); ok {
			r.Header.Set(pageHeader, id.(string))
		}
	}
	for _, e := range edit {
		e(r)
	}
	return r
}

func (f *fixture) post(path string, v any, edit ...func(*http.Request)) (int, []byte) {
	f.t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		f.t.Fatal(err)
	}
	return f.req(f.hc, f.srv, http.MethodPost, path, b, edit...)
}

func (f *fixture) screens() screensJSON {
	f.t.Helper()
	code, b := f.req(f.hc, f.srv, http.MethodGet, "/api/screens", nil)
	if code != http.StatusOK {
		f.t.Fatalf("screens = %d %s", code, b)
	}
	var out screensJSON
	if err := json.Unmarshal(b, &out); err != nil {
		f.t.Fatal(err)
	}
	return out
}

// approvable is the id of the screen of kind the browser may approve.
func (f *fixture) approvable(kind string) string {
	f.t.Helper()
	for _, s := range f.screens().Screens {
		if s.Screen.Kind == kind && s.WebApprovable {
			return s.ID
		}
	}
	f.t.Fatalf("no approvable %s in %+v", kind, f.screens())
	return ""
}

type beginOut struct {
	Session          string      `json:"session"`
	Challenge        string      `json:"challenge"`
	RPID             string      `json:"rp_id"`
	AllowCredentials []string    `json:"allow_credentials"`
	Items            []beginItem `json:"items"`
	Excluded         []excluded  `json:"excluded"`
	Error            string      `json:"error"`
}

func (f *fixture) begin(ids ...string) (int, beginOut) {
	f.t.Helper()
	f.now.add(RefreshGap) // past the gap after the last begin (TestBeginGap checks it)
	code, b := f.post("/api/approve/begin", beginIDs(ids...))
	var out beginOut
	_ = json.Unmarshal(b, &out)
	return code, out
}

// beginIDs is begin's body choosing ids, each at the rev its screen was made with (0: no
// pick yet).
func beginIDs(ids ...string) map[string]any {
	return beginRevs(ids, nil)
}

// beginRevs is begin's body choosing ids at revs (0 for an id revs does not have).
func beginRevs(ids []string, revs map[string]int) map[string]any {
	screens := []beginScreen{}
	for _, id := range ids {
		screens = append(screens, beginScreen{ID: id, Rev: revs[id]})
	}
	return map[string]any{"screens": screens}
}

type finishOut struct {
	Done    bool     `json:"done"`
	Results []result `json:"results"`
	Error   string   `json:"error"`
}

// finish signs the session's challenge with the passkey and sends it.
func (f *fixture) finish(b beginOut) (int, finishOut) {
	f.t.Helper()
	code, body := f.post("/api/approve/finish", f.key.answer(f.srv.Origin(), b))
	var out finishOut
	_ = json.Unmarshal(body, &out)
	return code, out
}

// ops are the change's operations, as the TUI's overview reads them.
func (f *fixture) ops() []readmodel.PublishOp {
	f.t.Helper()
	ov, err := f.s.Query.Overview(bg, actor.AgentCLI, f.change)
	if err != nil {
		f.t.Fatal(err)
	}
	return ov.Outbox
}

// softKey is a software passkey: it answers navigator.credentials.get as a browser and an
// authenticator would.
type softKey struct {
	t     *testing.T
	id    []byte
	priv  *ecdsa.PrivateKey
	count uint32
}

func newSoftKey(t *testing.T) *softKey {
	k, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	id := make([]byte, 16)
	rand.Read(id)
	return &softKey{t: t, id: id, priv: k}
}

func (k *softKey) cred() webauthn.Credential {
	spki, err := x509.MarshalPKIXPublicKey(k.priv.Public())
	if err != nil {
		k.t.Fatal(err)
	}
	return webauthn.Credential{ID: k.id, PublicKey: spki, Alg: webauthn.AlgES256}
}

// answer is finish's body for b's challenge, made at origin.
func (k *softKey) answer(origin string, b beginOut) finishRequest {
	k.count++
	enc := base64.RawURLEncoding.EncodeToString
	cd, _ := json.Marshal(map[string]any{"type": "webauthn.get", "challenge": b.Challenge, "origin": origin, "crossOrigin": false})
	h := sha256.Sum256([]byte("localhost"))
	ad := append(append([]byte{}, h[:]...), 0x05)
	ad = binary.BigEndian.AppendUint32(ad, k.count)
	cdh := sha256.Sum256(cd)
	digest := sha256.Sum256(append(append([]byte{}, ad...), cdh[:]...))
	sig, err := k.priv.Sign(rand.Reader, digest[:], crypto.SHA256)
	if err != nil {
		k.t.Fatal(err)
	}
	return finishRequest{Session: b.Session, CredentialID: enc(k.id), ClientDataJSON: enc(cd), AuthenticatorData: enc(ad),
		Signature: enc(sig)}
}

// memCreds are the registered passkeys in memory (app.WebCredentials).
type memCreds struct {
	mu     sync.Mutex
	list   []webauthn.Credential
	counts map[string]uint32
}

func (m *memCreds) Load() ([]webauthn.Credential, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]webauthn.Credential, len(m.list))
	for i, c := range m.list {
		c.SignCount = m.counts[string(c.ID)]
		out[i] = c
	}
	return out, nil
}
func (m *memCreds) Add(webauthn.Credential) error { return nil }
func (m *memCreds) Remove(id []byte) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.list = nil
	return nil
}
func (m *memCreds) RaiseSignCount(id []byte, count uint32) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(m.list) == 0 {
		return webauthn.ErrUnknownCredential
	}
	if old, ok := m.counts[string(id)]; ok && count <= old && !(count == 0 && old == 0) {
		return webauthn.ErrSignCount
	}
	m.counts[string(id)] = count
	return nil
}
