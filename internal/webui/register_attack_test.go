package webui

import (
	"bytes"
	"context"
	"crypto"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/webauthn"
)

// Attacks on the TUI's registration server (register.go): out of order and concurrent
// requests, bad bodies, a proof that does not match, the guards' headers, and what a
// stopped server does.

// signProof is the proof's body (navigator.credentials.get) with what the test changes:
// the challenge, the origin, the authenticator data's flags and the signing key.
func (c *regClient) signProof(challenge, origin string, flags byte, signer *softKey) finishRequest {
	enc := base64.RawURLEncoding.EncodeToString
	cd, _ := json.Marshal(map[string]any{"type": "webauthn.get", "challenge": challenge, "origin": origin, "crossOrigin": false})
	h := sha256.Sum256([]byte("localhost"))
	ad := append(append([]byte{}, h[:]...), flags)
	ad = binary.BigEndian.AppendUint32(ad, 1)
	cdh := sha256.Sum256(cd)
	digest := sha256.Sum256(append(append([]byte{}, ad...), cdh[:]...))
	sig, err := signer.priv.Sign(rand.Reader, digest[:], crypto.SHA256)
	if err != nil {
		c.t.Fatal(err)
	}
	return finishRequest{CredentialID: enc(c.key.id), ClientDataJSON: enc(cd), AuthenticatorData: enc(ad), Signature: enc(sig)}
}

func (c *regClient) rawPost(path string, body []byte, edit ...func(*http.Request)) int {
	c.t.Helper()
	r, _ := http.NewRequest("POST", c.reg.Origin()+path, bytes.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Origin", c.reg.Origin())
	r.Header.Set("X-Yugao-CSRF", c.csrf)
	for _, e := range edit {
		e(r)
	}
	resp, err := c.hc.Do(r)
	if err != nil {
		c.t.Fatal(err)
	}
	resp.Body.Close()
	return resp.StatusCode
}

func noKey(t *testing.T, reg *Registration) {
	t.Helper()
	if cred, err := received(t, reg); err == nil {
		t.Fatalf("a key was received: %x", cred.ID)
	}
}

func TestAttackRegisterConcurrentProofs(t *testing.T) {
	t.Parallel()
	for i := 0; i < 5; i++ {
		c := startReg(t, RegisterOptions{})
		cr := c.create(c.begin())
		a := c.key.answer(c.reg.Origin(), beginOut{Challenge: cr.Challenge})
		var wg sync.WaitGroup
		var mu sync.Mutex
		ok := 0
		for j := 0; j < 8; j++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				r, _ := http.NewRequest("POST", c.reg.Origin()+"/api/register/proof", bytes.NewReader(mustJSON(a)))
				r.Header.Set("Content-Type", "application/json")
				r.Header.Set("Origin", c.reg.Origin())
				r.Header.Set("X-Yugao-CSRF", c.csrf)
				resp, err := c.hc.Do(r)
				if err != nil {
					return
				}
				resp.Body.Close()
				if resp.StatusCode == 200 {
					mu.Lock()
					ok++
					mu.Unlock()
				}
			}()
		}
		wg.Wait()
		if ok > 1 {
			t.Fatalf("%d proofs were taken", ok)
		}
		cred, err := received(t, c.reg)
		if ok == 1 && err != nil {
			t.Fatalf("a 200 but no key: %v", err)
		}
		if ok == 0 && err == nil {
			t.Fatalf("a key without a 200: %x", cred.ID)
		}
		// The second proof is a second registration: the TUI must not save.
		if !isInterrupted(c.reg) {
			t.Fatal("the extra proofs did not interrupt")
		}
	}
}

