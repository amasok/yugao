// Package strictjson reads exactly one JSON value, for what another process or a file hands
// to an entry (Issue #354): no key the value does not have, nothing but space after it.
//
// What it leaves to the caller: the bound of the size (give it bytes already bounded, or a
// reader that is), invalid UTF-8 (encoding/json makes it U+FFFD), and what encoding/json
// takes: a key spelt in another case, and the last of a key given twice. An entry that
// refuses one of those checks it itself (chromehost's parse, webauthn's clientDataJSON).
//
// archtest keeps json.NewDecoder out of the other packages (strictjson_test.go). The
// standard library only.
package strictjson

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
)

// ErrTrailing is something after the value, or a reader that failed there (one past its
// bound).
var ErrTrailing = errors.New("something follows the JSON value")

// Decode reads r to its end as one value into v. An error of the value is encoding/json's
// own (a *json.SyntaxError, io.ErrUnexpectedEOF…) or r's. With an error, v may be half
// filled.
func Decode(r io.Reader, v any) error { return decode(r, v, false) }

// Bytes is Decode of b.
func Bytes(b []byte, v any) error { return decode(bytes.NewReader(b), v, false) }

// BytesNewer is Bytes, but passes over a key v does not have: for what a newer yugao may
// say more in.
func BytesNewer(b []byte, v any) error { return decode(bytes.NewReader(b), v, true) }

func decode(r io.Reader, v any, unknown bool) error {
	d := json.NewDecoder(r)
	if !unknown {
		d.DisallowUnknownFields()
	}
	if err := d.Decode(v); err != nil {
		return err
	}
	// Token, not More: More does not see a ] or a } there.
	if _, err := d.Token(); err != io.EOF {
		return ErrTrailing
	}
	return nil
}
