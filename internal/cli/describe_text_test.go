package cli

import (
	"bytes"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// review describe's text without --json (openspec/changes/archive/2026-12-15-pr-edit design-ui.md 5 章): the
// proposal put and what is next, the fields it changes, nothing sent; taken away.
func TestWriteDescribed(t *testing.T) {
	ch := readmodel.ChangeSummary{ID: "chg_1", Repo: termsafe.VisibleText("acme/api\x1b[2J"), Title: termsafe.TextOf("題"),
		State: "published", Role: "mine"}
	for _, c := range []struct {
		edit *readmodel.PREditState
		want string
	}{
		{&readmodel.PREditState{SetBody: true}, tEditFieldBody.In(i18n.Ja)},
		{&readmodel.PREditState{SetTitle: true}, tEditFieldTitle.In(i18n.Ja)},
		{&readmodel.PREditState{SetTitle: true, SetBody: true}, tEditFieldBoth.In(i18n.Ja)},
	} {
		var b bytes.Buffer
		writeDescribed(&b, i18n.Ja, readmodel.DescribeResult{Change: ch, Edit: c.edit, NextAction: readmodel.EditNext()}, false)
		out := b.String()
		if !strings.Contains(out, c.want) || !strings.Contains(out, tEditPutNext.In(i18n.Ja)) || strings.ContainsRune(out, 0x1b) {
			t.Errorf("out = %q", out)
		}
	}
	// --stack: what is proposed, on what, and that nothing is sent; nothing of the base's
	// control characters.
	for c, want := range map[string]i18n.Text{"add": tStackPutAdd, "new": tStackPutNew, "none": tStackPutNone, "": tStackCleared} {
		var b bytes.Buffer
		p := &readmodel.ProposedStack{Choice: c, Base: termsafe.TextOf("feat/\x1b[2Jx")}
		text := want.F(i18n.En, p.Base) + "\n" + tStackPutNext.In(i18n.En) + "\n"
		if c == "" {
			p, text = nil, want.In(i18n.En)+"\n"
		}
		if writeStackProposed(&b, i18n.En, p); b.String() != text || strings.ContainsRune(b.String(), 0x1b) {
			t.Errorf("%q: %q", c, b.String())
		}
	}
	var b bytes.Buffer
	writeDescribed(&b, i18n.En, readmodel.DescribeResult{Change: ch}, true)
	if !strings.Contains(b.String(), tEditDiscarded.In(i18n.En)) {
		t.Errorf("discarded = %q", b.String())
	}
}
