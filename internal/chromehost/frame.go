// Package chromehost is `yugao chrome host`: the other end of the Chrome extension's Native
// Messaging (openspec/changes/archive/2026-12-24-chrome-ask design-bridge.md 2・3 章, ADR 0120). Chrome starts it
// as a child process and speaks over its standard input and output; it opens no port and no
// socket. It takes one extension only (Origin) and ten commands only, reads and writes the
// local stores through the use cases it is given (Repos), and writes as user:chrome, who may
// only start a talk with the agent and go on with it.
//
// Everything that comes in is untrusted: what the page showed is compared with the local diff
// and never kept, put in a message, a path or git's arguments, nor written to the log. What
// goes out are the read models (through termsafe), the local diff's files and lines for the
// extension's panel to choose a line in (files and lines: through termsafe, within bounds,
// kept nowhere; openspec/changes/archive/2026-12-25-chrome-ask-panel-lines design-safety.md) and fixed kinds of
// refusal: no error's own words, no place on this computer but the paths inside a repository.
package chromehost

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"

	"github.com/amasok/yugao/internal/i18n"
)

// The bounds of one message (design-bridge.md 2 章): what comes in, and what goes out
// (Chrome takes 1 MB).
const (
	maxIn  = 128 << 10
	maxOut = 900 << 10
)

var (
	tFrameTooLarge = i18n.New("受けた 1 通が大きすぎます", "a message received is too large")
	tFrameCut      = i18n.New("受けた 1 通が途中で切れています", "a message received was cut")

	errFrameTooLarge = i18n.Errorf(tFrameTooLarge)
	errFrameCut      = i18n.Errorf(tFrameCut)
)

// readFrame reads one message: 4 bytes of length in the computer's byte order, then the JSON.
// io.EOF is the input closed between two messages. A length over maxIn is refused with
// nothing more read, and the room taken grows with what really comes, not with the length.
func readFrame(r io.Reader) ([]byte, error) {
	var head [4]byte
	if _, err := io.ReadFull(r, head[:]); err != nil {
		if errors.Is(err, io.ErrUnexpectedEOF) {
			return nil, errFrameCut
		}
		return nil, err
	}
	n := binary.NativeEndian.Uint32(head[:])
	if n > maxIn {
		return nil, errFrameTooLarge
	}
	var b bytes.Buffer
	got, err := io.Copy(&b, io.LimitReader(r, int64(n)))
	if err != nil {
		return nil, err
	}
	if got != int64(n) {
		return nil, errFrameCut
	}
	return b.Bytes(), nil
}

// encode is v as the JSON sent: no HTML escapes (the extension shows it as text only), no
// newline at the end.
func encode(v any) ([]byte, error) {
	var b bytes.Buffer
	e := json.NewEncoder(&b)
	e.SetEscapeHTML(false)
	if err := e.Encode(v); err != nil {
		return nil, err
	}
	return bytes.TrimSuffix(b.Bytes(), []byte("\n")), nil
}

// writeFrame writes the JSON b as one message, in one write.
func writeFrame(w io.Writer, b []byte) error {
	out := binary.NativeEndian.AppendUint32(make([]byte, 0, 4+len(b)), uint32(len(b)))
	_, err := w.Write(append(out, b...))
	return err
}
