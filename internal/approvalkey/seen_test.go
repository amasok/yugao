package approvalkey

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

// The signature of what the user saw is of a key of its own: no signature of an approval, a
// link or a record passes as another, and checking one makes no key.
func TestSeenSignature(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), FileName)
	k := NewOutsideRepo(path)
	msg := []byte("the same message")
	if _, err := k.VerifySeen(msg, "x"); !errors.Is(err, ErrNoKey) {
		t.Fatalf("no key: %v", err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("checking made a key")
	}
	seen, err := k.SignSeen(msg)
	if err != nil {
		t.Fatal(err)
	}
	approval, err := k.Sign(msg)
	if err != nil {
		t.Fatal(err)
	}
	link, err := k.SignLink(msg)
	if err != nil {
		t.Fatal(err)
	}
	k = NewOutsideRepo(path) // another process
	for name, verify := range map[string]func([]byte, string) (bool, error){"seen": k.VerifySeen, "approval": k.Verify, "link": k.VerifyLink} {
		for of, sig := range map[string]string{"seen": seen, "approval": approval, "link": link} {
			if ok, err := verify(msg, sig); err != nil || ok != (name == of) {
				t.Errorf("the signature of %s as %s: %v, %v", of, name, ok, err)
			}
		}
	}
	for _, sig := range []string{"", "zz", seen[:62]} {
		if ok, _ := k.VerifySeen(msg, sig); ok {
			t.Errorf("%q passes", sig)
		}
	}
	if ok, _ := k.VerifySeen([]byte("another message"), seen); ok {
		t.Error("another message passes")
	}
}
