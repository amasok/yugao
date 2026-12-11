package archtest

import (
	"go/parser"
	"go/token"
	"strings"
	"testing"
)

// TestGitEnvUsesAttack feeds gitEnvUses the ways a git's environment could be made outside
// gitrepo.Environ, and checks each is found (or, for the allowed shapes, is not).
func TestGitEnvUsesAttack(t *testing.T) {
	const head = "package p\nimport \"github.com/amasok/yugao/internal/env\"\n"
	tests := []struct {
		name, pkg, rel, src string
		wantBad             int  // number of breaks at least (exactly when exact)
		wantCalls           bool // the command maker calls Environ
	}{
		{"maker is fine", "internal/gitrepo", "internal/gitrepo/x.go",
			head + "func gitCmd(e env.Env){ c, _ := env.Command(nil, e, \"git\"); c.Env = Environ(e, Read) }", 0, true},
		{"env.Command in another function", "internal/gitrepo", "internal/gitrepo/x.go",
			head + "func gitCmd(e env.Env){ c, _ := env.Command(nil, e, \"git\"); c.Env = Environ(e, Read) }\nfunc g(e env.Env){ env.Command(nil, e, \"git\") }", 1, true},
		{"renamed import", "internal/gitrepo", "internal/gitrepo/x.go",
			"package p\nimport e2 \"github.com/amasok/yugao/internal/env\"\nfunc g(e e2.Env){ e2.Command(nil, e, \"git\") }", 1, false},
		{"Env set to the Env's own", "internal/gitrepo", "internal/gitrepo/x.go",
			head + "func gitCmd(e env.Env){ c, _ := env.Command(nil, e, \"git\"); c.Env = e.Environ() }", 2, false},
		{"Env set to os.Environ", "internal/gitrepo", "internal/gitrepo/x.go",
			head + "func gitCmd(e env.Env){ var c X; c.Env = os.Environ() }", 2, false},
		{"Env appended after Environ", "internal/gitrepo", "internal/gitrepo/x.go",
			head + "func gitCmd(e env.Env){ var c X; c.Env = append(Environ(e, Read), \"A=1\") }", 1, true},
		{"Env in a composite literal", "internal/gitrepo", "internal/gitrepo/x.go",
			head + "func gitCmd(e env.Env){ _ = &X{Env: nil} }", 1, false},
		{"Env in a composite literal, Environ", "internal/gitrepo", "internal/gitrepo/x.go",
			head + "func gitCmd(e env.Env){ _ = &X{Env: Environ(e, Net)} }", 0, true},
		{"Env assigned in a multi-assign", "internal/gitrepo", "internal/gitrepo/x.go",
			head + "func f(e env.Env){ var c X; c.Env, c.Dir = e.Environ(), \"\" }", 2, false},
		{"Environ() call in a closure", "internal/gitrepo", "internal/gitrepo/x.go",
			head + "var f = func(e env.Env) []string { return e.Environ() }", 1, false},
		{"Environ() allowed only in environ.go's Environ", "internal/gitrepo", "internal/gitrepo/environ.go",
			head + "func Environ(e env.Env) []string { return e.Environ() }\nfunc other(e env.Env) []string { return e.Environ() }", 1, false},
		{"GIT_ string outside the allowed files", "internal/gitrepo", "internal/gitrepo/other.go",
			head + "var v = []string{\"GIT_DIR=/x\"}", 1, false},
		{"GIT_ string in a raw string", "internal/gitrepo", "internal/gitrepo/other.go",
			head + "var v = `GIT_DIR`", 1, false},
		{"GIT_ string in an allowed file", "internal/gitrepo", "internal/gitrepo/push.go",
			head + "var v = \"GIT_CEILING_DIRECTORIES=\"", 0, false},
		{"ghq: env.Command outside runIn", "internal/ghq", "internal/ghq/root.go",
			head + "func other(e env.Env){ env.Command(nil, e, \"ghq\") }", 1, false},
		{"ghq: runIn with gitrepo.Environ", "internal/ghq", "internal/ghq/root.go",
			head + "func runIn(e env.Env){ c, _ := env.Command(nil, e, \"ghq\"); c.Env = gitrepo.Environ(e, gitrepo.Ghq) }", 0, true},
		{"ghq: runIn with a bare Environ", "internal/ghq", "internal/ghq/root.go",
			head + "func runIn(e env.Env){ c, _ := env.Command(nil, e, \"ghq\"); c.Env = Environ(e, 2) }", 1, false},
		{"ghq: runIn with another package's Environ", "internal/ghq", "internal/ghq/root.go",
			head + "func runIn(e env.Env){ c, _ := env.Command(nil, e, \"ghq\"); c.Env = other.Environ(e, 2) }", 1, false},
		{"gitrepo: gitCmd with gitrepo.Environ is not the rule", "internal/gitrepo", "internal/gitrepo/x.go",
			head + "func gitCmd(e env.Env){ var c X; c.Env = gitrepo.Environ(e, 1) }", 1, false},
		{"another package is not checked for the command", "internal/app", "internal/app/x.go",
			head + "func f(e env.Env){ env.Command(nil, e, \"git\"); var c X; c.Env = e.Environ() }", 0, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fset := token.NewFileSet()
			f, err := parser.ParseFile(fset, "p.go", tt.src, parser.SkipObjectResolution)
			if err != nil {
				t.Fatal(err)
			}
			bad, calls := gitEnvUses(fset, f, tt.pkg, tt.rel)
			if len(bad) != tt.wantBad {
				t.Errorf("found %d breaks, want %d: %q", len(bad), tt.wantBad, bad)
			}
			if calls != tt.wantCalls {
				t.Errorf("calls = %v, want %v", calls, tt.wantCalls)
			}
		})
	}
}

// The real command makers are in the table, so that a package whose maker stops calling
// Environ is reported.
func TestGitEnvMakersAreTheRealOnes(t *testing.T) {
	if commandMakersOf["internal/gitrepo"] != "gitCmd" || commandMakersOf["internal/ghq"] != "runIn" {
		t.Errorf("commandMakersOf = %v", commandMakersOf)
	}
	for _, f := range gitVarFiles {
		if !strings.HasPrefix(f, "internal/gitrepo/") {
			t.Errorf("gitVarFiles has %s", f)
		}
	}
}
