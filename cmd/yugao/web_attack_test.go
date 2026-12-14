package main

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/approvalkey"
	"github.com/amasok/yugao/internal/cli"
	"github.com/amasok/yugao/internal/env"
	"github.com/amasok/yugao/internal/testsupport/gitfixture"
	"github.com/amasok/yugao/internal/webauthn"
	"github.com/amasok/yugao/internal/webui"
	"github.com/amasok/yugao/internal/xdg"
)

type webEnv struct {
	repo    *gitfixture.Repo
	cfg     string
	started *bool
}

func newWebEnv(t *testing.T) *webEnv {
	t.Helper()
	r := gitfixture.New(t)
	r.Write("a.go", "1\n")
	r.Commit("base")
	t.Chdir(r.Dir)
	cfg := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", cfg)
	started := false
	webStarted = func(s *webui.Server) { started = true; s.Close() }
	t.Cleanup(func() { webStarted = func(*webui.Server) {} })
	return &webEnv{repo: r, cfg: cfg, started: &started}
}

func (e *webEnv) config(t *testing.T, body string) {
	t.Helper()
	dir := filepath.Join(e.cfg, "yugao")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "config.toml"), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

func (e *webEnv) passkey(t *testing.T, withKey bool) *approvalkey.Key {
	t.Helper()
	key := approvalkey.NewOutsideRepo(filepath.Join(xdg.ConfigDir(env.OS()), approvalkey.FileName))
	if withKey {
		if _, err := key.Sign([]byte("m")); err != nil {
			t.Fatal(err)
		}
	}
	pk, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	spki, _ := x509.MarshalPKIXPublicKey(pk.Public())
	creds := approvalkey.NewWebCredentials(key)
	if err := os.MkdirAll(filepath.Dir(creds.Path()), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := creds.Add(webauthn.Credential{ID: []byte("0123456789abcdef"), PublicKey: spki, Alg: webauthn.AlgES256}); err != nil {
		t.Fatal(err)
	}
	if !withKey { // adding a passkey may make the key: take it away
		if err := os.Remove(key.Path()); err != nil && !os.IsNotExist(err) {
			t.Fatal(err)
		}
	}
	return key
}

func runWebCmd(args ...string) (stdout, stderr string, err error) {
	var out, errOut bytes.Buffer
	root := newRoot(&out, &errOut)
	root.SetArgs(append([]string{"web"}, args...))
	err = root.Execute()
	return out.String(), errOut.String(), err
}

// Every way of not being allowed to start: exit code 2, nothing printed to stdout (no
// URL), nothing listening.
func TestAttackWebRefusals(t *testing.T) {
	cases := map[string]func(t *testing.T, e *webEnv){
		"explicit false":  func(t *testing.T, e *webEnv) { e.config(t, "[web_approval]\nenabled = false\n"); e.passkey(t, true) },
		"section absent":  func(t *testing.T, e *webEnv) { e.config(t, "[review]\n"); e.passkey(t, true) },
		"no config file":  func(t *testing.T, e *webEnv) { e.passkey(t, true) },
		"enabled no key":  func(t *testing.T, e *webEnv) { e.config(t, "[web_approval]\nenabled = true\n"); e.passkey(t, false) },
		"enabled nothing": func(t *testing.T, e *webEnv) { e.config(t, "[web_approval]\nenabled = true\n") },
		"enabled string":  func(t *testing.T, e *webEnv) { e.config(t, "[web_approval]\nenabled = \"true\"\n"); e.passkey(t, true) },
		"broken toml":     func(t *testing.T, e *webEnv) { e.config(t, "[web_approval\nenabled = true\n"); e.passkey(t, true) },
		"key readable by others": func(t *testing.T, e *webEnv) {
			e.config(t, "[web_approval]\nenabled = true\n")
			k := e.passkey(t, true)
			if err := os.Chmod(k.Path(), 0o644); err != nil {
				t.Fatal(err)
			}
		},
	}
	for name, setup := range cases {
		t.Run(name, func(t *testing.T) {
			e := newWebEnv(t)
			setup(t, e)
			for _, args := range [][]string{{"--print-url"}, {}} {
				opened := false
				openLoopback = func(env.Env, string) error { opened = true; return nil }
				out, errOut, err := runWebCmd(args...)
				if cli.ExitCode(err) != 2 || errOut == "" && err == nil {
					t.Errorf("%v: exit %d, err %v, %q", args, cli.ExitCode(err), err, errOut)
				}
				if strings.Contains(out, "localhost") || *e.started || opened {
					t.Errorf("%v: it started: %q", args, out)
				}
			}
		})
	}
}

// Outside a repository (a plain folder) the cross-repo web starts (openspec/changes/
// web-anywhere design.md 2 章), on the same conditions: without a passkey nothing starts.
func TestAttackWebOutsideRepo(t *testing.T) {
	e := newWebEnv(t)
	e.config(t, "[web_approval]\nenabled = true\n")
	t.Chdir(t.TempDir())
	out, _, err := runWebCmd("--print-url")
	if cli.ExitCode(err) != 2 || strings.Contains(out, "localhost") || *e.started {
		t.Errorf("outside without a passkey: exit %d %v %q", cli.ExitCode(err), err, out)
	}
	e.passkey(t, true)
	out, errOut, err := runWebCmd("--print-url")
	if err != nil || !strings.Contains(out, "localhost") || !*e.started || !strings.Contains(errOut, "登録した 0 のリポジトリ") {
		t.Errorf("outside: %v %q %q", err, out, errOut)
	}
}

// Allowed: --print-url prints the URL (with its token) to stdout only and opens no
// browser; without it the browser is opened with the URL and the token is printed nowhere.
func TestAttackWebStarts(t *testing.T) {
	e := newWebEnv(t)
	e.config(t, "[web_approval]\nenabled = true\n")
	e.passkey(t, true)
	opened := ""
	openLoopback = func(_ env.Env, u string) error { opened = u; return nil }
	out, errOut, err := runWebCmd("--print-url")
	if err != nil || !*e.started || opened != "" {
		t.Fatalf("print-url: %v started=%v opened=%q %s", err, *e.started, opened, errOut)
	}
	if !strings.HasPrefix(out, "http://localhost:") || !strings.Contains(out, "/?t=") {
		t.Errorf("stdout = %q", out)
	}
	tok := out[strings.Index(out, "?t=")+3:]
	if strings.Contains(errOut, strings.TrimSpace(tok)) {
		t.Error("the token is on stderr")
	}
	*e.started = false
	out, errOut, err = runWebCmd()
	if err != nil || !*e.started || !strings.HasPrefix(opened, "http://localhost:") {
		t.Fatalf("open: %v started=%v opened=%q", err, *e.started, opened)
	}
	if out != "" || strings.Contains(errOut, "?t=") {
		t.Errorf("the URL was printed: %q %q", out, errOut)
	}
}
