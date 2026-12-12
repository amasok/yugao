package wire

import (
	"sync/atomic"
	"testing"
)

// countingVerifier counts the checks that reach the key.
type countingVerifier struct {
	n  atomic.Int32
	ok bool
}

func (c *countingVerifier) VerifyLink([]byte, string) (bool, error) {
	c.n.Add(1)
	return c.ok, nil
}

// A link checked once is not checked against approval.key again; one that did not check
// out is checked each time (#16). wire's verifiedLinks: the assembly's own.
func TestVerifiedLinksKept(t *testing.T) {
	t.Parallel()
	good := &countingVerifier{ok: true}
	v := &verifiedLinks{v: good, seen: map[string]bool{}}
	for range 3 {
		if ok, err := v.VerifyLink([]byte("m"), "s"); !ok || err != nil {
			t.Fatalf("verify = %v, %v", ok, err)
		}
	}
	if good.n.Load() != 1 {
		t.Errorf("the key was read %d times", good.n.Load())
	}
	// Another message (a link the store changed) is checked again.
	if _, err := v.VerifyLink([]byte("m2"), "s"); err != nil || good.n.Load() != 2 {
		t.Errorf("another message: %d checks, %v", good.n.Load(), err)
	}
	bad := &countingVerifier{}
	v = &verifiedLinks{v: bad, seen: map[string]bool{}}
	for range 2 {
		if ok, _ := v.VerifyLink([]byte("m"), "s"); ok {
			t.Fatal("a bad link checked out")
		}
	}
	if bad.n.Load() != 2 {
		t.Errorf("a bad link was checked %d times", bad.n.Load())
	}
}
