//go:build !windows

package store

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/amasok/yugao/internal/i18n"
)

// #46 stage 4: the branches of the store's checks give the same type and the same reason in
// English as in Japanese (placeErr no longer reads the text).
func TestAttackPlaceReasonsSameInBothLanguages(t *testing.T) {
	scenarios := []struct {
		name   string
		spoil  func(t *testing.T, c string)
		why    i18n.Text // for OpenExisting (PlaceError)
		reason badFile   // for OpenInRepo / OpenNew (fileError), 0 when not reached
	}{
		{"symlinked dir", func(t *testing.T, c string) {
			other := gitDir(t, true)
			os.RemoveAll(filepath.Join(c, DirName))
			if err := os.Symlink(filepath.Join(other, DirName), filepath.Join(c, DirName)); err != nil {
				t.Fatal(err)
			}
		}, tWhySymlink, badSymlink},
		{"dir is a file", func(t *testing.T, c string) {
			os.RemoveAll(filepath.Join(c, DirName))
			if err := os.WriteFile(filepath.Join(c, DirName), []byte("x"), 0o600); err != nil {
				t.Fatal(err)
			}
		}, tWhyNotDir, badNotDir},
		{"db is a directory", func(t *testing.T, c string) {
			for _, s := range []string{"", "-wal", "-shm"} {
				os.Remove(Path(c) + s)
			}
			if err := os.Mkdir(Path(c), 0o700); err != nil {
				t.Fatal(err)
			}
		}, tWhyNotRegular, badNotRegular},
		{"symlinked db", func(t *testing.T, c string) {
			other := gitDir(t, true)
			os.Remove(Path(c))
			if err := os.Symlink(Path(other), Path(c)); err != nil {
				t.Fatal(err)
			}
		}, tWhySymlink, badSymlink},
		{"hard link", func(t *testing.T, c string) {
			if err := os.Link(Path(c), filepath.Join(t.TempDir(), "other.db")); err != nil {
				t.Fatal(err)
			}
		}, tWhyHardLink, badHardLink},
		{"wide dir", func(t *testing.T, c string) {
			if err := os.Chmod(filepath.Join(c, DirName), 0o755); err != nil {
				t.Fatal(err)
			}
		}, tWhyOpen, badTooOpen},
	}
	for _, l := range []i18n.Lang{i18n.Ja, i18n.En} {
		for _, sc := range scenarios {
			t.Run(l.String()+"/"+sc.name, func(t *testing.T) {
				i18n.SetDefaultForTests(t, l)
				c := gitDir(t, true)
				sc.spoil(t, c)

				_, err := OpenExisting(bg, foundAt(c))
				var pe *PlaceError
				if !errors.As(err, &pe) || pe.why != sc.why {
					t.Fatalf("OpenExisting = %#v, want a PlaceError of %q", err, sc.why.In(i18n.En))
				}
				if want := sc.why.In(l); pe.Why != want {
					t.Errorf("Why = %q, want %q", pe.Why, want)
				}
				if l == i18n.En {
					noJapanese(t, "OpenExisting", err.Error())
				}

				_, err = OpenInRepo(bg, foundAt(c))
				var fe *fileError
				if !errors.As(err, &fe) || fe.reason != sc.reason {
					t.Fatalf("OpenInRepo = %#v, want a fileError of %v", err, sc.reason)
				}
				if l == i18n.En {
					noJapanese(t, "OpenInRepo", err.Error())
				}

				// OpenNew refuses what is there with ErrNotNew or the same file error.
				_, err = OpenNew(bg, foundAt(c))
				if err == nil {
					t.Fatal("OpenNew opened over it")
				}
				if !errors.Is(err, ErrNotNew) && !errors.As(err, &fe) {
					t.Errorf("OpenNew = %#v", err)
				}
				if l == i18n.En {
					noJapanese(t, "OpenNew", err.Error())
				}
			})
		}
	}
}

// The common directory and the git folder: a group-writable one and a commondir are refused
// with their own reasons, in English too.
func TestAttackCommonDirReasonsInEnglish(t *testing.T) {
	i18n.SetDefaultForTests(t, i18n.En)
	c := gitDir(t, true)
	if err := os.Chmod(c, 0o777); err != nil {
		t.Fatal(err)
	}
	_, err := OpenExisting(bg, foundAt(c))
	var pe *PlaceError
	if !errors.As(err, &pe) || pe.why != tWhyGroupWrite {
		t.Fatalf("OpenExisting = %#v", err)
	}
	noJapanese(t, "OpenExisting", err.Error())
	_, err = OpenInRepo(bg, foundAt(c))
	if err == nil {
		t.Fatal("OpenInRepo opened a group-writable common dir")
	}
	noJapanese(t, "OpenInRepo", err.Error())
	if err := os.Chmod(c, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(c, "commondir"), []byte("../x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err = OpenExisting(bg, foundAt(c)); !errors.As(err, &pe) || pe.why != tWhyCommondir {
		t.Fatalf("commondir: %#v", err)
	}
	noJapanese(t, "commondir", err.Error())
}

// A PlaceError kept made in one language is shown whole in the other (Localize), and its
// Path stays.
func TestAttackPlaceErrorLocalizeBothWays(t *testing.T) {
	c := gitDir(t, true)
	if err := os.Chmod(filepath.Join(c, DirName), 0o755); err != nil {
		t.Fatal(err)
	}
	i18n.SetDefaultForTests(t, i18n.Ja)
	_, err := OpenExisting(bg, foundAt(c))
	if en := i18n.Message(i18n.En, err); i18n.HasJapanese(en) || en == "" {
		t.Errorf("made in Japanese, shown in English: %q", en)
	}
	i18n.SetDefault(i18n.En)
	_, err = OpenExisting(bg, foundAt(c))
	if ja := i18n.Message(i18n.Ja, err); !i18n.HasJapanese(ja) {
		t.Errorf("made in English, shown in Japanese: %q", ja)
	}
}
