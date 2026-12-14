package env

import (
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

// LookPath is exec.LookPath with the PATH of e instead of the process's
// (openspec/changes/archive/2026-12-14-test-env design.md 1.1):
//   - A name with a separator in it is only checked, and returned as it is (relative stays
//     relative: exec reads it from cmd.Dir).
//   - Otherwise each element of PATH is tried in turn. A program found through an empty or
//     relative element is an error wrapping exec.ErrDot (the current folder's program is
//     not run, and the search does not go on past it).
//   - Not found is an error wrapping exec.ErrNotFound.
//
// On unix a program is a regular file with an execute bit; on windows the extensions of e's
// PATHEXT (or .com;.exe;.bat;.cmd) are tried.
func LookPath(e Env, name string) (string, error) {
	exts := pathExts(e)
	if hasSeparator(name) {
		p, err := findExecutable(name, exts)
		if err != nil {
			return "", &exec.Error{Name: name, Err: err}
		}
		return p, nil
	}
	if name == "" {
		return "", &exec.Error{Name: name, Err: exec.ErrNotFound}
	}
	for _, dir := range filepath.SplitList(Get(e, "PATH")) {
		if dir == "" {
			dir = "."
		}
		p, err := findExecutable(filepath.Join(dir, name), exts)
		if err != nil {
			continue
		}
		if !filepath.IsAbs(p) {
			return p, &exec.Error{Name: name, Err: exec.ErrDot}
		}
		return p, nil
	}
	return "", &exec.Error{Name: name, Err: exec.ErrNotFound}
}

// pathExts are the extensions windows tries (nil elsewhere).
func pathExts(e Env) []string {
	if runtime.GOOS != "windows" {
		return nil
	}
	var exts []string
	for _, x := range strings.Split(strings.ToLower(Get(e, "PATHEXT")), ";") {
		if x == "" {
			continue
		}
		if !strings.HasPrefix(x, ".") {
			x = "." + x
		}
		exts = append(exts, x)
	}
	if len(exts) == 0 {
		exts = []string{".com", ".exe", ".bat", ".cmd"}
	}
	return exts
}

// findExecutable returns the path of the program at p: p itself on unix when it is a
// regular file with an execute bit; on windows p when it has one of exts already, or p with
// the first of exts that exists.
func findExecutable(p string, exts []string) (string, error) {
	if exts == nil {
		return p, executable(p)
	}
	if x := strings.ToLower(filepath.Ext(p)); x != "" {
		for _, want := range exts {
			if x == want {
				if err := regular(p); err == nil {
					return p, nil
				}
				break
			}
		}
	}
	for _, x := range exts {
		if err := regular(p + x); err == nil {
			return p + x, nil
		}
	}
	return "", exec.ErrNotFound
}

// executable: a regular file with an execute bit (unix).
func executable(p string) error {
	fi, err := os.Stat(p)
	if err != nil {
		return err
	}
	if !fi.Mode().IsRegular() {
		return fs.ErrPermission
	}
	if fi.Mode().Perm()&0o111 == 0 {
		return fs.ErrPermission
	}
	return canRun(p)
}

// regular: a file that is not a folder (windows).
func regular(p string) error {
	fi, err := os.Stat(p)
	if err != nil {
		return err
	}
	if fi.IsDir() {
		return errors.New("is a directory")
	}
	return nil
}
