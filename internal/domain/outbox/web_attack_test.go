package outbox

import (
	"bytes"
	"testing"

	"github.com/amasok/yugao/internal/domain/actor"
)

// The writer is part of what an approval's signature covers, in every kind of approval
// and for every operation: an operation flipped between user:tui and user:web (by hand in
// the store) never verifies.
func TestSignedMessageCarriesTheWriterInEveryKind(t *testing.T) {
	build := map[string]func(by actor.Actor) ([]Op, error){
		"publish": func(by actor.Actor) ([]Op, error) { return NewApproval(approval(by)) },
		"respond": func(by actor.Actor) ([]Op, error) {
			a := respondApproval(reply("op_r", "th_1", token, "b"))
			a.By = by
			return NewRespondApproval(a)
		},
		"merge": func(by actor.Actor) ([]Op, error) {
			return NewMergeApproval(MergeApproval{ChangeID: "chg_1", ApprovalID: "apv_1", ID: "op_1", By: by, At: now,
				Viewer: Viewer{ID: "U_me", Login: "me"}, Merge: MergePayload{Owner: "o", Name: "n", Number: 1, PRNodeID: "PR_1",
					Method: MethodMerge, HeadOID: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"}})
		},
		"review": func(by actor.Actor) ([]Op, error) {
			a := reviewApproval("submit", "COMMENT", 1, true)
			a.By = by
			return NewReviewApproval(a)
		},
	}
	for name, f := range build {
		w, err := f(actor.UserWeb)
		if err != nil {
			t.Fatalf("%s as web: %v", name, err)
		}
		u, err := f(actor.UserTUI)
		if err != nil {
			t.Fatalf("%s as tui: %v", name, err)
		}
		if len(w) != len(u) || len(w) == 0 {
			t.Fatalf("%s: %d vs %d ops", name, len(w), len(u))
		}
		for i := range w {
			if w[i].ApprovedBy != actor.UserWeb || u[i].ApprovedBy != actor.UserTUI {
				t.Errorf("%s[%d]: writers %q %q", name, i, w[i].ApprovedBy, u[i].ApprovedBy)
			}
			if bytes.Equal(SignedMessage(w[i]), SignedMessage(u[i])) {
				t.Errorf("%s[%d] (%s): the signed message ignores the writer", name, i, w[i].Kind)
			}
		}
	}
}
