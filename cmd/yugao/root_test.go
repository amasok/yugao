package main

import (
	"io"

	"github.com/spf13/cobra"

	"github.com/amasok/yugao/internal/env"
)

// newRoot is the root as main makes it: with the process's environment (the tests set it
// with t.Setenv).
func newRoot(out, errOut io.Writer) *cobra.Command {
	return newRootEnv(out, errOut, env.OS())
}
