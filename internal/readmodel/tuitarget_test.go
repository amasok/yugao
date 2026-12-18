package readmodel

import (
	"strings"
	"testing"
)

// `yugao tui <where>` (external-tools design-tui.md 1.1): the forms read, and the wrong
// ones refused before the TUI opens.
func TestParseTUITarget(t *testing.T) {
	t.Parallel()
	ok := map[string]TUITarget{
		"":                        {},
		"add-limiter":             {Change: "add-limiter", Typed: "add-limiter"},
		"feat/x.y_z":              {Change: "feat/x.y_z", Typed: "feat/x.y_z"},
		"acme/api:add-limiter":    {Scope: "acme/api", Change: "add-limiter", Typed: "acme/api:add-limiter"},
		"acme/api#42":             {Scope: "acme/api", Number: 42, Typed: "acme/api#42"},
		"acme/api#2147483647":     {Scope: "acme/api", Number: 2147483647, Typed: "acme/api#2147483647"},
		"acme/a.b-c_d:chg_abc123": {Scope: "acme/a.b-c_d", Change: "chg_abc123", Typed: "acme/a.b-c_d:chg_abc123"},
	}
	for arg, want := range ok {
		got, err := ParseTUITarget(arg, false)
		if err != nil || got != want {
			t.Errorf("%q = %+v, %v; want %+v", arg, got, err, want)
		}
	}
	for _, arg := range badTargets {
		if got, err := ParseTUITarget(arg, false); err == nil {
			t.Errorf("%q accepted: %+v", arg, got)
		} else if strings.Contains(err.Error(), "\x1b") {
			t.Errorf("%q: the refusal shows an escape: %q", arg, err)
		}
	}
	if got, err := ParseTUITarget("", true); err != nil || !got.Approvals {
		t.Errorf("--approvals = %+v, %v", got, err)
	}
	if _, err := ParseTUITarget("add-limiter", true); err == nil {
		t.Error("--approvals with a place accepted")
	}
}

var badTargets = []string{"acme/api#4x", "acme/api#0", "acme/api#042", "acme/api#2147483648", "acme/api#-1", "acme/api#",
	"#42", "acme#42", "acme/api.git#1", "acme/..#1", "-acme/api#1", "acme/api:", ":x", "acme/api:a b",
	"acme/api:a:b", "a\x1b[31m", "-rf", "a\tb", "acme/api:" + strings.Repeat("x", 256), "a#b:c"}

// A place given to a running TUI (tui-open design.md 3.1): only the scoped forms, at most
// 300 bytes.
func TestParseRemoteTarget(t *testing.T) {
	t.Parallel()
	for _, s := range []string{"acme/api:add-limiter", "acme/api#42"} {
		if _, err := ParseRemoteTarget(s); err != nil {
			t.Errorf("%q: %v", s, err)
		}
	}
	// 300 bytes is taken, 301 not.
	scope := strings.Repeat("o", 39) + "/" + strings.Repeat("n", 100)
	at300 := scope + ":" + strings.Repeat("x", 300-len(scope)-1)
	if len(at300) != 300 {
		t.Fatalf("len %d", len(at300))
	}
	if _, err := ParseRemoteTarget(at300); err != nil {
		t.Errorf("300 bytes refused: %v", err)
	}
	if _, err := ParseTUITarget(at300+"x", false); err != nil {
		t.Errorf("301 bytes refused by yugao tui: %v", err)
	}
	bad := append([]string{"add-limiter", "", at300 + "x", "acme/api:" + strings.Repeat("x", 300)}, badTargets...)
	for _, s := range bad {
		if _, err := ParseRemoteTarget(s); err == nil {
			t.Errorf("%q accepted", s)
		} else if strings.Contains(err.Error(), "\x1b") {
			t.Errorf("%q: escape in %q", s, err)
		}
	}
}

func TestValidTUIName(t *testing.T) {
	t.Parallel()
	for _, s := range []string{"a", "prj-security", "A.b_c-1", strings.Repeat("x", 64)} {
		if !ValidTUIName(s) {
			t.Errorf("%q refused", s)
		}
	}
	for _, s := range []string{"", strings.Repeat("x", 65), "a b", "a/b", "a:b", "名前", "a\n", "a\x1b"} {
		if ValidTUIName(s) {
			t.Errorf("%q taken", s)
		}
	}
}
