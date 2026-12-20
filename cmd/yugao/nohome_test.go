package main

import (
	"bytes"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/cli"
	"github.com/amasok/yugao/internal/config"
	"github.com/amasok/yugao/internal/env"
	"github.com/amasok/yugao/internal/i18n"
)

// Without an absolute home folder (#230) every command but version stops with exit code 2
// before doing anything, saying why: its folders would be in the working directory.
func TestNoHomeRefused(t *testing.T) {
	t.Parallel()
	want := i18n.Message(i18n.Ja, config.ErrNoHome)
	for _, m := range []map[string]string{nil, {"HOME": "."}, {"HOME": "", "XDG_CONFIG_HOME": "/x"}} {
		for _, args := range [][]string{{"status"}, {"mcp"}, {"approval", "list"}, {"events"}} {
			var out, errOut bytes.Buffer
			root := newRootEnv(&out, &errOut, env.Map(m))
			root.SetArgs(args)
			err := root.Execute()
			if cli.ExitCode(err) != 2 || !strings.Contains(i18n.Message(i18n.Ja, err), want) {
				t.Errorf("%v %v: %v (exit %d)", m, args, err, cli.ExitCode(err))
			}
			if out.Len() != 0 {
				t.Errorf("%v %v: wrote %q", m, args, out.String())
			}
		}
		var out bytes.Buffer
		root := newRootEnv(&out, &bytes.Buffer{}, env.Map(m))
		root.SetArgs([]string{"version"})
		if err := root.Execute(); err != nil || !strings.HasPrefix(out.String(), "yugao version ") {
			t.Errorf("%v version: %v %q", m, err, out.String())
		}
	}
}
