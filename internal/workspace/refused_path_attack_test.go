//go:build !windows

package workspace

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A registration refused because the settings' folder is inside a registered repository
// (or inside the folder) says so without the settings' folder's path: the reason reaches an
// agent (get_status's planned.reason, reviews.reason), and the path holds the home
// folder's (the user's name).
func TestAttackRefusedReasonHoldsNoPath(t *testing.T) {
	t.Parallel()
	x := newReg(t)
	if err := os.MkdirAll(x.cfg, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := x.r.Add(Entry{Path: filepath.Join(x.base, "elsewhere")}, false); err != nil {
		t.Fatal(err)
	}
	// The registered path made to cover the settings' folder, as a sandbox could by hand.
	b, err := os.ReadFile(filepath.Join(x.cfg, "repos.toml"))
	if err != nil {
		t.Fatal(err)
	}
	b = []byte(strings.ReplaceAll(string(b), filepath.Join(x.base, "elsewhere"), x.base))
	if err := os.WriteFile(filepath.Join(x.cfg, "repos.toml"), b, 0o600); err != nil {
		t.Fatal(err)
	}
	es, err := x.r.Load()
	if err != nil {
		t.Fatal(err)
	}
	if es.Refused == "" {
		t.Fatalf("not refused: %+v", es)
	}
	if strings.Contains(es.Refused, x.base) || strings.Contains(es.Refused, x.cfg) {
		t.Errorf("the reason holds the path: %q", es.Refused)
	}

	// A settings' folder that cannot be looked at (a file where its parent should be): the
	// error of the operating system names its last name only.
	y := newReg(t)
	if err := os.WriteFile(filepath.Dir(y.cfg), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if es, _ := y.r.Load(); es.Refused == "" || strings.Contains(es.Refused, y.base) {
		t.Errorf("a folder not looked at: %q", es.Refused)
	}
	fy, err := New(y.cfg, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if reg, _ := fy.Load(); reg.Refused == "" || strings.Contains(reg.Refused, y.base) {
		t.Errorf("a folder not looked at (folders.toml): %q", reg.Refused)
	}

	f, err := New(x.cfg, x.base)
	if err != nil {
		t.Fatal(err)
	}
	why := f.inside()
	if why == "" {
		t.Fatal("the folder holding the settings' folder is not refused")
	}
	if strings.Contains(why, x.base) {
		t.Errorf("the reason holds the path: %q", why)
	}
}
