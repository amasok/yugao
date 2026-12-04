package approvalkey

import (
	"crypto/hkdf"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"sync"
)

// The link of a change to its pull request is signed too (openspec/changes/archive/2026-12-04-review-response
// design.md 2.5), with a key derived from the approvals' key: the MCP server checks links
// before it reads a pull request, and an HMAC key that checks can sign too, so the MCP
// server is given the derived key only (LinkVerifier), never the key that signs approvals.

// linkInfo is HKDF's info for the link key.
const linkInfo = "yugao-pr-link-v1"

// linkKey derives the link key from the approvals' key.
func linkKey(key []byte) ([]byte, error) {
	return hkdf.Key(sha256.New, key, nil, linkInfo, sha256.Size)
}

func zero(b []byte) {
	for i := range b {
		b[i] = 0
	}
}

// SignLink is msg's signature with the link key, making the approvals' key first if
// there is none (the user links a pull request in the TUI).
func (k *Key) SignLink(msg []byte) (string, error) {
	key, err := k.load(true)
	if err != nil {
		return "", err
	}
	lk, err := linkKey(key)
	zero(key)
	if err != nil {
		return "", err
	}
	defer zero(lk)
	return mac(lk, msg), nil
}

// VerifyLink reports whether sig is msg's signature with the link key. With no key, no
// signature is valid (ErrNoKey).
func (k *Key) VerifyLink(msg []byte, sig string) (bool, error) {
	key, err := k.load(false)
	if err != nil {
		return false, err
	}
	lk, err := linkKey(key)
	zero(key)
	if err != nil {
		return false, err
	}
	defer zero(lk)
	return verifyMAC(lk, msg, sig), nil
}

func verifyMAC(key, msg []byte, sig string) bool {
	want, err := hex.DecodeString(sig)
	if err != nil || len(want) != sha256.Size {
		return false
	}
	h := hmac.New(sha256.New, key)
	h.Write(msg)
	return hmac.Equal(h.Sum(nil), want)
}

// LinkVerifier checks links' signatures with the link key alone: what the MCP server is
// given. It reads the approvals' key once, the first time a key is there, keeps only the
// key derived from it, and never makes a key.
type LinkVerifier struct {
	k *Key

	mu  sync.Mutex
	key []byte // the link key, once read
}

// NewLinkVerifier is a verifier of the links signed with k's link key.
func NewLinkVerifier(k *Key) *LinkVerifier { return &LinkVerifier{k: k} }

// VerifyLink reports whether sig is msg's signature. With no key yet, none is (ErrNoKey).
func (v *LinkVerifier) VerifyLink(msg []byte, sig string) (bool, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.key == nil {
		key, err := v.k.load(false)
		if err != nil {
			return false, err
		}
		lk, err := linkKey(key)
		zero(key)
		if err != nil {
			return false, err
		}
		v.key = lk
	}
	return verifyMAC(v.key, msg, sig), nil
}
