//go:build unix

package config

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/i18n"
)

// [open] command (#395, openspec/changes/archive/2026-12-25-open-command design.md 2 章・5.1): kept only when
// it is of the form, from a file no one else can write whose way is known. A mistake in its
// form is no error of the settings: the command is emptied and why is said.

const openOK = "[open]\ncommand = [\"my-explain\", \"open\", \"{target}\"]\n"

func TestOpenCommandRead(t *testing.T) {
	path := filepath.Join(realDir(t), "config.toml")
	for _, body := range []string{"", "[open]\n", "[open]\ncommand = []\n", "command = [\"x\", \"{target}\"]\n"} {
		writeAt(t, path, body)
		cfg, err := LoadFile(path)
		if err != nil || cfg.Open.Command != nil || cfg.OpenCommandRefused != "" {
			t.Errorf("%q: %q refused %q, %v", body, cfg.Open.Command, cfg.OpenCommandRefused, err)
		}
	}
	writeAt(t, path, openOK+"[review]\nsend = \"pending\"\n")
	cfg, err := LoadFile(path)
	if err != nil || !slices.Equal(cfg.Open.Command, []string{"my-explain", "open", "{target}"}) || cfg.OpenCommandRefused != "" {
		t.Fatalf("%q refused %q, %v", cfg.Open.Command, cfg.OpenCommandRefused, err)
	}
	if len(cfg.ReadChain) == 0 {
		t.Error("the way to the file is not kept")
	}
}

func TestOpenCommandBadFormIsNoError(t *testing.T) {
	path := filepath.Join(realDir(t), "config.toml")
	long := strings.Repeat("x", 1025)
	for body, why := range map[string]string{
		`["./tool", "{target}"]`:                                    "1 つ目は PATH で探す名前か絶対パスにしてください",
		`["{target}"]`:                                              "1 つ目に印 ({ や }) は書けません",
		`["tool", "open"]`:                                          "{target} がありません",
		`["tool", "{number}"]`:                                      "知らない印 {number} があります (使えるのは {target} だけ)",
		`["tool", "{target}", "{"]`:                                 "知らない印 { があります (使えるのは {target} だけ)",
		`["tool", "{target}", "a\nb"]`:                              "改行や制御文字があります",
		`["tool", "{target}", "` + long + `"]`:                      "1024 バイトを超えるものがあります",
		`["tool", "{target}"` + strings.Repeat(`, "x"`, 15) + `]`:   "16 個を超えています",
		`["tool", "{target}", "{` + strings.Repeat("n", 60) + `}"]`: "知らない印 {" + strings.Repeat("n", 38) + "… があります (使えるのは {target} だけ)",
	} {
		writeAt(t, path, "[open]\ncommand = "+body+"\n[review]\nsend = \"pending\"\n")
		cfg, err := LoadFile(path)
		if err != nil {
			t.Errorf("%.40s: %v", body, err)
			continue
		}
		if cfg.Open.Command != nil || cfg.OpenCommandRefused != why || !cfg.Review.Pending() {
			t.Errorf("%.40s: %q refused %q", body, cfg.Open.Command, cfg.OpenCommandRefused)
		}
	}
}

// Not an array of strings is a mistake of the whole file, as any wrong type; and no command
// is kept from settings with a mistake elsewhere.
func TestOpenCommandWithAMistakeOfTheSettings(t *testing.T) {
	path := filepath.Join(realDir(t), "config.toml")
	for _, body := range []string{
		"[open]\ncommand = \"my-explain {target}\"\n",
		"[open]\ncommand = [\"tool\", 1]\n",
		openOK + "[ui]\ntheme = \"pink\"\n",
		openOK + "[ui\n",
	} {
		writeAt(t, path, body)
		cfg, err := LoadFile(path)
		if err == nil || cfg.Open.Command != nil {
			t.Errorf("%q: %q, %v", body, cfg.Open.Command, err)
		}
	}
}

func TestOpenCommandOnlyFromTheUsersFile(t *testing.T) {
	dir := realDir(t)
	path := filepath.Join(dir, "config.toml")
	for _, mode := range []os.FileMode{0o620, 0o602, 0o666} {
		writeAt(t, path, openOK)
		if err := os.Chmod(path, mode); err != nil {
			t.Fatal(err)
		}
		cfg, err := LoadFile(path)
		if err != nil || cfg.Open.Command != nil || cfg.OpenCommandRefused != tConfigWritable.In(i18n.Default()) {
			t.Errorf("%o: %q refused %q, %v", mode, cfg.Open.Command, cfg.OpenCommandRefused, err)
		}
	}
	// A file other than the one that was read: the way cannot be told.
	if err := os.Chmod(path, 0o600); err != nil {
		t.Fatal(err)
	}
	other := filepath.Join(dir, "other.toml")
	writeAt(t, other, "")
	fi, err := os.Stat(other)
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := LoadFile(path)
	if err != nil || cfg.Open.Command == nil {
		t.Fatalf("%q, %v", cfg.OpenCommandRefused, err)
	}
	cfg.ReadChain = nil
	checkOpenCommand(&cfg, path, fi)
	if cfg.Open.Command != nil || cfg.OpenCommandRefused != tConfigChain.In(i18n.Default()) || cfg.ReadChain != nil {
		t.Errorf("another file: %q refused %q, way %v", cfg.Open.Command, cfg.OpenCommandRefused, cfg.ReadChain)
	}
}
