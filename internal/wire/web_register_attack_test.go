package wire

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
	"html"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/approvalkey"
	"github.com/amasok/yugao/internal/webauthn"
	"github.com/amasok/yugao/internal/webui"
	"github.com/amasok/yugao/internal/xdg"
)

// The registration server (webui) and the real passkeys' file (approvalkey, in the test's
// XDG folder): whatever calls the registration off leaves the file as it was, and only the
// TUI's y (the flow below: stop the server, look at Interrupted, then Add) writes it. It
// writes the XDG folder: not parallel.

type browser struct {
	t    *testing.T
	reg  *webui.Registration
	hc   *http.Client
	csrf string
	priv *ecdsa.PrivateKey
	id   []byte
}

var (
	csrfMeta    = regexp.MustCompile(`<meta name="yugao-csrf" content="([A-Za-z0-9_-]+)">`)
	metaRefresh = regexp.MustCompile(`<meta http-equiv="refresh" content="0;url=([^"]+)">`)
)

func openBrowser(t *testing.T, reg *webui.Registration) *browser {
	t.Helper()
	jar, _ := cookiejar.New(nil)
	b := &browser{t: t, reg: reg, hc: &http.Client{Jar: jar, Timeout: time.Minute}, id: make([]byte, 16)}
	rand.Read(b.id)
	var err error
	if b.priv, err = ecdsa.GenerateKey(elliptic.P256(), rand.Reader); err != nil {
		t.Fatal(err)
	}
	resp, err := b.hc.Get(reg.URL())
	if err != nil {
		t.Fatal(err)
	}
	page, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	// The token's page moves on by a meta refresh to the page itself.
	if r := metaRefresh.FindSubmatch(page); r != nil {
		u, _ := url.Parse(reg.URL())
		u.RawQuery = ""
		u.Path = html.UnescapeString(string(r[1]))
		if resp, err = b.hc.Get(u.String()); err != nil {
			t.Fatal(err)
		}
		page, _ = io.ReadAll(resp.Body)
		resp.Body.Close()
	}
	m := csrfMeta.FindSubmatch(page)
	if m == nil {
		t.Fatalf("no CSRF token in the page (%d)", resp.StatusCode)
	}
	b.csrf = string(m[1])
	return b
}

