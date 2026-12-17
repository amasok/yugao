package i18n

import (
	"strings"
	"sync"
	"testing"
)

// The filter set and cleared while texts are read from other goroutines: no race (-race),
// and every text is one of the two forms.
func TestGlyphFilterConcurrent(t *testing.T) {
	t.Cleanup(func() { SetGlyphFilter(nil) })
	x := newText("a…", "b…")
	ascii := strings.NewReplacer("…", "...").Replace
	var wg sync.WaitGroup
	for range 4 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for range 500 {
				if got := x.In(En); got != "b…" && got != "b..." {
					t.Errorf("got %q", got)
					return
				}
			}
		}()
	}
	for i := range 500 {
		if i%2 == 0 {
			SetGlyphFilter(ascii)
		} else {
			SetGlyphFilter(nil)
		}
	}
	wg.Wait()
}

// A filter that rewrites everything (even the format's verbs) still leaves the arguments
// alone, and the cleared filter leaves nothing behind.
func TestGlyphFilterArgsNeverFiltered(t *testing.T) {
	t.Cleanup(func() { SetGlyphFilter(nil) })
	SetGlyphFilter(strings.NewReplacer("…", "X").Replace)
	x := newText("…%s…", "…%s…")
	if got := x.F(En, "…"); got != "X…X" {
		t.Errorf("got %q", got)
	}
	// A filter set twice: the last one only.
	SetGlyphFilter(strings.NewReplacer("…", "Y").Replace)
	if got := x.F(En, "…"); got != "Y…Y" {
		t.Errorf("second filter: %q", got)
	}
	SetGlyphFilter(nil)
	if got := x.F(En, "…"); got != "………" {
		t.Errorf("cleared: %q", got)
	}
}