func TestAttackRegisterConcurrentCreates(t *testing.T) {
	t.Parallel()
	c := startReg(t, RegisterOptions{})
	b := c.begin()
	var wg sync.WaitGroup
	var mu sync.Mutex
	ok := 0
	for j := 0; j < 8; j++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			code, _ := c.do("POST", "/api/register/create", c.createReq(b.Challenge))
			if code == 200 {
				mu.Lock()
				ok++
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	if ok > 1 {
		t.Fatalf("%d creates were taken", ok)
	}
	if !isInterrupted(c.reg) {
		t.Error("the extra creates did not interrupt")
	}
	noKey(t, c.reg)
}

func TestAttackRegisterOutOfOrder(t *testing.T) {
	t.Parallel()
	cases := map[string]func(c *regClient){
		"create before begin": func(c *regClient) { c.do("POST", "/api/register/create", c.createReq("AAAA")) },
		"proof before begin": func(c *regClient) {
			c.do("POST", "/api/register/proof", c.signProof("AAAA", c.reg.Origin(), 0x05, c.key))
		},
		"proof before create": func(c *regClient) {
			b := c.begin()
			c.do("POST", "/api/register/proof", c.signProof(b.Challenge, c.reg.Origin(), 0x05, c.key))
		},
		"begin after create": func(c *regClient) {
			c.create(c.begin())
			c.do("POST", "/api/register/begin", map[string]any{})
		},
		"create after proof": func(c *regClient) {
			b := c.begin()
			cr := c.create(b)
			c.proof(cr)
			c.do("POST", "/api/register/create", c.createReq(b.Challenge))
		},
	}
	for name, f := range cases {
		t.Run(name, func(t *testing.T) {
			c := startReg(t, RegisterOptions{})
			f(c)
			if !isInterrupted(c.reg) {
				t.Error("not interrupted")
			}
			if name != "create after proof" {
				noKey(t, c.reg)
			}
		})
	}
}

func TestAttackRegisterBadBodies(t *testing.T) {
	t.Parallel()
	huge := `{"x":"` + strings.Repeat("a", MaxBody+10) + `"}`
	cases := map[string][]byte{
		"broken json":     []byte(`{"challenge":`),
		"not json":        []byte(`hello`),
		"unknown field":   []byte(`{"evil":1}`),
		"trailing json":   []byte(`{} {}`),
		"over 64 KiB":     []byte(huge),
		"empty":           nil,
		"null":            []byte(`null`),
		"array":           []byte(`[]`),
		"huge whitespace": []byte("{}" + strings.Repeat(" ", MaxBody+10)),
	}
	for name, body := range cases {
		t.Run("begin "+name, func(t *testing.T) {
			c := startReg(t, RegisterOptions{})
			code := c.rawPost("/api/register/begin", body)
			if name != "null" && name != "empty" && name != "array" && code == 200 {
				t.Fatalf("begin took the body: %d", code)
			}
			if code == 200 {
				// null decodes into the empty struct: a key must still need create and proof.
				noKeyYet(t, c)
				return
			}
			noKey(t, c.reg)
		})
	}
	for name, body := range map[string][]byte{
		"create broken json":   []byte(`{"credential_id":`),
		"create unknown field": []byte(`{"credential_id":"AA","evil":1}`),
		"create over 64 KiB":   []byte(huge),
		"create empty id":      mustJSON(regCreateRequest{}),
		"create not base64":    mustJSON(regCreateRequest{CredentialID: "!!!", ClientDataJSON: "AA", AuthenticatorData: "AA", PublicKey: "AA"}),
		"create id too long": mustJSON(regCreateRequest{CredentialID: base64.RawURLEncoding.EncodeToString(make([]byte, webauthn.MaxCredentialID+1)),
			ClientDataJSON: "AA", AuthenticatorData: "AA", PublicKey: "AA"}),
	} {
		t.Run(name, func(t *testing.T) {
			c := startReg(t, RegisterOptions{})
			c.begin()
			if code := c.rawPost("/api/register/create", body); code == 200 {
				t.Fatal("create took the body")
			}
			noKey(t, c.reg)
		})
	}
	for name, body := range map[string][]byte{
		"proof broken json":   []byte(`{"credential_id":`),
		"proof unknown field": []byte(`{"evil":1}`),
		"proof over 64 KiB":   []byte(huge),
		"proof empty":         []byte(`{}`),
	} {
		t.Run(name, func(t *testing.T) {
			c := startReg(t, RegisterOptions{})
			c.create(c.begin())
			if code := c.rawPost("/api/register/proof", body); code == 200 {
				t.Fatal("proof took the body")
			}
			noKey(t, c.reg)
		})
	}
}

// noKeyYet: after a begin alone, no key came.
func noKeyYet(t *testing.T, c *regClient) {
	t.Helper()
	ctx, cancel := contextWithTimeout(150 * time.Millisecond)
	defer cancel()
	if cred, err := c.reg.Received(ctx); err == nil {
		t.Fatalf("a key after begin alone: %x", cred.ID)
	}
}

func TestAttackRegisterProofMismatches(t *testing.T) {
	t.Parallel()
	other := newSoftKey(t)
	cases := map[string]func(c *regClient, cr regCreateResponse) finishRequest{
		"wrong challenge": func(c *regClient, cr regCreateResponse) finishRequest {
			return c.signProof(base64.RawURLEncoding.EncodeToString([]byte("not the challenge")), c.reg.Origin(), 0x05, c.key)
		},
		"the create's challenge": func(c *regClient, cr regCreateResponse) finishRequest {
			return c.signProof("", c.reg.Origin(), 0x05, c.key)
		},
		"origin 127.0.0.1": func(c *regClient, cr regCreateResponse) finishRequest {
			_, port, _ := net.SplitHostPort(strings.TrimPrefix(c.reg.Origin(), "http://"))
			return c.signProof(cr.Challenge, "http://127.0.0.1:"+port, 0x05, c.key)
		},
		"another port": func(c *regClient, cr regCreateResponse) finishRequest {
			return c.signProof(cr.Challenge, "http://localhost:1", 0x05, c.key)
		},
		"https origin": func(c *regClient, cr regCreateResponse) finishRequest {
			return c.signProof(cr.Challenge, strings.Replace(c.reg.Origin(), "http:", "https:", 1), 0x05, c.key)
		},
		"no user verification": func(c *regClient, cr regCreateResponse) finishRequest {
			return c.signProof(cr.Challenge, c.reg.Origin(), 0x01, c.key)
		},
		"no user presence": func(c *regClient, cr regCreateResponse) finishRequest {
			return c.signProof(cr.Challenge, c.reg.Origin(), 0x04, c.key)
		},
		"another key signs": func(c *regClient, cr regCreateResponse) finishRequest {
			return c.signProof(cr.Challenge, c.reg.Origin(), 0x05, other)
		},
	}
	for name, mk := range cases {
		t.Run(name, func(t *testing.T) {
			c := startReg(t, RegisterOptions{})
			cr := c.create(c.begin())
			if name == "the create's challenge" {
				// the create's challenge is not the proof's
				cr.Challenge = c.begin0Challenge()
			}
			req := mk(c, cr)
			if name == "the create's challenge" {
				req = c.signProof(cr.Challenge, c.reg.Origin(), 0x05, c.key)
			}
			if code, _ := c.do("POST", "/api/register/proof", req); code == 200 {
				t.Fatal("the proof was taken")
			}
			noKey(t, c.reg)
		})
	}
}

// begin0Challenge is the challenge begin gave: a proof signed over it, not over create's
// answer, must fail. (Read back from the registration's own state.)
func (c *regClient) begin0Challenge() string {
	c.reg.mu.Lock()
	defer c.reg.mu.Unlock()
	return base64.RawURLEncoding.EncodeToString(c.reg.created.Challenge)
}

func TestAttackRegisterCreateWithoutUV(t *testing.T) {
	t.Parallel()
	c := startReg(t, RegisterOptions{})
	b := c.begin()
	req := c.createReq(b.Challenge)
	ad, _ := base64.RawURLEncoding.DecodeString(req.AuthenticatorData)
	ad[32] = 0x41 // UP and AT, no UV
	req.AuthenticatorData = base64.RawURLEncoding.EncodeToString(ad)
	code, body := c.do("POST", "/api/register/create", req)
	if code == 200 {
		var cr regCreateResponse
		_ = json.Unmarshal(body, &cr)
		if code, _ := c.proof(cr); code == 200 {
			t.Fatal("a key created without user verification was registered")
		}
	}
	noKey(t, c.reg)
}

func TestAttackRegisterCreateWrongChallengeOrOrigin(t *testing.T) {
	t.Parallel()
	for name, edit := range map[string]func(c *regClient, b regBeginResponse) regCreateRequest{
		"wrong challenge": func(c *regClient, b regBeginResponse) regCreateRequest {
			return c.createReq(base64.RawURLEncoding.EncodeToString([]byte("zzzz")))
		},
		"wrong origin": func(c *regClient, b regBeginResponse) regCreateRequest {
			req := c.createReq(b.Challenge)
			cd, _ := json.Marshal(map[string]any{"type": "webauthn.create", "challenge": b.Challenge, "origin": "http://127.0.0.1:1", "crossOrigin": false})
			req.ClientDataJSON = base64.RawURLEncoding.EncodeToString(cd)
			return req
		},
		"cross origin": func(c *regClient, b regBeginResponse) regCreateRequest {
			req := c.createReq(b.Challenge)
			cd, _ := json.Marshal(map[string]any{"type": "webauthn.create", "challenge": b.Challenge, "origin": c.reg.Origin(), "crossOrigin": true})
			req.ClientDataJSON = base64.RawURLEncoding.EncodeToString(cd)
			return req
		},
		"type get": func(c *regClient, b regBeginResponse) regCreateRequest {
			req := c.createReq(b.Challenge)
			cd, _ := json.Marshal(map[string]any{"type": "webauthn.get", "challenge": b.Challenge, "origin": c.reg.Origin(), "crossOrigin": false})
			req.ClientDataJSON = base64.RawURLEncoding.EncodeToString(cd)
			return req
		},
		"public key garbage": func(c *regClient, b regBeginResponse) regCreateRequest {
			req := c.createReq(b.Challenge)
			req.PublicKey = base64.RawURLEncoding.EncodeToString([]byte("garbage"))
			return req
		},
		"alg none": func(c *regClient, b regBeginResponse) regCreateRequest {
			req := c.createReq(b.Challenge)
			req.Alg = 0
			return req
		},
	} {
		t.Run(name, func(t *testing.T) {
			c := startReg(t, RegisterOptions{})
			b := c.begin()
			code, body := c.do("POST", "/api/register/create", edit(c, b))
			if code == 200 {
				var cr regCreateResponse
				_ = json.Unmarshal(body, &cr)
				if code, _ := c.proof(cr); code == 200 {
					t.Fatal("a bad create was registered")
				}
			}
			noKey(t, c.reg)
		})
	}
}

func TestAttackRegisterSecFetchSite(t *testing.T) {
	t.Parallel()
	for _, v := range []string{"cross-site", "same-site", "none", "", "Cross-Site", "same-origin, cross-site"} {
		t.Run(v, func(t *testing.T) {
			c := startReg(t, RegisterOptions{})
			code, _ := c.do("POST", "/api/register/begin", map[string]any{}, func(r *http.Request) { r.Header.Set("Sec-Fetch-Site", v) })
			if code == 200 {
				t.Fatalf("Sec-Fetch-Site %q was taken", v)
			}
			if !isInterrupted(c.reg) {
				t.Error("not interrupted")
			}
			noKey(t, c.reg)
		})
	}
	t.Run("two headers", func(t *testing.T) {
		c := startReg(t, RegisterOptions{})
		code, _ := c.do("POST", "/api/register/begin", map[string]any{}, func(r *http.Request) {
			r.Header.Add("Sec-Fetch-Site", "same-origin")
			r.Header.Add("Sec-Fetch-Site", "same-origin")
		})
		if code == 200 {
			t.Fatal("two Sec-Fetch-Site headers were taken")
		}
	})
	t.Run("same-origin passes", func(t *testing.T) {
		c := startReg(t, RegisterOptions{})
		code, _ := c.do("POST", "/api/register/begin", map[string]any{}, func(r *http.Request) { r.Header.Set("Sec-Fetch-Site", "same-origin") })
		if code != 200 || isInterrupted(c.reg) {
			t.Errorf("begin = %d", code)
		}
	})
}

func TestAttackRegisterBadOrigins(t *testing.T) {
	t.Parallel()
	for _, o := range []string{"http://127.0.0.1", "null", "", "http://localhost", "http://localhost.evil.test"} {
		t.Run(o, func(t *testing.T) {
			c := startReg(t, RegisterOptions{})
			code, _ := c.do("POST", "/api/register/begin", map[string]any{}, func(r *http.Request) {
				if o == "" {
					r.Header.Del("Origin")
				} else {
					r.Header.Set("Origin", o)
				}
			})
			if code == 200 || !isInterrupted(c.reg) {
				t.Errorf("origin %q: %d, interrupted %v", o, code, isInterrupted(c.reg))
			}
		})
	}
	t.Run("two origins", func(t *testing.T) {
		c := startReg(t, RegisterOptions{})
		code, _ := c.do("POST", "/api/register/begin", map[string]any{}, func(r *http.Request) { r.Header.Add("Origin", c.reg.Origin()) })
		if code == 200 {
			t.Fatal("two Origin headers were taken")
		}
	})
}

// A request interrupting after the key came must not take the key back, and a late
// timeout must not turn it into an error: the TUI looks at Interrupted.
func TestAttackRegisterTimeoutAfterKey(t *testing.T) {
	t.Parallel()
	// (the timeout's timer is a fakeTimers, faketimer_test.go: the registration may take
	// longer than the timeout on a loaded machine, #149)
	const timeout = 2 * time.Second
	ft := &fakeTimers{}
	c := startReg(t, RegisterOptions{Timeout: timeout, afterFunc: ft.afterFunc})
	c.register()
	ft.advance(timeout + 500*time.Millisecond)
	if ft.firedCount() != 1 {
		t.Fatal("the timeout did not run")
	}
	cred, err := received(t, c.reg)
	if err != nil || len(cred.ID) == 0 {
		t.Fatalf("Received after the timeout = %v", err)
	}
}

func TestAttackRegisterClosedServerTakesNothing(t *testing.T) {
	t.Parallel()
	c := startReg(t, RegisterOptions{})
	c.register()
	origin := c.reg.Origin()
	c.reg.Close()
	c.reg.Close() // twice is fine
	select {
	case <-c.reg.Done():
	default:
		t.Fatal("Done is not closed after Close")
	}
	hc := &http.Client{Timeout: 2 * time.Second}
	for _, path := range []string{"/", "/api/register/begin"} {
		resp, err := hc.Post(origin+path, "application/json", strings.NewReader("{}"))
		if err == nil {
			resp.Body.Close()
			t.Errorf("%s answered after Close: %d", path, resp.StatusCode)
		}
	}
	// Both loopback listeners are gone.
	_, port, _ := net.SplitHostPort(strings.TrimPrefix(origin, "http://"))
	for _, addr := range []string{"127.0.0.1:" + port, "[::1]:" + port} {
		if conn, err := net.DialTimeout("tcp", addr, time.Second); err == nil {
			conn.Close()
			t.Errorf("%s still listens", addr)
		}
	}
	if isInterrupted(c.reg) {
		t.Error("closing is not an interruption")
	}
}

func TestAttackRegisterCloseBeforeKey(t *testing.T) {
	t.Parallel()
	c := startReg(t, RegisterOptions{})
	c.begin()
	c.reg.Close()
	if _, err := received(t, c.reg); err == nil {
		t.Fatal("a key after Close")
	}
}

func TestAttackRegisterReceivedIsACopy(t *testing.T) {
	t.Parallel()
	c := startReg(t, RegisterOptions{})
	c.register()
	a, err := received(t, c.reg)
	if err != nil {
		t.Fatal(err)
	}
	want := append([]byte(nil), a.ID...)
	wantPK := append([]byte(nil), a.PublicKey...)
	for i := range a.ID {
		a.ID[i] = 0
	}
	for i := range a.PublicKey {
		a.PublicKey[i] = 0
	}
	for i := range a.AAGUID {
		a.AAGUID[i] = 0
	}
	b, err := received(t, c.reg)
	if err != nil || !bytes.Equal(b.ID, want) || !bytes.Equal(b.PublicKey, wantPK) {
		t.Errorf("Received shares its bytes: %x", b.ID)
	}
	if webauthn.AuthenticatorName(b.AAGUID) == "" {
		t.Error("AAGUID was shared and zeroed")
	}
}

func TestAttackRegisterReceivedHonoursContext(t *testing.T) {
	t.Parallel()
	c := startReg(t, RegisterOptions{})
	ctx, cancel := contextWithTimeout(50 * time.Millisecond)
	defer cancel()
	if _, err := c.reg.Received(ctx); !errors.Is(err, ctx.Err()) {
		t.Errorf("Received = %v", err)
	}
}

func TestAttackRegisterInterruptWinsOverKey(t *testing.T) {
	t.Parallel()
	c := startReg(t, RegisterOptions{})
	b := c.begin()
	cr := c.create(b)
	c.do("POST", "/api/register/begin", map[string]any{}) // the second registration, before the proof
	if code, _ := c.proof(cr); code == 200 {
		t.Fatal("the proof was taken after an interruption")
	}
	if _, err := received(t, c.reg); !errors.Is(err, app.ErrWebRegistrationInterrupted) {
		t.Errorf("Received = %v", err)
	}
}

func TestAttackRegisterRegisteredKeyExcludedAndRefusedAtCreate(t *testing.T) {
	t.Parallel()
	c := startReg(t, RegisterOptions{})
	reg := RegisterOptions{Registered: []webauthn.Credential{c.key.cred()}}
	d := startReg(t, reg)
	d.key = c.key
	b := d.begin()
	if code, _ := d.do("POST", "/api/register/create", d.createReq(b.Challenge)); code == 200 {
		t.Fatal("registered key accepted")
	}
	noKey(t, d.reg)
}

func TestAttackRegisterPagesNeedGET(t *testing.T) {
	t.Parallel()
	c := startReg(t, RegisterOptions{})
	for _, p := range []string{"/", "/register.js", "/app.css"} {
		if code := c.rawPost(p, []byte("{}")); code != http.StatusMethodNotAllowed {
			t.Errorf("POST %s = %d", p, code)
		}
	}
	for _, p := range []string{"/api/register/begin", "/api/register/create", "/api/register/proof"} {
		if code, _ := c.do("GET", p, nil); code != http.StatusMethodNotAllowed {
			t.Errorf("GET %s = %d", p, code)
		}
	}
	for _, p := range []string{"/api/approve/begin", "/api/approve/finish", "/api/screens", "/assets/register.js", "/../server.go"} {
		if code := c.rawPost(p, []byte("{}")); code != 404 && code != 301 && code != 400 {
			t.Errorf("POST %s = %d", p, code)
		}
	}
}

func contextWithTimeout(d time.Duration) (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.Background(), d)
}

func mustJSON(v any) []byte {
	b, err := json.Marshal(v)
	if err != nil {
		panic(fmt.Sprint(err))
	}
	return b
}
