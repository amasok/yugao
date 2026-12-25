package settings

import (
	"path/filepath"
	"strings"
	"unicode"
	"unicode/utf8"
)

// OpenConfig is [open]: the user's own command the overview's O hands a pull request to
// (#395, openspec/changes/archive/2026-12-25-open-command design.md 2 章). Not set by default.
type OpenConfig struct {
	// Command is the program and its arguments, run without a shell: the first is a name
	// looked up in PATH or an absolute path, and OpenTarget in a later one is replaced by
	// the pull request's owner/name#number. Empty is not set.
	Command []string `toml:"command"`
}

// OpenTarget is the one mark [open] command may have: the pull request, as owner/name#number.
const OpenTarget = "{target}"

// The bounds of [open] command.
const (
	MaxOpenArgs     = 16   // the program and its arguments
	MaxOpenArgBytes = 1024 // each of them
)

// OpenProblem is what is wrong with an [open] command (OpenOK: nothing).
type OpenProblem int

const (
	OpenOK          OpenProblem = iota
	OpenTooMany                 // more than MaxOpenArgs
	OpenTooLong                 // one of more than MaxOpenArgBytes
	OpenControl                 // a NUL, a line break, another control character, or not UTF-8
	OpenProgram                 // the first is not a name for PATH nor an absolute path
	OpenProgramMark             // the first has a { or a }
	OpenUnknownMark             // a { or a } that is not OpenTarget's (the mark is given)
	OpenNoTarget                // no OpenTarget after the first
)

// CheckOpenCommand is what is wrong with the [open] command argv, which is not empty, and
// the mark that is not known when that is it (as written: not made safe to show). The
// braces are the marks' only, so that a mark added later does not change what a command
// written today means.
func CheckOpenCommand(argv []string) (OpenProblem, string) {
	if len(argv) > MaxOpenArgs {
		return OpenTooMany, ""
	}
	for _, a := range argv {
		if len(a) > MaxOpenArgBytes {
			return OpenTooLong, ""
		}
		if !utf8.ValidString(a) || strings.ContainsFunc(a, unicode.IsControl) {
			return OpenControl, ""
		}
	}
	prog := argv[0]
	switch {
	case strings.ContainsAny(prog, "{}"):
		return OpenProgramMark, ""
	case prog == "" || strings.TrimSpace(prog) != prog:
		return OpenProgram, ""
	case !filepath.IsAbs(prog) && (strings.ContainsRune(prog, '/') || strings.ContainsRune(prog, filepath.Separator)):
		return OpenProgram, ""
	}
	found := false
	for _, a := range argv[1:] {
		n, bad := openMarks(a)
		if bad != "" {
			return OpenUnknownMark, bad
		}
		found = found || n > 0
	}
	if !found {
		return OpenNoTarget, ""
	}
	return OpenOK, ""
}

// openMarks counts the OpenTarget in the argument a; bad is the first brace that is not
// one's: up to its closing brace when it has one on the way, else the brace alone.
func openMarks(a string) (n int, bad string) {
	for {
		i := strings.IndexAny(a, "{}")
		if i < 0 {
			return n, ""
		}
		a = a[i:]
		if strings.HasPrefix(a, OpenTarget) {
			n++
			a = a[len(OpenTarget):]
			continue
		}
		if a[0] == '{' {
			if j := strings.IndexAny(a[1:], "{}"); j >= 0 && a[1+j] == '}' {
				return n, a[:j+2]
			}
		}
		return n, a[:1]
	}
}

// ExpandOpenCommand is argv with every OpenTarget replaced by target: as many arguments
// as before, the first left as it is.
func ExpandOpenCommand(argv []string, target string) []string {
	out := make([]string, len(argv))
	for i, a := range argv {
		if i > 0 {
			a = strings.ReplaceAll(a, OpenTarget, target)
		}
		out[i] = a
	}
	return out
}
