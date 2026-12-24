package strictjson

import (
	"encoding/json"
	"errors"
	"io"
	"strings"
	"testing"
	"testing/iotest"

	"github.com/amasok/yugao/internal/testguard"
)

func TestMain(m *testing.M) { testguard.Main(m) }

type value struct {
	A string `json:"a"`
}

func TestForms(t *testing.T) {
	t.Parallel()
	const refused = "refused"
	for in, want := range map[string]string{
		`{"a":"x"}`:           "x",
		" {\"a\":\"x\"}\r\n ": "x",
		`{"A":"x"}`:           "x",
		`{"a":"y","a":"x"}`:   "x",
		`null`:                "",
		`{"a":"x"}{}`:         refused,
		`{"a":"x"} null`:      refused,
		`{"a":"x"}]`:          refused,
		`{"a":"x"}}`:          refused,
		`{"a":"x"},`:          refused,
		"{\"a\":\"x\"}\x00":   refused,
		`{"a":"x"`:            refused,
		`{"a":1}`:             refused,
		`[]`:                  refused,
		``:                    refused,
	} {
		for name, read := range map[string]func(v *value) error{
			"Bytes":      func(v *value) error { return Bytes([]byte(in), v) },
			"BytesNewer": func(v *value) error { return BytesNewer([]byte(in), v) },
			"Decode":     func(v *value) error { return Decode(iotest.OneByteReader(strings.NewReader(in)), v) },
		} {
			var v value
			got := refused
			if err := read(&v); err == nil {
				got = v.A
			}
			if got != want {
				t.Errorf("%s %q = %q, want %q", name, in, got, want)
			}
		}
	}
	var v value
	if err := Bytes([]byte(`{"a":"x","b":1}`), &v); err == nil {
		t.Error("Bytes took an unknown key")
	}
	if err := BytesNewer([]byte(`{"a":"x","b":1}`), &v); err != nil || v.A != "x" {
		t.Errorf("BytesNewer = %+v %v", v, err)
	}
}

// The errors tell what was wrong: the entries word them.
func TestErrors(t *testing.T) {
	t.Parallel()
	var v value
	if err := Bytes([]byte(`{"a":"x"} x`), &v); !errors.Is(err, ErrTrailing) {
		t.Errorf("trailing: %v", err)
	}
	if err := Bytes(nil, &v); !errors.Is(err, io.EOF) {
		t.Errorf("empty: %v", err)
	}
	if err := Bytes([]byte(`{"a":`), &v); !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Errorf("cut: %v", err)
	}
	var se *json.SyntaxError
	if err := Bytes([]byte(`{"a":x}`), &v); !errors.As(err, &se) || se.Offset != 6 {
		t.Errorf("syntax: %v", err)
	}
	// A reader that fails after the value (one past its bound) is not its end.
	full := errors.New("full")
	if err := Decode(io.MultiReader(strings.NewReader(`{"a":"x"} `), iotest.ErrReader(full)), &v); !errors.Is(err, ErrTrailing) {
		t.Errorf("a reader that fails: %v", err)
	}
}
