package testguard

import (
	"os"
	"os/exec"
	"strings"
	"testing"
)

// Setup makes the display language Japanese (YUGAO_LANG=ja), whatever the machine's is.
func TestSetupSetsTheLanguage(t *testing.T) {
	if v := os.Getenv(LangVar); v != "ja" {
		t.Errorf("%s = %q after Setup, want ja", LangVar, v)
	}
}

// The helper of the test below: it prints YUGAO_LANG as its Setup left it.
func TestHelperPrintLang(t *testing.T) {
	if os.Getenv("YUGAO_TESTGUARD_LANG_HELPER") != "1" {
		t.Skip("helper process")
	}
	os.Stdout.WriteString("LANG=" + os.Getenv(LangVar) + "\n")
}

func langHelper(t *testing.T, env ...string) string {
	t.Helper()
	cmd := exec.Command(os.Args[0], "-test.run=^TestHelperPrintLang$", "-test.count=1")
	cmd.Env = append(os.Environ(), append([]string{"YUGAO_TESTGUARD_LANG_HELPER=1"}, env...)...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	_, after, _ := strings.Cut(string(out), "LANG=")
	got, _, _ := strings.Cut(after, "\n")
	return got
}

// A process a test starts from its own binary keeps the language the test chose (it
// inherits the private directory, and Setup does not set the language again); a test
// binary started fresh (no private directory to inherit, as `go test` starts one) gets
// Japanese whatever its environment says.
func TestLanguageOfHelpers(t *testing.T) {
	if got := langHelper(t, LangVar+"=en"); got != "en" {
		t.Errorf("inheriting helper: %s = %q, want en", LangVar, got)
	}
	if got := langHelper(t, LangVar+"=en", EnvDir+"="); got != "ja" {
		t.Errorf("fresh test binary: %s = %q, want ja", LangVar, got)
	}
}
