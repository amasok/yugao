package app

import (
	"bytes"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/store"
	"github.com/amasok/yugao/internal/testguard"
)

func TestMain(m *testing.M) { testguard.Main(m) }

// The stores' waits are raceSlow times longer (race_test.go, #127), before any test.
func init() { store.SlowForTests(raceSlow) }

// An id is its prefix and a ULID: the time in its first 10 characters, then the random part.
func TestNewID(t *testing.T) {
	t.Parallel()
	d := deps{clock: newClock(time.UnixMilli(1469918176385)), rand: bytes.NewReader(bytes.Repeat([]byte{0xff}, 10))}
	id, err := d.newID(review.PrefixThread)
	if err != nil {
		t.Fatal(err)
	}
	// 1469918176385 ms is 01ARYZ6S41 (the ULID spec's example); 80 bits of 1 are 16 Zs.
	if id != "th_01ARYZ6S41ZZZZZZZZZZZZZZZZ" || !review.ValidID(review.PrefixThread, id) {
		t.Errorf("newID = %q", id)
	}
	d.rand = bytes.NewReader(make([]byte, 10))
	if id, _ := d.newID(review.PrefixChange); id != "chg_01ARYZ6S410000000000000000" {
		t.Errorf("newID = %q", id)
	}
	d.rand = bytes.NewReader(nil)
	if _, err := d.newID(review.PrefixChange); err == nil {
		t.Error("newID without randomness")
	}
}
