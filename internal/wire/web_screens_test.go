package wire

import (
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/readmodel"
)

// A held approval whose signature does not check is approved again in the TUI only
// (openspec/changes/archive/2026-12-07-web-approval design.md 6.2): WebScreens checks the signature as the
// send does, not the held message's words (an older store holds older words).
func TestWebScreensSignatureHeld(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		sql  string
		want bool
	}{
		{"older words", `UPDATE outbox SET signature = '` + strings.Repeat("0", 64) + `', state = 'held',
			result = json_object('message', '承認の署名が合いません (この PC の TUI で承認されたものではありません)。確認の画面で承認し直してください')`, true},
		{"no words", `UPDATE outbox SET signature = '', state = 'held'`, true},
		{"signed, held for another reason", `UPDATE outbox SET state = 'held', result = json_object('message', 'GitHub に届きません')`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newPubFixture(t)
			f.approve(t)
			if _, err := f.rawDB(t).ExecContext(ctx, tc.sql); err != nil {
				t.Fatal(err)
			}
			set, err := f.s.Publish.WebScreens(ctx, web)
			if err != nil {
				t.Fatal(err)
			}
			found := false
			for _, s := range set.Screens {
				if s.Change != f.change || s.Kind != readmodel.ScreenPublish {
					continue
				}
				found = true
				if s.SignatureHeld != tc.want {
					t.Errorf("signature held = %v, want %v (%+v)", s.SignatureHeld, tc.want, s.Screen)
				}
				if s.LastApproval == "" {
					t.Error("no latest approval")
				}
			}
			if !found {
				t.Fatalf("no screen in %+v", set)
			}
		})
	}
}
