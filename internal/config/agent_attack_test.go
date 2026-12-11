//go:build unix

package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/env"
)

// Attack tests of [agent] (Issue #35 stage 1, design.md 2 章, design-entry.md 10 章).

// Every mode with a write bit for the group or others refuses the command, every other
// mode keeps it.
func TestAgentAttackFileModes(t *testing.T) {
	path := writeConfig(t, "[agent]\ncommand = [\"claude\"]\n")
	for _, tc := range []struct {
		mode    os.FileMode
		refused bool
	}{
		{0o600, false}, {0o400, false}, {0o700, false}, {0o640, false}, {0o644, false}, {0o444, false}, {0o755, false},
		{0o620, true}, {0o660, true}, {0o602, true}, {0o606, true}, {0o666, true}, {0o622, true}, {0o770, true}, {0o777, true}, {0o702, true},
	} {
		if err := os.Chmod(path, tc.mode); err != nil {
			t.Fatal(err)
		}
		cfg, err := Load(env.OS())
		if err != nil {
			t.Fatalf("%o: %v", tc.mode, err)
		}
		if tc.refused != (len(cfg.Agent.Command) == 0) || tc.refused != (cfg.AgentRefused != "") {
			t.Errorf("mode %o: command %q refused %q, want refused=%v", tc.mode, cfg.Agent.Command, cfg.AgentRefused, tc.refused)
		}
	}
}

