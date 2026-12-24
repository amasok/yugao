package webui

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/cookiejar"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/webauthn"
)

// regClient is a browser on a registration's page.
type regClient struct {
	t    *testing.T
	reg  *Registration
	hc   *http.Client
	csrf string
	key  *softKey
}

func startReg(t *testing.T, opt RegisterOptions) *regClient {
	t.Helper()
	reg, err := StartRegistration(context.Background(), opt)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(reg.Close)
	jar, _ := cookiejar.New(nil)
	c := &regClient{t: t, reg: reg, hc: &http.Client{Jar: jar, Timeout: time.Minute}, key: newSoftKey(t)}
	resp, err := c.hc.Get(reg.URL())
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode == 200 {
		body = followRefresh(t, c.hc, reg.Origin(), body)
	}
	m := metaCSRF.FindSubmatch(body)
	if resp.StatusCode != 200 || m == nil {
		t.Fatalf("GET %s = %d %s", reg.URL(), resp.StatusCode, body)
	}
	c.csrf = string(m[1])
	return c
}

func (c *regClient) do(method, path string, v any, edit ...func(*http.Request)) (int, []byte) {
	c.t.Helper()
	var body []byte
	if v != nil {
		body, _ = json.Marshal(v)
	}
	r, _ := http.NewRequest(method, c.reg.Origin()+path, bytes.NewReader(body))
	if method == http.MethodPost {
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Origin", c.reg.Origin())
		r.Header.Set("X-Yugao-CSRF", c.csrf)
	}
	for _, e := range edit {
		e(r)
	}
	resp, err := c.hc.Do(r)
	if err != nil {
		c.t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, b
}

func (c *regClient) begin() regBeginResponse {
	c.t.Helper()
	code, b := c.do("POST", "/api/register/begin", map[string]any{})
	var out regBeginResponse
	if code != 200 || json.Unmarshal(b, &out) != nil {
		c.t.Fatalf("begin = %d %s", code, b)
	}
	return out
}

// createReq is what the browser sends after navigator.credentials.create.
func (c *regClient) createReq(challenge string) regCreateRequest {
	enc := base64.RawURLEncoding.EncodeToString
	cd, _ := json.Marshal(map[string]any{"type": "webauthn.create", "challenge": challenge, "origin": c.reg.Origin(),
		"crossOrigin": false})
	h := sha256.Sum256([]byte("localhost"))
	ad := append(append([]byte{}, h[:]...), 0x45) // UP, UV, AT
	ad = binary.BigEndian.AppendUint32(ad, 0)
	aaguid, _ := hex.DecodeString("fbfc3007154e4ecc8c0b6e020557d7bd")
	ad = append(ad, aaguid...)
	ad = binary.BigEndian.AppendUint16(ad, uint16(len(c.key.id)))
	ad = append(ad, c.key.id...)
	ad = append(ad, 0xa0) // (the COSE key is not read)
	cred := c.key.cred()
	return regCreateRequest{CredentialID: enc(c.key.id), ClientDataJSON: enc(cd), AuthenticatorData: enc(ad),
		PublicKey: enc(cred.PublicKey), Alg: webauthn.AlgES256}
}

func (c *regClient) create(b regBeginResponse) regCreateResponse {
	c.t.Helper()
	code, body := c.do("POST", "/api/register/create", c.createReq(b.Challenge))
	var out regCreateResponse
	if code != 200 || json.Unmarshal(body, &out) != nil {
		c.t.Fatalf("create = %d %s", code, body)
	}
	return out
}

func (c *regClient) proof(cr regCreateResponse) (int, []byte) {
	c.t.Helper()
	a := c.key.answer(c.reg.Origin(), beginOut{Challenge: cr.Challenge})
	return c.do("POST", "/api/register/proof", a)
}

// register goes through the page's three steps.
func (c *regClient) register() {
	c.t.Helper()
	if code, b := c.proof(c.create(c.begin())); code != 200 {
		c.t.Fatalf("proof = %d %s", code, b)
	}
}

func received(t *testing.T, reg *Registration) (webauthn.Credential, error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return reg.Received(ctx)
}

// isInterrupted reports whether a request answered so far broke in: the registration is
// called off before such a request is answered.
func isInterrupted(reg *Registration) bool {
	select {
	case <-reg.Interrupted():
		return true
	default:
		return false
	}
}

func TestRegistrationReceivesTheProvenKey(t *testing.T) {
	t.Parallel()
	c := startReg(t, RegisterOptions{})
	c.register()
	cred, err := received(t, c.reg)
	if err != nil {
		t.Fatal(err)
	}
	want := c.key.cred()
	if !bytes.Equal(cred.ID, want.ID) || !bytes.Equal(cred.PublicKey, want.PublicKey) || cred.Alg != webauthn.AlgES256 ||
		cred.SignCount != 1 || webauthn.AuthenticatorName(cred.AAGUID) != "iCloud キーチェーン" {
		t.Errorf("received %+v", cred)
	}
	if isInterrupted(c.reg) {
		t.Error("interrupted without a request breaking in")
	}
}

// design.md 3.1 の 4: after the key came, anything that breaks in calls it off.
func TestRegistrationInterruptedAfterTheKey(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		hit  func(c *regClient)
	}{
		{"second begin", func(c *regClient) { c.do("POST", "/api/register/begin", map[string]any{}) }},
		{"broken begin", func(c *regClient) {
			c.do("POST", "/api/register/begin", nil, func(r *http.Request) {
				r.Body, r.ContentLength = io.NopCloser(strings.NewReader("{")), 1
			})
		}},
		{"second create", func(c *regClient) { c.do("POST", "/api/register/create", c.createReq("x")) }},
		{"token again", func(c *regClient) {
			resp, err := http.Get(c.reg.URL())
			if err == nil {
				resp.Body.Close()
			}
		}},
		{"no cookie", func(c *regClient) {
			r, _ := http.NewRequest("GET", c.reg.Origin()+"/", nil)
			resp, err := http.DefaultClient.Do(r)
			if err == nil {
				resp.Body.Close()
			}
		}},
		{"csrf", func(c *regClient) {
			c.do("POST", "/api/register/begin", map[string]any{}, func(r *http.Request) { r.Header.Set("X-Yugao-CSRF", "x") })
		}},
		{"origin", func(c *regClient) {
			c.do("POST", "/api/register/begin", map[string]any{}, func(r *http.Request) { r.Header.Set("Origin", "http://localhost:1") })
		}},
		{"content type", func(c *regClient) {
			c.do("POST", "/api/register/begin", map[string]any{}, func(r *http.Request) { r.Header.Set("Content-Type", "text/plain") })
		}},
		{"host", func(c *regClient) {
			c.do("GET", "/", nil, func(r *http.Request) { r.Host = "127.0.0.1" })
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c := startReg(t, RegisterOptions{})
			c.register()
			if _, err := received(t, c.reg); err != nil {
				t.Fatal(err)
			}
			tc.hit(c)
			if !isInterrupted(c.reg) {
				t.Fatal("not interrupted")
			}
		})
	}
}

