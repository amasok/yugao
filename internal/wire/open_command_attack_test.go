//go:build unix

package wire

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/amasok/yugao/internal/workspace"
	"github.com/amasok/yugao/internal/xdg"
)

// The ways to config.toml that pass a repository without ending in it, and a registration
// that cannot be read (#395, design.md 5.1).
func TestAttackOpenCommandSettingWays(t *testing.T) {
	t.Parallel()
	for name, prepare := range map[string]func(t *testing.T, base, web string){
		// config.toml -> a link in the repository -> a file outside: who writes the
		// repository picks the file.
		"through a link in a registered repository": func(t *testing.T, base, web string) {
			outside := filepath.Join(base, "dots", "config.toml")
			linkConfig(t, outside)
			hop := filepath.Join(web, "hop.toml")
			path := xdg.ConfigFile(tenv(t))
			if err := os.Symlink(outside, hop); err != nil {
				t.Fatal(err)
			}
			if err := os.Remove(path); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(hop, path); err != nil {
				t.Fatal(err)
			}
		},
		// yugao's config folder itself is a link into the repository.
		"the folder is a link into a registered repository": func(t *testing.T, base, web string) {
			dir := filepath.Dir(xdg.ConfigFile(tenv(t)))
			in := filepath.Join(web, "yugao")
			// (repos.toml is in the same folder: registered before it is moved)
			if err := os.Rename(dir, in); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(in, dir); err != nil {
				t.Fatal(err)
			}
		},
		"repos.toml is broken": func(t *testing.T, base, web string) {
			p := filepath.Join(filepath.Dir(xdg.ConfigFile(tenv(t))), workspace.ReposFile)
			if err := os.WriteFile(p, []byte("[[repo\n"), 0o600); err != nil {
				t.Fatal(err)
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			base := realTemp(t)
			web := filepath.Join(base, "web")
			mkRepo(t, web)
			writeConfig(t, openOK)
			registerMCP(t, workspace.Entry{GitHub: "acme/web", Path: web})
			if argv, why := openOf(t, base); argv == nil || why != "" {
				t.Fatalf("before: %q %q", argv, why)
			}
			prepare(t, base, web)
			if argv, why := openOf(t, base); argv != nil || why == "" {
				t.Fatalf("argv %q, why %q", argv, why)
			}
		})
	}
}
