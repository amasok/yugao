package xdg

import (
	"os"
	"os/user"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/env"
)

func TestDirs(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	for _, env := range []string{"XDG_CONFIG_HOME", "XDG_DATA_HOME", "XDG_CACHE_HOME"} {
		t.Setenv(env, "")
	}
	for _, tc := range []struct {
		name string
		got  func(env.Env) string
		want string
	}{
		{"config home", ConfigHome, filepath.Join(home, ".config")},
		{"data home", DataHome, filepath.Join(home, ".local", "share")},
		{"cache home", CacheHome, filepath.Join(home, ".cache")},
		{"config", ConfigDir, filepath.Join(home, ".config", "yugao")},
		{"data", DataDir, filepath.Join(home, ".local", "share", "yugao")},
		{"cache", CacheDir, filepath.Join(home, ".cache", "yugao")},
	} {
		if got := tc.got(env.OS()); got != tc.want {
			t.Errorf("%s without XDG: %q, want %q", tc.name, got, tc.want)
		}
	}
	t.Setenv("XDG_STATE_HOME", "")
	if got, want := StateDir(env.OS()), filepath.Join(home, ".local", "state", "yugao"); got != want {
		t.Errorf("state without XDG: %q, want %q", got, want)
	}
	t.Setenv("XDG_STATE_HOME", "/x/state")
	if got := StateDir(env.OS()); got != filepath.Join("/x/state", "yugao") {
		t.Errorf("state with XDG: %q", got)
	}
	t.Setenv("XDG_CONFIG_HOME", "/x/config")
	t.Setenv("XDG_DATA_HOME", "/x/data")
	t.Setenv("XDG_CACHE_HOME", "/x/cache")
	for _, tc := range []struct {
		name string
		got  func(env.Env) string
		want string
	}{
		{"config", ConfigDir, filepath.Join("/x/config", "yugao")},
		{"data", DataDir, filepath.Join("/x/data", "yugao")},
		{"cache", CacheDir, filepath.Join("/x/cache", "yugao")},
		{"cache home", CacheHome, "/x/cache"},
	} {
		if got := tc.got(env.OS()); got != tc.want {
			t.Errorf("%s with XDG: %q, want %q", tc.name, got, tc.want)
		}
	}
}

// A relative XDG path is ignored (the XDG base directory specification): it would point
// into the working directory, a repository whose config.toml an agent may write (#230).
func TestRelativeXDGIgnored(t *testing.T) {
	home := t.TempDir()
	for _, tc := range []struct {
		name, v string
		got     func(env.Env) string
		want    string
	}{
		{"XDG_CONFIG_HOME", "cfg", ConfigDir, filepath.Join(home, ".config", "yugao")},
		{"XDG_CONFIG_HOME", "./.yugao", ConfigHome, filepath.Join(home, ".config")},
		{"XDG_DATA_HOME", "data", DataDir, filepath.Join(home, ".local", "share", "yugao")},
		{"XDG_CACHE_HOME", "../cache", CacheDir, filepath.Join(home, ".cache", "yugao")},
		{"XDG_STATE_HOME", "state", StateDir, filepath.Join(home, ".local", "state", "yugao")},
	} {
		e := env.Map(map[string]string{"HOME": home, tc.name: tc.v})
		if got := tc.got(e); got != tc.want {
			t.Errorf("%s=%q: %q, want %q", tc.name, tc.v, got, tc.want)
		}
	}
	if got, want := ConfigFile(env.Map(map[string]string{"HOME": home, "XDG_CONFIG_HOME": "repo"})),
		filepath.Join(home, ".config", "yugao", "config.toml"); got != want {
		t.Errorf("config file = %q, want %q", got, want)
	}
}

func TestConfigFileAndOwnDirs(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", "/c")
	t.Setenv("XDG_DATA_HOME", "/d")
	t.Setenv("XDG_CACHE_HOME", "/k")
	if got := ConfigFile(env.OS()); got != filepath.Join("/c", "yugao", "config.toml") {
		t.Errorf("ConfigFile = %q", got)
	}
	want := []string{"/c/yugao", "/d/yugao", "/k/yugao"}
	got := OwnDirs(env.OS())
	if len(got) != len(want) {
		t.Fatalf("OwnDirs = %q", got)
	}
	for i := range want {
		if got[i] != filepath.FromSlash(want[i]) {
			t.Errorf("OwnDirs[%d] = %q, want %q", i, got[i], want[i])
		}
	}
}

// realHome is the home folder of the user who runs the tests, from the user database (HOME
// is a temporary directory in the tests). Only its path is used: nothing reads or writes in
// it.
func realHome(t *testing.T) string {
	t.Helper()
	u, err := user.Current()
	if err != nil || u.HomeDir == "" {
		t.Skip("no home folder in the user database:", err)
	}
	return u.HomeDir
}

// wantPanic calls f and fails unless it panics with the guard's message.
func wantPanic(t *testing.T, what string, f func() string) {
	t.Helper()
	defer func() {
		t.Helper()
		r := recover()
		if r == nil {
			return
		}
		if msg, _ := r.(string); !strings.Contains(msg, "a test reached the user's own folder") {
			panic(r)
		}
		what = ""
	}()
	got := f()
	if what != "" {
		t.Errorf("%s gave %q in a test instead of stopping", what, got)
	}
}

