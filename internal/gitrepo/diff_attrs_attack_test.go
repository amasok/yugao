package gitrepo

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/domain/anchor"
	"github.com/amasok/yugao/internal/env"
	"github.com/amasok/yugao/internal/testsupport/gitfixture"
)

// No attribute decides how the diff shows a file: whatever the sandbox writes (the
// repository's info/attributes, a .gitattributes in the tree, the working tree or the
// index, core.attributesFile in any settings, the XDG attributes, GIT_ATTR_*), a text
// file's change is shown line by line, and a file with a NUL is still binary.

// attrSpots are the places an attribute line can be put. Each writes line (and, for a
// "diff=x" line, x's settings) into r, and returns the variables the Env gets.
var attrSpots = []struct {
	name string
	put  func(t *testing.T, r *gitfixture.Repo, line string) map[string]string
}{
	{"info/attributes", func(t *testing.T, r *gitfixture.Repo, line string) map[string]string {
		writeAttrFile(t, filepath.Join(r.CommonDir(), "info", "attributes"), line)
		return nil
	}},
	{"tree", func(t *testing.T, r *gitfixture.Repo, line string) map[string]string {
		r.Write(".gitattributes", line+"\n")
		r.Write("sub/.gitattributes", line+"\n")
		r.Commit("attributes")
		return nil
	}},
	{"working tree", func(t *testing.T, r *gitfixture.Repo, line string) map[string]string {
		r.Write(".gitattributes", line+"\n")
		writeAttrFile(t, filepath.Join(r.CommonDir(), ".gitattributes"), line)
		return nil
	}},
	{"index", func(t *testing.T, r *gitfixture.Repo, line string) map[string]string {
		r.Write(".gitattributes", line+"\n")
		r.Git("add", ".gitattributes")
		return nil
	}},
	{"repository core.attributesFile", func(t *testing.T, r *gitfixture.Repo, line string) map[string]string {
		p := filepath.Join(t.TempDir(), "attrs")
		writeAttrFile(t, p, line)
		r.Git("config", "core.attributesFile", p)
		return nil
	}},
	{"global core.attributesFile", func(t *testing.T, r *gitfixture.Repo, line string) map[string]string {
		dir := t.TempDir()
		p := filepath.Join(dir, "attrs")
		writeAttrFile(t, p, line)
		cfg := filepath.Join(dir, "gitconfig")
		if out, err := exec.Command("git", "config", "--file", cfg, "core.attributesFile", p).CombinedOutput(); err != nil {
			t.Fatalf("%v %s", err, out)
		}
		return map[string]string{"GIT_CONFIG_GLOBAL": cfg}
	}},
	{"XDG attributes", func(t *testing.T, r *gitfixture.Repo, line string) map[string]string {
		dir := t.TempDir()
		writeAttrFile(t, filepath.Join(dir, "git", "attributes"), line)
		return map[string]string{"XDG_CONFIG_HOME": dir}
	}},
	{"global attr.tree", func(t *testing.T, r *gitfixture.Repo, line string) map[string]string {
		// The head's own tree (in the diff's store) with the line, named by the settings
		// (only noAttributes' GIT_ATTR_SOURCE is stronger).
		r.Write(".gitattributes", line+"\n")
		r.Commit("attributes")
		cfg := filepath.Join(t.TempDir(), "gitconfig")
		if out, err := exec.Command("git", "config", "--file", cfg, "attr.tree", r.OID("HEAD^{tree}")).CombinedOutput(); err != nil {
			t.Fatalf("%v %s", err, out)
		}
		return map[string]string{"GIT_CONFIG_GLOBAL": cfg}
	}},
	{"GIT_ATTR_SOURCE", func(t *testing.T, r *gitfixture.Repo, line string) map[string]string {
		// A tree of the store (the head's own, which the diff reads) that has the line.
		r.Write(".gitattributes", line+"\n")
		r.Commit("attributes")
		return map[string]string{"GIT_ATTR_SOURCE": r.OID("HEAD^{tree}"), "GIT_ATTR_NOSYSTEM": "0"}
	}},
}

// attrEnv is the tests' environment (osEnv) with a home of its own and more set.
func attrEnv(t *testing.T, more map[string]string) env.Env {
	t.Helper()
	m := map[string]string{}
	for _, kv := range osEnv.Environ() {
		if k, v, ok := strings.Cut(kv, "="); ok && k != "" {
			m[k] = v
		}
	}
	m["HOME"] = t.TempDir()
	delete(m, "XDG_CONFIG_HOME")
	for k, v := range more {
		m[k] = v
	}
	return env.Map(m)
}

