package privfile

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/amasok/yugao/internal/i18n"
)

// OpenDirAs with no home ("") checks neither the home nor ~/Library (there is none) and does
// not read the process's HOME; with a home it refuses the home, its parent and ~/Library.
func TestAttackOpenDirAsHome(t *testing.T) {
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	home := filepath.Join(base, "home")
	lib := filepath.Join(home, "Library", "x")
	work := filepath.Join(home, "work")
	for _, d := range []string{lib, work} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("HOME", home) // the process's HOME must not matter
	c := Called{Name: i18n.New("x", "x"), Advice: i18n.New("a", "a")}

	for _, d := range []string{home, base, lib} {
		if _, err := OpenDirAs(d, nil, c, home); err == nil {
			t.Errorf("%s accepted with the home %s", d, home)
		}
	}
	if _, err := OpenDirAs(work, nil, c, home); err != nil {
		t.Errorf("a folder in the home: %v", err)
	}
	for _, d := range []string{home, lib, work} {
		if _, err := OpenDirAs(d, nil, c, ""); err != nil {
			t.Errorf("%s refused without a home: %v", d, err)
		}
	}
	// A different home: this one is just a folder.
	other := filepath.Join(base, "other")
	if err := os.Mkdir(other, 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := OpenDirAs(home, nil, c, other); err != nil {
		t.Errorf("not the given home: %v", err)
	}
}
