//go:build !unix

package gitrepo

import "os/exec"

// detach does nothing where there are no sessions (Windows): GIT_TERMINAL_PROMPT=0 and
// SSH_ASKPASS_REQUIRE=never keep git and ssh from asking.
func detach(*exec.Cmd) {}
