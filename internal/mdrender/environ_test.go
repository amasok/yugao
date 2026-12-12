package mdrender

import (
	"context"
	"testing"
)

// The tests of this file change the process's environment (t.Setenv): they stay serial
// (archtest serialFiles), apart from render_test.go whose tests run in parallel (#149).

func TestRenderIgnoresEnvironment(t *testing.T) {
	body := "# h\n\n*e* `c`\n"
	before := New().Render(context.Background(), body, 60, Dark).Text
	t.Setenv("GLAMOUR_STYLE", "light")
	t.Setenv("NO_COLOR", "1")
	t.Setenv("COLORTERM", "")
	if after := New().Render(context.Background(), body, 60, Dark).Text; after != before {
		t.Error("output changed with the environment")
	}
	if light := New().Render(context.Background(), body, 60, Light).Text; light == before {
		t.Error("light theme equals dark")
	}
}
