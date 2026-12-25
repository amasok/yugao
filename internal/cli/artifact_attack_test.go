package cli

import (
	"context"
	"errors"
	"io"
	"testing"
)

// yugao artifact show's number: one that cannot be a number is refused before anything is
// opened.
func TestArtifactShowRefusesBadNumbers(t *testing.T) {
	t.Parallel()
	for _, n := range []string{"0", "-1", "#0", "##2", "#", "", " 2", "2 ", "1.5", "1e3", "0x2", "abc", "99999999999999999999", "２", "2\x1b[2J"} {
		opened := false
		var root = Commands(func(context.Context) (*Services, error) {
			opened = true
			return nil, errors.New("opened")
		})
		for _, c := range root {
			if c.Name() != "artifact" {
				continue
			}
			c.SetArgs([]string{"show", "--", "feat/x", n})
			c.SetOut(io.Discard)
			c.SetErr(io.Discard)
			c.SilenceUsage, c.SilenceErrors = true, true
			err := c.ExecuteContext(context.Background())
			var exit *ExitError
			if !errors.As(err, &exit) || exit.Code != ExitUsage || opened {
				t.Errorf("%q: err %v, opened %v", n, err, opened)
			}
		}
	}
}
