package readmodel

import (
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/termsafe"
)

// A rewrite's diff the browser is sent says when it was cut: lines left out, or a line
// cut (the browser does not approve what it cannot show whole).
func TestEditLinesSayWhenCut(t *testing.T) {
	t.Parallel()
	line := EditLine{Op: "+", Text: termsafe.TextOf("x")}
	if got, cut := editLines([]EditLine{line, line}); cut || len(got) != 2 {
		t.Errorf("short diff: %d lines, cut %v", len(got), cut)
	}
	many := make([]EditLine, maxWebEditLines+1)
	for i := range many {
		many[i] = line
	}
	if got, cut := editLines(many); !cut || len(got) != maxWebEditLines {
		t.Errorf("long diff: %d lines, cut %v", len(got), cut)
	}
	if _, cut := editLines(many[:maxWebEditLines]); cut {
		t.Error("a diff of the bound was cut")
	}
	long := EditLine{Op: "-", Text: termsafe.TextOf(strings.Repeat("y", MaxApprovalBody+1))}
	if got, cut := editLines([]EditLine{long}); !cut || len(got[0].Text) > MaxApprovalBody+len(ellipsis) {
		t.Errorf("long line: cut %v, %d bytes", cut, len(got[0].Text))
	}
	if got, _ := editLines([]EditLine{{Op: "!", Text: termsafe.TextOf("z")}}); got[0].Op != "?" {
		t.Errorf("unknown op = %q", got[0].Op)
	}
}