func writeAttrFile(t *testing.T, p, line string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(line+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
}

// attrLines are the lines that would hide a text file's change ("Binary files differ").
// "diff=x" comes with x's settings (binary, a text conversion) in the repository.
var attrLines = []string{"* -diff", "* binary", "* diff=x", "*.txt -diff", "sub/** -text -diff"}

func TestAttackDiffAttributesHideNoChange(t *testing.T) {
	t.Parallel()
	for _, spot := range attrSpots {
		for _, line := range attrLines {
			t.Run(spot.name+"/"+line, func(t *testing.T) {
				t.Parallel()
				r := gitfixture.New(t)
				r.Write("sub/x.txt", "1\n2\nold\n4\n")
				r.Write("bin.dat", "a\x00b\n")
				base := r.Commit("base")
				r.Write("sub/x.txt", "1\n2\nnew\n4\n")
				r.Write("bin.dat", "a\x00c\n")
				r.Commit("change")
				if strings.Contains(line, "diff=x") {
					r.Git("config", "diff.x.binary", "true")
					r.Git("config", "diff.x.textconv", "false")
					r.Git("config", "diff.x.command", "false")
				}
				more := spot.put(t, r, line)
				head := r.Head()
				repo, err := Open(ctx, attrEnv(t, more), r.Dir)
				if err != nil {
					t.Fatal(err)
				}
				files, err := repo.Diff(ctx, base, head)
				if err != nil {
					t.Fatalf("Diff: %v", err)
				}
				checkAttrDiff(t, files)
			})
		}
	}
}

// checkAttrDiff checks that sub/x.txt's change is shown line by line and bin.dat is binary.
func checkAttrDiff(t *testing.T, files []anchor.File) {
	t.Helper()
	by := map[string]anchor.File{}
	for _, f := range files {
		by[f.Path] = f
	}
	x := by["sub/x.txt"]
	if x.Binary || len(x.Hunks) != 1 || x.Additions != 1 || x.Deletions != 1 {
		t.Fatalf("sub/x.txt = %+v (files %+v)", x, files)
	}
	var del, add string
	for _, l := range x.Hunks[0].Lines {
		switch l.Kind {
		case anchor.Del:
			del = l.Text
		case anchor.Add:
			add = l.Text
		}
	}
	if del != "old" || add != "new" {
		t.Errorf("sub/x.txt hunk = %+v", x.Hunks[0])
	}
	if b, ok := by["bin.dat"]; !ok || !b.Binary || len(b.Hunks) != 0 {
		t.Errorf("bin.dat = %+v", b)
	}
}

// An attribute that would show a binary file as text ("diff", "text") does not: a file
// with a NUL is binary, as git finds it by its bytes.
func TestAttackDiffAttributesShowNoBinaryAsText(t *testing.T) {
	t.Parallel()
	for _, line := range []string{"* diff", "* text", "* diff=x"} {
		t.Run(line, func(t *testing.T) {
			t.Parallel()
			r := gitfixture.New(t)
			r.Write("sub/x.txt", "1\n2\nold\n4\n")
			r.Write("bin.dat", "a\x00b\n")
			base := r.Commit("base")
			r.Write("sub/x.txt", "1\n2\nnew\n4\n")
			r.Write("bin.dat", "a\x00c\n")
			r.Write(".gitattributes", line+"\n")
			head := r.Commit("change")
			r.Git("config", "diff.x.binary", "false")
			writeAttrFile(t, filepath.Join(r.CommonDir(), "info", "attributes"), line)
			repo, err := Open(ctx, attrEnv(t, nil), r.Dir)
			if err != nil {
				t.Fatal(err)
			}
			files, err := repo.Diff(ctx, base, head)
			if err != nil {
				t.Fatalf("Diff: %v", err)
			}
			checkAttrDiff(t, files)
		})
	}
}

// In a SHA-256 repository too (the diff's repository of its own has the same object
// format, and the empty tree its attributes are read from is SHA-256's).
func TestAttackDiffAttributesSHA256(t *testing.T) {
	t.Parallel()
	gitfixture.Env(t)
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	dir = filepath.Join(dir, "repo")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("git", "init", "-q", "-b", "main", "--object-format=sha256", dir).CombinedOutput(); err != nil {
		t.Skipf("git has no SHA-256 repositories: %v %s", err, out)
	}
	r := gitfixture.At(t, dir)
	r.Write("sub/x.txt", "1\n2\nold\n4\n")
	r.Write("bin.dat", "a\x00b\n")
	base := r.Commit("base")
	r.Write("sub/x.txt", "1\n2\nnew\n4\n")
	r.Write("bin.dat", "a\x00c\n")
	r.Write(".gitattributes", "* -diff\n")
	head := r.Commit("change")
	if len(head) != 64 {
		t.Fatalf("head %q is not a SHA-256 id", head)
	}
	writeAttrFile(t, filepath.Join(r.CommonDir(), "info", "attributes"), "* -diff")
	repo, err := Open(ctx, attrEnv(t, nil), dir)
	if err != nil {
		t.Fatal(err)
	}
	files, err := repo.Diff(ctx, base, head)
	if err != nil {
		t.Fatalf("Diff: %v", err)
	}
	checkAttrDiff(t, files)
}

// The Env's GIT_ATTR_* are taken out for every Policy; the diff's own are put back.
func TestEnvironDropsAttrVariables(t *testing.T) {
	t.Parallel()
	e := env.Map(map[string]string{"GIT_ATTR_SOURCE": "HEAD", "GIT_ATTR_NOSYSTEM": "0", "GIT_ATTR_X": "1"})
	for _, p := range []Policy{Read, Net, Ghq, GhqGet} {
		for _, kv := range Environ(e, p) {
			if strings.HasPrefix(kv, "GIT_ATTR_") {
				t.Errorf("policy %d keeps %s", p, kv)
			}
		}
	}
	got := lastValues(Environ(e, Read, noAttributes(false)...))
	if got["GIT_ATTR_NOSYSTEM"] != "1" || got["GIT_ATTR_SOURCE"] != emptyTree(false) || got["GIT_ATTR_X"] != "" {
		t.Errorf("diff's environment = %v", got)
	}
}
