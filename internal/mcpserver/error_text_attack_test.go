package mcpserver

import (
	"errors"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/termsafe"
)

var attackErrText = i18n.New("だめ \x1b[31m赤\x07 ‮逆\nnext", "bad \x1b]0;t\x07 ‮ rev\nnext")

func attackErr() error { return i18n.Errorf(attackErrText) }

// toolError never lets a control or direction character out, for a plain error, an
// InputError (Field and Message) and a pair-made error, and it follows the language.
func TestAttackToolErrorSafeAndLang(t *testing.T) {
	t.Parallel()
	hostile := "x\x1b[2J\x07‮⁦y"
	cases := map[string]error{
		"plain":     errors.New(hostile),
		"input":     &app.InputError{Field: hostile, Err: errors.New(hostile)},
		"i18n":      attackErr(),
		"joined":    errors.Join(errors.New(hostile), errors.New("b")),
		"inputI18n": &app.InputError{Field: "f\x1b[0m", Err: attackErr()},
	}
	for name, err := range cases {
		for _, l := range []i18n.Lang{i18n.Ja, i18n.En} {
			got := toolError(l, err).Error()
			if !termsafe.Safe(got) {
				t.Errorf("%s/%v: %q is not safe", name, l, got)
			}
		}
	}
	ja := toolError(i18n.Ja, attackErr()).Error()
	en := toolError(i18n.En, attackErr()).Error()
	if !strings.Contains(ja, "だめ") || strings.Contains(ja, "bad") {
		t.Errorf("ja = %q", ja)
	}
	if !strings.Contains(en, "bad") || strings.Contains(en, "だめ") {
		t.Errorf("en = %q", en)
	}
	in := toolError(i18n.En, &app.InputError{Field: "f", Err: attackErr()}).Error()
	if !strings.HasPrefix(in, "f: ") || !strings.Contains(in, "bad") {
		t.Errorf("input = %q", in)
	}
}

// wrappedSafe cleans the message and keeps errors.Is.
func TestAttackWrappedSafe(t *testing.T) {
	t.Parallel()
	base := errors.New("a\x1b[31m‮b")
	w := wrappedSafe{base}
	if !termsafe.Safe(w.Error()) {
		t.Errorf("%q", w.Error())
	}
	if !errors.Is(w, base) {
		t.Error("lost the wrapped error")
	}
}