func (b *browser) post(path string, v any) (int, map[string]any) {
	b.t.Helper()
	body, _ := json.Marshal(v)
	r, _ := http.NewRequest("POST", b.reg.Origin()+path, bytes.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Origin", b.reg.Origin())
	r.Header.Set("X-Yugao-CSRF", b.csrf)
	resp, err := b.hc.Do(r)
	if err != nil {
		b.t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	out := map[string]any{}
	_ = json.Unmarshal(raw, &out)
	return resp.StatusCode, out
}

// step runs the page's begin and create; the proof follows with prove.
func (b *browser) stepCreate() string {
	b.t.Helper()
	enc := base64.RawURLEncoding.EncodeToString
	code, begin := b.post("/api/register/begin", map[string]any{})
	if code != 200 {
		b.t.Fatalf("begin = %d", code)
	}
	cd, _ := json.Marshal(map[string]any{"type": "webauthn.create", "challenge": begin["challenge"], "origin": b.reg.Origin(), "crossOrigin": false})
	h := sha256.Sum256([]byte("localhost"))
	ad := append(append([]byte{}, h[:]...), 0x45)
	ad = binary.BigEndian.AppendUint32(ad, 0)
	ad = append(ad, make([]byte, 16)...)
	ad = binary.BigEndian.AppendUint16(ad, uint16(len(b.id)))
	ad = append(ad, b.id...)
	ad = append(ad, 0xa0)
	spki, _ := x509.MarshalPKIXPublicKey(b.priv.Public())
	code, cr := b.post("/api/register/create", map[string]any{"credential_id": enc(b.id), "client_data_json": enc(cd),
		"authenticator_data": enc(ad), "public_key": enc(spki), "alg": webauthn.AlgES256})
	if code != 200 {
		b.t.Fatalf("create = %d %v", code, cr)
	}
	return cr["challenge"].(string)
}

func (b *browser) prove(challenge string) int {
	b.t.Helper()
	enc := base64.RawURLEncoding.EncodeToString
	cd, _ := json.Marshal(map[string]any{"type": "webauthn.get", "challenge": challenge, "origin": b.reg.Origin(), "crossOrigin": false})
	h := sha256.Sum256([]byte("localhost"))
	ad := append(append([]byte{}, h[:]...), 0x05)
	ad = binary.BigEndian.AppendUint32(ad, 1)
	cdh := sha256.Sum256(cd)
	digest := sha256.Sum256(append(append([]byte{}, ad...), cdh[:]...))
	sig, err := b.priv.Sign(rand.Reader, digest[:], crypto.SHA256)
	if err != nil {
		b.t.Fatal(err)
	}
	code, _ := b.post("/api/register/proof", map[string]any{"session": "", "credential_id": enc(b.id), "client_data_json": enc(cd),
		"authenticator_data": enc(ad), "signature": enc(sig)})
	return code
}

func (b *browser) register() {
	b.t.Helper()
	if code := b.prove(b.stepCreate()); code != 200 {
		b.t.Fatalf("proof = %d", code)
	}
}

// tuiY is the key screen's y (tui/webkeys.go regKey): stop the server, then, only when
// nothing broke in, save.
func tuiY(reg *webui.Registration, creds app.WebCredentials, cred webauthn.Credential) error {
	reg.Close()
	select {
	case <-reg.Interrupted():
		return app.ErrWebRegistrationInterrupted
	default:
	}
	return creds.Add(cred)
}

func fileBytes(t *testing.T, path string) []byte {
	t.Helper()
	b, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func realCreds(t *testing.T) *approvalkey.WebCredentials {
	t.Helper()
	key := approvalkey.NewOutsideRepo(filepath.Join(xdg.ConfigDir(tenv(t)), approvalkey.FileName))
	creds := approvalkey.NewWebCredentials(key)
	os.Remove(creds.Path())
	t.Cleanup(func() { os.Remove(creds.Path()) })
	if _, err := key.Sign([]byte("m")); err != nil {
		t.Fatal(err)
	}
	return creds
}

func gotKey(t *testing.T, reg *webui.Registration) webauthn.Credential {
	t.Helper()
	c, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	cred, err := reg.Received(c)
	if err != nil {
		t.Fatal(err)
	}
	return cred
}

func TestAttackWebRegisterOnlyYWritesTheFile(t *testing.T) {
	t.Parallel()
	creds := realCreds(t)
	// A key is registered already: the file exists, and must stay byte for byte.
	old := newBrowserKey(t)
	if err := creds.Add(old); err != nil {
		t.Fatal(err)
	}
	before := fileBytes(t, creds.Path())
	if len(before) == 0 {
		t.Fatal("no file")
	}
	registered, _ := creds.Load()

	hit := map[string]func(t *testing.T, b *browser){
		"second begin": func(t *testing.T, b *browser) { b.post("/api/register/begin", map[string]any{}) },
		"second create": func(t *testing.T, b *browser) {
			b.post("/api/register/create", map[string]any{"credential_id": "AA"})
		},
		"token again": func(t *testing.T, b *browser) {
			if resp, err := http.Get(b.reg.URL()); err == nil {
				resp.Body.Close()
			}
		},
		"csrf": func(t *testing.T, b *browser) {
			b.csrf = "wrong"
			b.post("/api/register/begin", map[string]any{})
		},
		"no cookie": func(t *testing.T, b *browser) {
			r, _ := http.NewRequest("GET", b.reg.Origin()+"/", nil)
			if resp, err := http.DefaultClient.Do(r); err == nil {
				resp.Body.Close()
			}
		},
		"cross-site": func(t *testing.T, b *browser) {
			body, _ := json.Marshal(map[string]any{})
			r, _ := http.NewRequest("POST", b.reg.Origin()+"/api/register/begin", bytes.NewReader(body))
			r.Header.Set("Content-Type", "application/json")
			r.Header.Set("Origin", b.reg.Origin())
			r.Header.Set("X-Yugao-CSRF", b.csrf)
			r.Header.Set("Sec-Fetch-Site", "cross-site")
			if resp, err := b.hc.Do(r); err == nil {
				resp.Body.Close()
			}
		},
		"127.0.0.1 origin": func(t *testing.T, b *browser) {
			r, _ := http.NewRequest("POST", b.reg.Origin()+"/api/register/begin", bytes.NewReader([]byte("{}")))
			r.Header.Set("Content-Type", "application/json")
			r.Header.Set("Origin", "http://127.0.0.1:1")
			r.Header.Set("X-Yugao-CSRF", b.csrf)
			if resp, err := b.hc.Do(r); err == nil {
				resp.Body.Close()
			}
		},
	}
	for name, f := range hit {
		t.Run("interrupted after the key: "+name, func(t *testing.T) {
			reg, err := webui.StartRegistration(context.Background(), webui.RegisterOptions{Registered: registered})
			if err != nil {
				t.Fatal(err)
			}
			defer reg.Close()
			b := openBrowser(t, reg)
			b.register()
			cred := gotKey(t, reg)
			f(t, b)
			select {
			case <-reg.Interrupted():
			case <-time.After(2 * time.Second):
				t.Fatal("not interrupted")
			}
			if err := tuiY(reg, creds, cred); err == nil {
				t.Fatal("the TUI saved after an interruption")
			}
			if !bytes.Equal(before, fileBytes(t, creds.Path())) {
				t.Fatal("the passkeys' file changed")
			}
		})
	}

	t.Run("n", func(t *testing.T) {
		reg, err := webui.StartRegistration(context.Background(), webui.RegisterOptions{Registered: registered})
		if err != nil {
			t.Fatal(err)
		}
		b := openBrowser(t, reg)
		b.register()
		gotKey(t, reg)
		reg.Close() // n
		if !bytes.Equal(before, fileBytes(t, creds.Path())) {
			t.Fatal("the passkeys' file changed on n")
		}
	})

	t.Run("timeout", func(t *testing.T) {
		reg, err := webui.StartRegistration(context.Background(), webui.RegisterOptions{Registered: registered, Timeout: 100 * time.Millisecond})
		if err != nil {
			t.Fatal(err)
		}
		defer reg.Close()
		c, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if _, err := reg.Received(c); err == nil {
			t.Fatal("a key without a registration")
		}
		if !bytes.Equal(before, fileBytes(t, creds.Path())) {
			t.Fatal("the passkeys' file changed on a timeout")
		}
	})

	t.Run("the same key again", func(t *testing.T) {
		reg, err := webui.StartRegistration(context.Background(), webui.RegisterOptions{Registered: registered})
		if err != nil {
			t.Fatal(err)
		}
		defer reg.Close()
		b := openBrowser(t, reg)
		b.id = old.ID
		enc := base64.RawURLEncoding.EncodeToString
		_, begin := b.post("/api/register/begin", map[string]any{})
		cd, _ := json.Marshal(map[string]any{"type": "webauthn.create", "challenge": begin["challenge"], "origin": b.reg.Origin(), "crossOrigin": false})
		code, _ := b.post("/api/register/create", map[string]any{"credential_id": enc(old.ID), "client_data_json": enc(cd),
			"authenticator_data": "AA", "public_key": enc(old.PublicKey), "alg": webauthn.AlgES256})
		if code == 200 {
			t.Fatal("a registered key was taken again")
		}
		c, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if _, err := reg.Received(c); err == nil {
			t.Fatal("received a key")
		}
		if !bytes.Equal(before, fileBytes(t, creds.Path())) {
			t.Fatal("the passkeys' file changed")
		}
	})

	t.Run("y saves one key, and only then", func(t *testing.T) {
		reg, err := webui.StartRegistration(context.Background(), webui.RegisterOptions{Registered: registered})
		if err != nil {
			t.Fatal(err)
		}
		b := openBrowser(t, reg)
		b.register()
		cred := gotKey(t, reg)
		if !bytes.Equal(before, fileBytes(t, creds.Path())) {
			t.Fatal("the file changed before y")
		}
		if err := tuiY(reg, creds, cred); err != nil {
			t.Fatal(err)
		}
		list, err := creds.Load()
		if err != nil || len(list) != 2 || !bytes.Equal(list[1].ID, b.id) {
			t.Fatalf("keys after y = %v, %v", len(list), err)
		}
	})
}

func newBrowserKey(t *testing.T) webauthn.Credential {
	t.Helper()
	pk, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	spki, _ := x509.MarshalPKIXPublicKey(pk.Public())
	id := make([]byte, 16)
	rand.Read(id)
	return webauthn.Credential{ID: id, PublicKey: spki, Alg: webauthn.AlgES256}
}

// With no key registered yet, an interrupted registration creates no file at all.
func TestAttackWebRegisterNoFileWhenCalledOff(t *testing.T) {
	t.Parallel()
	creds := realCreds(t)
	reg, err := webui.StartRegistration(context.Background(), webui.RegisterOptions{})
	if err != nil {
		t.Fatal(err)
	}
	b := openBrowser(t, reg)
	b.register()
	cred := gotKey(t, reg)
	b.post("/api/register/begin", map[string]any{})
	if err := tuiY(reg, creds, cred); err == nil {
		t.Fatal("saved")
	}
	if _, err := os.Stat(creds.Path()); !os.IsNotExist(err) {
		t.Fatalf("the passkeys' file was made: %v", err)
	}
}