func TestRegistrationInterruptedBeforeTheKey(t *testing.T) {
	t.Parallel()
	c := startReg(t, RegisterOptions{})
	b := c.begin()
	c.do("POST", "/api/register/begin", map[string]any{}) // a second registration
	if code, _ := c.do("POST", "/api/register/create", c.createReq(b.Challenge)); code == 200 {
		t.Error("create after the interruption was taken")
	}
	if _, err := received(t, c.reg); !errors.Is(err, app.ErrWebRegistrationInterrupted) {
		t.Errorf("Received = %v", err)
	}
}

// The timeout's timer is a fakeTimers (faketimer_test.go): startReg's first GET may take
// longer than the timeout on a loaded machine (#149).
func TestRegistrationTimesOut(t *testing.T) {
	t.Parallel()
	const timeout = 2 * time.Second
	ft := &fakeTimers{}
	c := startReg(t, RegisterOptions{Timeout: timeout, afterFunc: ft.afterFunc})
	ft.advance(timeout - time.Millisecond)
	select {
	case <-c.reg.finished:
		t.Fatal("timed out before the timeout")
	default:
	}
	ft.advance(time.Millisecond)
	if _, err := received(t, c.reg); !errors.Is(err, app.ErrWebRegistrationTimeout) {
		t.Errorf("Received = %v", err)
	}
	select {
	case <-c.reg.Done():
	case <-time.After(10 * time.Second):
		t.Error("the server did not stop")
	}
}

