package browser

import (
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/env"
)

// A failed open does not carry the URL (and so the token) in its error: the web logs it.
func TestOpenLoopbackAttackErrorHasNoToken(t *testing.T) {
	const tok = "SECRETTOKENVALUE_abc-123"
	u := "http://localhost:43123/c/acme%2Fapi/chg_01HZZZZZZZZZZZZZZZZZZZZZZZ?t=" + tok
	e := env.Map(map[string]string{"PATH": t.TempDir(), "DISPLAY": ":0", "HOME": t.TempDir()})
	err := OpenLoopback(e, u)
	if err == nil {
		t.Skip("an opener was found")
	}
	if strings.Contains(err.Error(), tok) || strings.Contains(err.Error(), "localhost") {
		t.Errorf("error holds the URL: %v", err)
	}
	// The refusal of a URL not of the form says nothing of it either.
	err = OpenLoopback(e, "http://localhost:1/other?t="+tok)
	if err == nil || strings.Contains(err.Error(), tok) {
		t.Errorf("refusal: %v", err)
	}
}
