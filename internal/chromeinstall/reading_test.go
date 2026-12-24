package chromeinstall

import (
	"os"
	"path/filepath"
	"testing"
)

// What of Chrome's JSON is taken as yugao's own, to be written over or removed (#354).
func TestOursJSONForms(t *testing.T) {
	const own = `{"name":"` + HostName + `","description":"d","path":"/x/host","type":"stdio","allowed_origins":["chrome-extension://a/"]}`
	path := filepath.Join(t.TempDir(), "x.json")
	for in, want := range map[string]bool{
		own:                           true,
		own + "\n":                    true,
		own + `{}`:                    false,
		own + ` x`:                    false,
		`{"more":1,` + own[1:]:        false,
		own[:len(own)-1]:              false,
		`{"name":"` + HostName + `"}`: false,
	} {
		if err := os.WriteFile(path, []byte(in), 0o600); err != nil {
			t.Fatal(err)
		}
		if got := oursJSON(path); got != want {
			t.Errorf("%s = %v", in, got)
		}
	}
}