// A test that reaches one of the user's own folders is stopped, however it gets there:
// HOME back at the real home, an XDG folder set to the real base directory, or a link to
// it. The functions only compute paths: nothing is read or written.
func TestGuardStopsTheRealFolders(t *testing.T) {
	home := realHome(t)
	// (with the process's environment, which the tests set)
	ofOS := func(f func(env.Env) string) func() string { return func() string { return f(env.OS()) } }
	all := map[string]func() string{
		"ConfigDir": ofOS(ConfigDir), "DataDir": ofOS(DataDir), "CacheDir": ofOS(CacheDir), "ConfigFile": ofOS(ConfigFile),
		"ConfigHome": ofOS(ConfigHome), "DataHome": ofOS(DataHome), "CacheHome": ofOS(CacheHome),
		"OwnDirs": func() string { return strings.Join(OwnDirs(env.OS()), ",") },
	}

	all["StateDir"], all["StateHome"] = ofOS(StateDir), ofOS(StateHome)

	t.Run("real HOME", func(t *testing.T) {
		t.Setenv("HOME", home)
		for _, name := range []string{"XDG_CONFIG_HOME", "XDG_DATA_HOME", "XDG_CACHE_HOME", "XDG_STATE_HOME"} {
			t.Setenv(name, "")
		}
		for name, f := range all {
			wantPanic(t, name, f)
		}
	})
	// The agents' count of syncs lives in the state folder (review-response design.md 2.1).
	t.Run("XDG_STATE_HOME", func(t *testing.T) {
		t.Setenv("XDG_STATE_HOME", filepath.Join(home, ".local", "state"))
		wantPanic(t, "StateDir", ofOS(StateDir))
	})
	// The guard holds whatever Env is given: a Map pointing at the real folders is stopped
	// too (openspec/changes/archive/2026-12-14-test-env design.md 2 章).
	t.Run("Map", func(t *testing.T) {
		m := env.Map(map[string]string{"HOME": home})
		wantPanic(t, "ConfigDir(Map)", func() string { return ConfigDir(m) })
		m = env.Map(map[string]string{"XDG_DATA_HOME": filepath.Join(home, ".local", "share")})
		wantPanic(t, "DataDir(Map)", func() string { return DataDir(m) })
	})

	for name, base := range map[string]string{
		"XDG_CONFIG_HOME": filepath.Join(home, ".config"),
		"XDG_DATA_HOME":   filepath.Join(home, ".local", "share"),
		"XDG_CACHE_HOME":  filepath.Join(home, ".cache"),
	} {
		for _, v := range []string{base, base + "/", base + "/./", filepath.Join(base, "..", filepath.Base(base))} {
			t.Run(name+"="+v, func(t *testing.T) {
				t.Setenv(name, v)
				wantPanic(t, "OwnDirs", func() string { return strings.Join(OwnDirs(env.OS()), ",") })
			})
		}
		t.Run(name+" link", func(t *testing.T) {
			if _, err := os.Stat(base); err != nil {
				t.Skip("no", base, "on this machine")
			}
			link := filepath.Join(t.TempDir(), "base")
			if err := os.Symlink(base, link); err != nil {
				t.Skip("no symbolic links:", err)
			}
			t.Setenv(name, link)
			wantPanic(t, "OwnDirs", func() string { return strings.Join(OwnDirs(env.OS()), ",") })
		})
	}
	// The tool's own folders, not their base directories: a folder inside the real
	// ~/.local/share/yugao is stopped too.
	t.Run("inside", func(t *testing.T) {
		t.Setenv("XDG_DATA_HOME", filepath.Join(home, ".local", "share", "yugao", "x"))
		wantPanic(t, "DataDir", ofOS(DataDir))
	})
}

// The guard stops only the user's folders: a temporary base directory, or a folder next to
// the real ones, is given as usual.
func TestGuardLetsOtherFoldersThrough(t *testing.T) {
	home := realHome(t)
	tmp := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", tmp)
	t.Setenv("XDG_DATA_HOME", filepath.Join(home, ".local", "share-not"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(home, ".cache", "other"))
	if got := ConfigDir(env.OS()); got != filepath.Join(tmp, AppName) {
		t.Errorf("ConfigDir = %q", got)
	}
	if got := DataDir(env.OS()); got != filepath.Join(home, ".local", "share-not", AppName) {
		t.Errorf("DataDir = %q", got)
	}
	if got := CacheDir(env.OS()); got != filepath.Join(home, ".cache", "other", AppName) {
		t.Errorf("CacheDir = %q", got)
	}
}

func TestWithin(t *testing.T) {
	for _, tc := range []struct {
		p, dir string
		want   bool
	}{
		{"/a/b", "/a/b", true},
		{"/a/b/c", "/a/b", true},
		{"/a/bc", "/a/b", false},
		{"/a", "/a/b", false},
		{"/x/b", "/a/b", false},
		{"/a/..b", "/a", true},
	} {
		if got := within(tc.p, tc.dir); got != tc.want {
			t.Errorf("within(%q, %q) = %v, want %v", tc.p, tc.dir, got, tc.want)
		}
	}
}
