package approvalkey

import (
	"path/filepath"
	"strings"
	"testing"
)

// NewAgentSyncs and NewOthersGate take the repositories as New does (#128): a list that
// was not given (nil) and a repository without its git folder stop at once, and every
// folder of a given repository (its work tree, git folder and opened folder) is kept out.
func TestInsideListRequired(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state", AgentSyncFile)
	mustPanic := func(t *testing.T, want string, f func()) {
		t.Helper()
		defer func() {
			r := recover()
			if r == nil {
				t.Fatal("no panic")
			}
			if s, _ := r.(string); !strings.Contains(s, want) {
				t.Fatalf("panic %v, want %q", r, want)
			}
		}()
		f()
	}
	makers := map[string]func(string, []Inside){
		"NewAgentSyncs": func(p string, in []Inside) { NewAgentSyncs(p, in) },
		"NewOthersGate": func(p string, in []Inside) { NewOthersGate(p, in) },
	}
	for name, mk := range makers {
		t.Run(name+" nil", func(t *testing.T) {
			mustPanic(t, name+": the repositories are not given", func() { mk(path, nil) })
		})
		t.Run(name+" no git folder", func(t *testing.T) {
			mustPanic(t, name+": a repository's git folder is not given", func() {
				mk(path, []Inside{{Common: t.TempDir()}, {Top: t.TempDir()}})
			})
		})
		t.Run(name+" none", func(t *testing.T) {
			mk(path, NoRepo()) // an explicit empty list is no repository
		})
	}

	for _, field := range []string{"Top", "Common", "Folder"} {
		t.Run("kept out of "+field, func(t *testing.T) {
			repo := t.TempDir()
			in := Inside{Top: t.TempDir(), Common: t.TempDir()}
			switch field {
			case "Top":
				in.Top = repo
			case "Common":
				in.Common = repo
			case "Folder":
				in.Folder = repo
			}
			list := []Inside{{Common: t.TempDir()}, in}
			if err := NewAgentSyncs(filepath.Join(repo, "s", AgentSyncFile), list).Check(); err == nil {
				t.Error("agent syncs inside the repository's " + field + " were used")
			}
			err := NewOthersGate(filepath.Join(repo, "s", OthersReadFile), list).Update(func(*OthersRecord) bool { return true })
			if err == nil {
				t.Error("others gate inside the repository's " + field + " was used")
			}
		})
	}
}
