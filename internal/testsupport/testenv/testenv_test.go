package testenv_test

import (
	"os"
	"testing"

	"github.com/amasok/yugao/internal/env"
	"github.com/amasok/yugao/internal/testguard"
	"github.com/amasok/yugao/internal/testsupport/testenv"
)

func TestMain(m *testing.M) { testguard.Main(m) }

func TestVars(t *testing.T) {
	t.Setenv("GH_TOKEN", "secret")
	a, b := testenv.Vars(t), testenv.Vars(t)
	for _, k := range []string{"HOME", "XDG_CONFIG_HOME", "XDG_DATA_HOME", "XDG_CACHE_HOME", "XDG_STATE_HOME"} {
		if a[k] == "" || a[k] == b[k] {
			t.Errorf("%s: %q and %q", k, a[k], b[k])
		}
		fi, err := os.Stat(a[k])
		if err != nil || !fi.IsDir() || fi.Mode().Perm() != 0o700 {
			t.Errorf("%s: %v %v", k, fi, err)
		}
	}
	if _, ok := a["GH_TOKEN"]; ok {
		t.Error("GH_TOKEN is in it")
	}
	if a["YUGAO_LANG"] != "ja" || a["GIT_CONFIG_NOSYSTEM"] != "1" || a["PATH"] != os.Getenv("PATH") {
		t.Errorf("vars: %v", a)
	}
	if env.Get(testenv.New(t), "GH_TOKEN") != "" {
		t.Error("New has GH_TOKEN")
	}
}
