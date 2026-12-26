package wire

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/safefile"
)

// repoPlaces tells which repository a folder is in (app.NudgePlaces, #433) by git's own
// files, without running git: the folder is another program's word, and git would read the
// settings of whatever repository it names.
type repoPlaces struct{}

var _ app.NudgePlaces = repoPlaces{}

// maxGitPointer is the most read of a .git file or a commondir (one path and a line break).
const maxGitPointer = 4096 + 64

var errGitPointer = errors.New("wire: a .git that cannot be read")

// InRepo reports whether folder's innermost repository or work tree is one of the common
// directory common. An error: it cannot be told.
func (repoPlaces) InRepo(common, folder string) (bool, error) {
	want, err := os.Stat(common)
	if err != nil {
		return false, err
	}
	dir, err := filepath.EvalSymlinks(folder)
	if err != nil {
		return false, err
	}
	if !filepath.IsAbs(dir) {
		return false, errGitPointer
	}
	for {
		got, ok, err := commonAt(dir)
		if err != nil {
			return false, err
		}
		if ok {
			fi, err := os.Stat(got)
			if err != nil {
				return false, err
			}
			return os.SameFile(want, fi), nil
		}
		// Inside the git folder itself, or a bare repository.
		if fi, err := os.Stat(dir); err == nil && os.SameFile(want, fi) {
			return true, nil
		}
		up := filepath.Dir(dir)
		if up == dir {
			return false, nil
		}
		dir = up
	}
}

// commonAt is the common directory of the repository or the work tree whose top is dir;
// false when dir is no top.
func commonAt(dir string) (string, bool, error) {
	dot := filepath.Join(dir, ".git")
	fi, err := os.Stat(dot)
	if errors.Is(err, fs.ErrNotExist) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	git := dot
	if !fi.IsDir() {
		s, err := onePath(dot)
		if err != nil {
			return "", false, err
		}
		p, ok := strings.CutPrefix(s, "gitdir: ")
		if !ok || p == "" {
			return "", false, errGitPointer
		}
		if git = p; !filepath.IsAbs(git) {
			git = filepath.Join(dir, git)
		}
	} else if _, err := os.Lstat(filepath.Join(dot, "HEAD")); errors.Is(err, fs.ErrNotExist) {
		return "", false, nil // (a folder of that name that is no repository, as git takes it)
	} else if err != nil {
		return "", false, err
	}
	s, err := onePath(filepath.Join(git, "commondir"))
	if errors.Is(err, fs.ErrNotExist) {
		return git, true, nil
	}
	if err != nil {
		return "", false, err
	}
	if s == "" {
		return "", false, errGitPointer
	}
	if !filepath.IsAbs(s) {
		s = filepath.Join(git, s)
	}
	return s, true, nil
}

// onePath reads a file of one path.
func onePath(path string) (string, error) {
	b, _, err := safefile.Read(path, safefile.Policy{Max: maxGitPointer, FollowLink: true, NoNUL: true, Errors: safefile.Errors{
		Link: errGitPointer, NotRegular: errGitPointer, Swapped: errGitPointer, NotMine: errGitPointer, Writable: errGitPointer,
		TooLarge: errGitPointer, NUL: errGitPointer}})
	if err != nil {
		return "", err
	}
	s := strings.TrimRight(string(b), "\r\n")
	if strings.ContainsAny(s, "\r\n") {
		return "", errGitPointer
	}
	return s, nil
}

// Within reports whether folder is dir or in it, both without links.
func (repoPlaces) Within(dir, folder string) bool {
	d, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return false
	}
	f, err := filepath.EvalSymlinks(folder)
	return err == nil && safefile.Within(f, d)
}
