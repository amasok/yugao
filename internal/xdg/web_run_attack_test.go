package xdg

import (
	"path/filepath"
	"testing"

	"github.com/amasok/yugao/internal/env"
)

// WebRunDirs: $XDG_RUNTIME_DIR only when it is an absolute path; the state folder's run
// is always the last candidate.
func TestWebRunDirsAttack(t *testing.T) {
	t.Parallel()
	state := "/tmp/st"
	run := filepath.Join(state, "yugao", "run")
	for _, tc := range []struct {
		rt   string
		want []string
	}{
		{"", []string{run}},
		{"relative/dir", []string{run}},
		{"./x", []string{run}},
		{"~/run", []string{run}},
		{"/run/user/1000", []string{"/run/user/1000/yugao", run}},
		{"/run/user/1000/../1001/", []string{"/run/user/1001/yugao", run}},
	} {
		e := env.Map(map[string]string{"HOME": "/tmp/h", "XDG_STATE_HOME": state, "XDG_RUNTIME_DIR": tc.rt})
		got := WebRunDirs(e)
		if len(got) != len(tc.want) {
			t.Errorf("%q: %q", tc.rt, got)
			continue
		}
		for i := range got {
			if got[i] != tc.want[i] {
				t.Errorf("%q: %q, want %q", tc.rt, got, tc.want)
			}
		}
	}
}
