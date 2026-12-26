package approvalkey

import (
	"crypto/hkdf"
	"crypto/sha256"
)

// What the user saw of what is to be sent is signed (openspec/changes/archive/2026-12-26-send-all
// design-approve.md 1.1) with a key of its own derived from the approvals' key, as the links
// are (link.go): no signature of an approval, a link or a record passes as another.

// seenInfo is HKDF's info for the key of the records.
const seenInfo = "yugao-send-seen-v1"

func (k *Key) seenKey(create bool) ([]byte, error) {
	key, err := k.load(create)
	if err != nil {
		return nil, err
	}
	defer zero(key)
	return hkdf.Key(sha256.New, key, nil, seenInfo, sha256.Size)
}

// SignSeen is msg's signature with the key of the records, making the approvals' key first
// if there is none (the user writes in the TUI).
func (k *Key) SignSeen(msg []byte) (string, error) {
	sk, err := k.seenKey(true)
	if err != nil {
		return "", err
	}
	defer zero(sk)
	return mac(sk, msg), nil
}

// VerifySeen reports whether sig is msg's signature with the key of the records. With no
// key, no signature is valid (ErrNoKey).
func (k *Key) VerifySeen(msg []byte, sig string) (bool, error) {
	sk, err := k.seenKey(false)
	if err != nil {
		return false, err
	}
	defer zero(sk)
	return verifyMAC(sk, msg, sig), nil
}