// The default timer (time.AfterFunc) times the registration out on the wall clock. No
// request is made, so nothing has to happen before the timeout, however loaded the machine.
func TestRegistrationTimesOutOnTheWallClock(t *testing.T) {
	t.Parallel()
	reg, err := StartRegistration(context.Background(), RegisterOptions{Timeout: 300 * time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(reg.Close)
	if _, err := received(t, reg); !errors.Is(err, app.ErrWebRegistrationTimeout) {
		t.Errorf("Received = %v", err)
	}
	select {
	case <-reg.Done():
	case <-time.After(10 * time.Second):
		t.Error("the server did not stop")
	}
}

// The proof must be signed by the key create returned: a public key that is not the
// signer's (a virtual authenticator's word) is not registered.
func TestRegistrationRefusesAProofOfAnotherKey(t *testing.T) {
	t.Parallel()
	c := startReg(t, RegisterOptions{})
	cr := c.create(c.begin())
	other := newSoftKey(t)
	other.id = c.key.id
	a := other.answer(c.reg.Origin(), beginOut{Challenge: cr.Challenge})
	if code, _ := c.do("POST", "/api/register/proof", a); code == 200 {
		t.Fatal("a proof of another key was taken")
	}
	if _, err := received(t, c.reg); err == nil {
		t.Fatal("received a key")
	}
}

func TestRegistrationRefusesARegisteredKey(t *testing.T) {
	t.Parallel()
	key := newSoftKey(t)
	c := startReg(t, RegisterOptions{Registered: []webauthn.Credential{key.cred()}})
	c.key = key
	b := c.begin()
	if len(b.Exclude) != 1 || b.Exclude[0] != base64.RawURLEncoding.EncodeToString(key.id) {
		t.Errorf("exclude = %v", b.Exclude)
	}
	if code, _ := c.do("POST", "/api/register/create", c.createReq(b.Challenge)); code == 200 {
		t.Fatal("a registered key was taken again")
	}
	if _, err := received(t, c.reg); err == nil {
		t.Fatal("received a key")
	}
}

// The browser asks for its icon on its own: that is no interruption.
func TestRegistrationFaviconIsNoInterruption(t *testing.T) {
	t.Parallel()
	c := startReg(t, RegisterOptions{})
	r, _ := http.NewRequest("GET", c.reg.Origin()+"/favicon.ico", nil)
	resp, err := http.DefaultClient.Do(r)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 404 || isInterrupted(c.reg) {
		t.Errorf("favicon = %d, interrupted %v", resp.StatusCode, isInterrupted(c.reg))
	}
}

func TestRegistrationPage(t *testing.T) {
	t.Parallel()
	c := startReg(t, RegisterOptions{})
	code, page := c.do("GET", "/", nil)
	if code != 200 || !strings.Contains(string(page), "/register.js") || !strings.Contains(string(page), c.csrf) {
		t.Errorf("page = %d %s", code, page)
	}
	js, err := assets.ReadFile("assets/register.js")
	if err != nil {
		t.Fatal(err)
	}
	src := string(js)
	if !strings.Contains(src, "navigator.webdriver") || !strings.Contains(src, `userVerification: "required"`) ||
		!strings.Contains(src, `attestation: "none"`) {
		t.Error("the page does not refuse a driven browser or ask for the user's verification")
	}
	if strings.Contains(src, "innerHTML") || strings.Contains(src, "eval(") || strings.Contains(src, "new Function") {
		t.Error("the page draws or runs text it reads")
	}
	// The approval's API is not there.
	if code, _ := c.do("GET", "/api/screens", nil); code != 404 {
		t.Errorf("/api/screens = %d", code)
	}
}
