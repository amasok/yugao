// Package gitrepo reads git repositories by running the git command. It is the adapter for
// git: the entry points do not run git themselves (archtest).
//
// This is the base: running git without a shell, with its error output in the error. What
// yugao reads from a repository comes with the features that need it.
package gitrepo

import (
	"bytes"
	"context"
	"fmt"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/amasok/yugao/internal/termsafe"
)

// git runs git in dir and returns its output. Its error output, terminal-safe, goes into
// the error.
func git(ctx context.Context, dir string, args ...string) (string, error) {
	c := exec.CommandContext(ctx, "git", append([]string{"-C", dir}, args...)...)
	var stdout, stderr bytes.Buffer
	c.Stdout, c.Stderr = &stdout, &stderr
	if err := c.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = err.Error()
		}
		return "", fmt.Errorf("git %s: %s", strings.Join(args, " "), termsafe.String(msg))
	}
	return stdout.String(), nil
}

// TopLevel is the root of the working tree that dir is in.
func TopLevel(ctx context.Context, dir string) (string, error) {
	top, err := git(ctx, dir, "rev-parse", "--show-toplevel")
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(top), nil
}

// RepoName is the name of the repository's folder ("" if git does not say).
func RepoName(ctx context.Context, dir string) string {
	top, err := TopLevel(ctx, dir)
	if err != nil {
		return ""
	}
	return filepath.Base(top)
}
