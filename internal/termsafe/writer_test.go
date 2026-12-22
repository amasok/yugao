package termsafe

import (
	"bytes"
	"fmt"
	"strings"
	"sync"
	"testing"
)

// The web's log is written to by its connections and its command at once: no race (-race),
// and every line whole.
func TestWriterFromManyGoroutines(t *testing.T) {
	t.Parallel()
	var out bytes.Buffer
	w := Writer(&out)
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			for range 50 {
				fmt.Fprintln(w, "一行の\x1bログ")
			}
		})
	}
	wg.Wait()
	if want := strings.Repeat("一行のログ\n", 400); out.String() != want {
		t.Errorf("%d bytes, want %d", out.Len(), len(want))
	}
}
