package testguard

import (
	"os"
	"os/exec"
	"strings"
	"testing"
)

// The terminal the tests are run in is not reached: Setup unsets herdr's and rex's variables. Run
// again as a process of its own, since this one's Setup is done.
func TestSetupUnsetsHerdr(t *testing.T) {
	if os.Getenv("TESTGUARD_HERDR_CHILD") != "" {
		for _, kv := range os.Environ() {
			if strings.HasPrefix(kv, HerdrPrefix) || strings.HasPrefix(kv, RexPrefix) {
				t.Errorf("%s is still set", kv)
			}
		}
		return
	}
	cmd := exec.Command(os.Args[0], "-test.run=^TestSetupUnsetsHerdr$")
	for _, kv := range os.Environ() {
		if !strings.HasPrefix(kv, EnvDir+"=") { // (a first process, not one of a guarded test's)
			cmd.Env = append(cmd.Env, kv)
		}
	}
	cmd.Env = append(cmd.Env, "TESTGUARD_HERDR_CHILD=1", "HERDR_ENV=1", "HERDR_PANE_ID=w1:p1", "HERDR_SOCKET_PATH=/nowhere/herdr.sock",
		"REX_BLOCK=block:0", "REX_SERVER=unix:///nowhere/rex.sock")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Errorf("%v\n%s", err, out)
	}
}