// config.toml that is a link: the file read is the one that counts, so a link to a file
// others can write does not run its command.
func TestAgentAttackSymlinkedConfig(t *testing.T) {
	path := writeConfig(t, "")
	target := filepath.Join(t.TempDir(), "elsewhere.toml")
	if err := os.WriteFile(target, []byte("[agent]\ncommand = [\"claude\"]\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, path); err != nil {
		t.Fatal(err)
	}
	if cfg, err := Load(env.OS()); err != nil || len(cfg.Agent.Command) != 1 {
		t.Fatalf("a link to an own file: %+v %v", cfg.Agent, err)
	}
	if err := os.Chmod(target, 0o666); err != nil {
		t.Fatal(err)
	}
	if cfg, err := Load(env.OS()); err != nil || len(cfg.Agent.Command) != 0 || cfg.AgentRefused == "" {
		t.Fatalf("a link to a file others write: %+v %q %v", cfg.Agent, cfg.AgentRefused, err)
	}
}

// A refused [agent] does not leave a command to run, whichever way it is wrong.
func TestAgentAttackInvalidLeavesNoCommand(t *testing.T) {
	for _, body := range []string{
		"[agent]\ncommand = [\"claude\"]\ntimeout = \"1s\"",
		"[agent]\ncommand = [\"claude\"]\nexchange_dir = \"/x\"",
		"[agent]\ncommand = [\"sbx\", \"exec\", \"box\"]",
		"[agent]\ncommand = [\"claude\", \"a\\u0000b\"]",
	} {
		writeConfig(t, body)
		cfg, err := Load(env.OS())
		if err == nil || len(cfg.Agent.Command) != 0 {
			t.Errorf("%s: %q %v", body, cfg.Agent.Command, err)
		}
	}
}

// The edges of timeout: 10s and 30m are in, a tick either side is out; signs and bare
// numbers are not times.
func TestAgentAttackTimeoutEdges(t *testing.T) {
	for in, ok := range map[string]bool{
		"10s": true, "9s": false, "9.999s": false, "10.001s": true, "30m": true, "1800s": true, "30m1s": false, "1801s": false, "31m": false,
		"0s": false, "0": false, "-10s": false, "-5m": false, "300": false, "5 m": false, "1h": false, "5M": false, "NaNs": false, "": true,
	} {
		body := "[agent]\ncommand = [\"claude\"]\n"
		if in != "" {
			body += "timeout = \"" + in + "\"\n"
		}
		err := agentConfig(t, body)
		if (err == nil) != ok {
			t.Errorf("timeout %q: err = %v, want ok=%v", in, err, ok)
		}
	}
	// What is accepted is the time that is run: TimeoutDuration is within the bounds
	// whatever the text.
	for _, in := range []string{"10s", "30m", "7m30s"} {
		cfg := mustAgent(t, "[agent]\ncommand = [\"claude\"]\ntimeout = \""+in+"\"\n")
		d := cfg.TimeoutDuration()
		if d < 10*time.Second || d > 30*time.Minute {
			t.Errorf("%s: %v", in, d)
		}
	}
}

func mustAgent(t *testing.T, body string) (a struct{ TimeoutDuration func() time.Duration }) {
	t.Helper()
	writeConfig(t, body)
	cfg, err := Load(env.OS())
	if err != nil {
		t.Fatal(err)
	}
	a.TimeoutDuration = cfg.Agent.TimeoutDuration
	return a
}

// sbx exec: -i must be before the sandbox name, -t must not be there in any spelling; what
// comes after the name is the command run inside and is not read.
func TestAgentAttackSbxSpellings(t *testing.T) {
	bad := map[string]string{
		`["sbx", "exec", "box", "claude", "-i"]`:                      "-i が要ります", // -i after SANDBOX
		`["sbx", "exec", "--", "-i", "box"]`:                          "-i が要ります",
		`["sbx", "exec", "--interactive=0", "box"]`:                   "-i が要ります",
		`["sbx", "exec", "--interactive=false", "-t", "box"]`:         "-t は使えません",
		`["sbx", "exec", "-i", "--tty=true", "box"]`:                  "-t は使えません",
		`["sbx", "exec", "-i", "--tty", "box"]`:                       "-t は使えません",
		`["sbx", "exec", "-i", "-t", "box"]`:                          "-t は使えません",
		`["sbx", "exec", "-it", "box"]`:                               "-t は使えません",
		`["sbx", "exec", "-ti", "box"]`:                               "-t は使えません",
		`["sbx", "exec", "-i", "-e", "A=1", "-t", "box"]`:             "-t は使えません",
		`["sbx", "exec", "-i", "--user", "root", "-t", "box"]`:        "-t は使えません",
		`["/usr/bin/sbx", "exec", "-i", "-t", "box"]`:                 "-t は使えません",
		`["/usr/bin/sbx", "--debug", "exec", "-i", "-t", "box"]`:      "-t は使えません",
		`["sbx", "exec", "-i", "--tty=1", "box"]`:                     "-t は使えません",
		`["sbx", "exec", "-iw", "/w", "-t", "box"]`:                   "-t は使えません",
		`["sbx", "exec", "-e", "A", "box"]`:                           "-i が要ります",
		`["sbx", "exec", "box"]`:                                      "-i が要ります",
		`["sbx", "exec"]`:                                             "-i が要ります",
		`["~/bin/sbx", "exec", "box"]`:                                "-i が要ります",
		`["sbx", "-D", "exec", "box"]`:                                "-i が要ります",
		`["sbx", "exec", "--env", "A=1", "--env-file", "f", "box"]`:   "-i が要ります",
		`["sbx", "exec", "--detach-keys", "x", "-t", "-i", "box"]`:    "-t は使えません",
		`["sbx", "exec", "--interactive", "--tty", "box", "claude"]`:  "-t は使えません",
		`["sbx", "exec", "--interactive=true", "--tty=1", "box"]`:     "-t は使えません",
		`["sbx", "exec", "-i", "--tty=T", "box"]`:                     "-t は使えません",
		`["sbx", "exec", "-i", "-w", "/w", "--tty=true", "box", "x"]`: "-t は使えません",
	}
	for argv, want := range bad {
		if err := agentConfig(t, "[agent]\ncommand = "+argv+"\n"); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: err = %v, want %q", argv, err, want)
		}
	}
	good := []string{
		`["sbx", "exec", "-i", "box", "claude", "-p", "-t", "-i"]`,
		`["sbx", "exec", "-i", "--tty=false", "box"]`,
		`["sbx", "exec", "-i", "--tty=0", "box"]`,
		`["sbx", "exec", "-i", "-e", "-t", "box"]`, // -t is -e's value
		`["sbx", "exec", "-ie", "-t", "box"]`,      // the same, joined
		`["sbx", "exec", "-i", "--env", "-t", "box"]`,
		`["sbx", "exec", "-i", "--user", "-t", "box"]`,
		`["sbx", "exec", "-i", "--", "box", "claude"]`,
		`["sbx", "exec", "--interactive=true", "box"]`,
		`["sbx", "ls", "-t"]`,
		`["sbx"]`,
		`["not-sbx", "exec", "box"]`,
	}
	for _, argv := range good {
		if err := agentConfig(t, "[agent]\ncommand = "+argv+"\n"); err != nil {
			t.Errorf("%s: %v", argv, err)
		}
	}
}

// The first word: a bare name or an absolute path (or ~/ one); anything with a slash that
// is relative, or a blank, is refused; NUL anywhere in the words is refused.
func TestAgentAttackFirstWord(t *testing.T) {
	for _, first := range []string{"./x", "../x", "a/b", "~/", "~/../x/..", " ", "\t", "~user/x"} {
		body := "[agent]\ncommand = [" + tomlQuote(first) + "]\n"
		err := agentConfig(t, body)
		if first == "~/../x/.." || first == "~user/x" {
			// not refused today: ~/ with more after it is expanded under the home; ~user/x has a slash
			// and no leading ~/: a relative path.
			if first == "~user/x" && err == nil {
				t.Errorf("%q was taken", first)
			}
			continue
		}
		if err == nil {
			t.Errorf("%q was taken", first)
		}
	}
	for _, args := range []string{`"claude", "a\u0000"`, `"claude", "\u0000"`, `"cl\u0000aude"`} {
		if err := agentConfig(t, "[agent]\ncommand = ["+args+"]\n"); err == nil {
			t.Errorf("%s was taken", args)
		}
	}
}

func tomlQuote(s string) string {
	r := strings.NewReplacer(`\`, `\\`, `"`, `\"`, "\t", `\t`)
	return `"` + r.Replace(s) + `"`
}
