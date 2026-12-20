package main

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/i18n"
)

// The words of the English data have no Japanese, and the Japanese ones do (so the check
// below can tell).
func TestWordsOfLanguages(t *testing.T) {
	for lang, w := range map[string]words{"en": wordsOf["en"], "ja": wordsOf["ja"]} {
		fields := []string{w.dueTitle, w.dueBody, w.dueSort, w.dueShow, w.dueFixed, w.dueReply, w.dueRequest,
			w.emptyTitle, w.emptyBody, w.emptyComment, w.usageTitle, w.usageBody}
		for i, f := range fields {
			if f == "" {
				t.Errorf("%s: field %d is empty", lang, i)
			}
			if got := i18n.HasJapanese(f); got != (lang == "ja") {
				t.Errorf("%s: field %d %q: HasJapanese = %v", lang, i, f, got)
			}
		}
	}
}

// -lang en makes a repository with no Japanese in it: neither in the files (README and the
// like) nor in the commit messages nor in the branch names.
func TestEnglishRepositoryHasNoJapanese(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "work")
	if err := run(context.Background(), dir, wordsOf["en"]); err != nil {
		t.Fatal(err)
	}
	repo := filepath.Join(dir, RepoName)
	for _, args := range [][]string{
		{"log", "--all", "--format=%an %ae %s%n%b"},
		{"for-each-ref", "--format=%(refname) %(subject)"},
	} {
		out, err := exec.Command("git", append([]string{"-C", repo}, args...)...).CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v: %s", args, err, out)
		}
		if i18n.HasJapanese(string(out)) {
			t.Errorf("git %v has Japanese: %s", args, out)
		}
	}
	// the files of every branch
	out, err := exec.Command("git", "-C", repo, "for-each-ref", "--format=%(refname:short)", "refs/heads").Output()
	if err != nil {
		t.Fatal(err)
	}
	for _, br := range strings.Fields(string(out)) {
		files, err := exec.Command("git", "-C", repo, "ls-tree", "-r", "--name-only", br).Output()
		if err != nil {
			t.Fatal(err)
		}
		for _, f := range strings.Fields(string(files)) {
			body, err := exec.Command("git", "-C", repo, "show", br+":"+f).Output()
			if err != nil {
				t.Fatal(err)
			}
			if i18n.HasJapanese(f) || i18n.HasJapanese(string(body)) {
				t.Errorf("%s:%s has Japanese", br, f)
			}
		}
	}
}

// -lang with a value that is not ja or en stops with 2 and writes nothing; no -lang is ja.
func TestMainLangFlag(t *testing.T) {
	bin := filepath.Join(t.TempDir(), "demodata")
	if out, err := exec.Command("go", "build", "-o", bin, ".").CombinedOutput(); err != nil {
		t.Fatalf("build: %v: %s", err, out)
	}
	for _, lang := range []string{"xx", "", "EN", "ja ", "en,ja", "fr"} {
		dir := filepath.Join(t.TempDir(), "work")
		cmd := exec.Command(bin, "-dir", dir, "-lang", lang)
		cmd.Env = append(os.Environ(), "XDG_CONFIG_HOME="+filepath.Join(t.TempDir(), "config"))
		err := cmd.Run()
		ee, ok := err.(*exec.ExitError)
		if !ok || ee.ExitCode() != 2 {
			t.Errorf("-lang %q: %v, want exit 2", lang, err)
		}
		if _, err := os.Stat(dir); err == nil {
			t.Errorf("-lang %q: wrote %s", lang, dir)
		}
	}
}
