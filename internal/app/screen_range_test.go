package app

import (
	"context"
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	crand "crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/webauthn"
)

// Where each kind of screen can be approved, and with what permission
// (openspec/changes/archive/2026-12-25-approval-flow design.md 3 章の 2). The table is written by hand: it is not to
// be made of the code's own. Who may approve is writerTable's (writer_table_test.go).

// The ways a screen is approved.
const (
	inTUI        = "alone in the TUI"
	inGroupPlain = "in a group" // what the browser's approval of one shares (approveGroupPlain)
	inWeb        = "alone in the browser"
	inWebGroup   = "in a group in the browser"
	everyWay     = inTUI + ", " + inGroupPlain + ", " + inWeb + ", " + inWebGroup
	webTestScope = "octo/hello"
)

// screenRange is each kind of screen: the permission its approval needs, and the ways it
// goes through.
var screenRange = []struct {
	kind string
	op   actor.Op
	ways string
	open func(t *testing.T) rangeFix
}{
	{"publish_pr", "approve", everyWay, func(t *testing.T) rangeFix {
		f := newSendFix(t)
		pv := f.prepare(t)
		return rangeFix{f, f.sync, f.change, pv, func(ctx context.Context) error { _, err := approvePublish(f.publish, ctx, pubUser, pv); return err }}
	}},
	{"respond_pr", "approve_respond", everyWay, func(t *testing.T) rangeFix {
		f, pv := respondScreen(t)
		return rangeFix{f, f.sync, f.change, pv, func(ctx context.Context) error { _, err := f.publish.ApproveRespond(ctx, pubUser, pv); return err }}
	}},
	{"merge_pr", "approve_merge", everyWay, func(t *testing.T) rangeFix {
		f := mergeable(t)
		pv := f.prepareMerge(t)
		return rangeFix{f, f.sync, f.change, pv, func(ctx context.Context) error { _, err := f.publish.ApproveMerge(ctx, pubUser, pv); return err }}
	}},
	{"review_pr", "approve_review", everyWay, func(t *testing.T) rangeFix {
		w, pv := reviewScreen(t)
		return rangeFix{w.sendFix, w.sync, w.id, pv, func(ctx context.Context) error { _, err := w.publish.ApproveReview(ctx, pubUser, pv); return err }}
	}},
	{"edit_pr", "approve_edit", everyWay, func(t *testing.T) rangeFix {
		f := editable(t)
		f.propose(t, pubAgent, ptr("new title"), nil)
		pv := f.prepareEdit(t)
		return rangeFix{f, f.sync, f.change, pv, func(ctx context.Context) error { _, err := f.publish.ApproveEdit(ctx, pubUser, pv); return err }}
	}},
	{"link_pr", "approve_link", everyWay, func(t *testing.T) rangeFix {
		f := linkable(t)
		pv := f.prepareLink(t)
		return rangeFix{f.sendFix, f.sync, f.change, pv, func(ctx context.Context) error { _, err := f.sync.ApproveLink(ctx, pubUser, pv); return err }}
	}},
}

// rangeFix is one screen that goes through: its change, and its own approval in the TUI.
type rangeFix struct {
	f      *sendFix
	sync   *Sync
	change string
	pv     readmodel.Screen
	alone  func(ctx context.Context) error
}

func TestScreenRange(t *testing.T) {
	t.Parallel()
	for _, tc := range screenRange {
		t.Run(tc.kind, func(t *testing.T) {
			t.Parallel()
			ctx := context.Background()
			r := tc.open(t)
			p := r.f.publish
			if op, err := opOf(r.pv, approvedIn{}); op != tc.op || err != nil {
				t.Errorf("needs %q, %v, want %q", op, err, tc.op)
			}
			st := &trialStore{Store: testStore{r.f.st}, change: review.ChangeID(r.change)}
			p.store, r.sync.store = st, st
			item, err := p.ApprovalDigests(ctx, actor.UserWeb, r.pv)
			if err != nil || item.Kind != tc.kind || item.Change != r.change {
				t.Fatalf("the browser's challenge is of %+v, %v", item, err)
			}
			key := newSoftKey(t)
			try := func(way string, approve func() error) {
				t.Helper()
				err, want := approve(), strings.Contains(tc.ways, way)
				if went := errors.Is(err, errTrial); went != want {
					t.Errorf("%s: went through %v (%v), want %v", way, went, err, want)
				}
			}
			try(inTUI, func() error { return r.alone(ctx) })
			try(inWeb, func() error { _, err := p.ApproveVerified(ctx, actor.UserWeb, r.pv, key.proof(t, item)); return err })

			out, err := r.f.review.WithGroups(r.f.groups()).GroupApprovals(ctx, pubAgent,
				GroupInput{Items: []review.GroupItemIn{{Change: r.change, Kind: tc.kind}}, Reason: "why"})
			if err != nil {
				t.Fatal(err)
			}
			// (WithGroups' store is its own: the group is written.)
			try(inGroupPlain, func() error {
				_, err := p.approveGroupPlain(ctx, pubUser, out.GroupID, 0, []readmodel.Screen{r.pv})
				return err
			})
			try(inWebGroup, func() error {
				_, err := p.ApproveVerifiedGroup(ctx, actor.UserWeb, out.GroupID, 0, []readmodel.Screen{r.pv}, key.proof(t, item))
				return err
			})
			// While it waits in the group it is not approved alone, but for a merge, which the
			// TUI's list of what to send has no row of; the browser refuses that one too.
			want := review.ErrInGroup
			if tc.kind == readmodel.ScreenMerge {
				want = errTrial
			}
			if err := r.alone(ctx); !errors.Is(err, want) {
				t.Errorf("alone while in a group: %v", err)
			}
			if _, err := p.ApproveVerified(ctx, actor.UserWeb, r.pv, key.proof(t, item)); !errors.Is(err, review.ErrInGroup) {
				t.Errorf("alone in the browser while in a group: %v", err)
			}
			// The passkey's check of another kind of screen approves nothing.
			other := item
			other.Kind = readmodel.ScreenMerge
			if tc.kind == other.Kind {
				other.Kind = readmodel.ScreenEdit
			}
			if _, err := p.ApproveVerified(ctx, actor.UserWeb, r.pv, key.proof(t, other)); !errors.Is(err, ErrNotInChallenge) {
				t.Errorf("with the proof of another kind: %v", err)
			}
		})
	}
}

// A screen that does not open has no values to approve: nil, not a screen of zero values.
func TestScreenNotMadeIsNil(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	open, published := newSendFix(t), mergeable(t)
	for kind, f := range map[string]*sendFix{
		readmodel.ScreenPublish: published,
		readmodel.ScreenRespond: open,
		readmodel.ScreenMerge:   open,
		readmodel.ScreenReview:  open,
		readmodel.ScreenEdit:    open,
		readmodel.ScreenLink:    open,
	} {
		in, err := f.publish.WebScreenAgain(ctx, actor.UserWeb, f.change, kind, WebPicks{})
		if err != nil || in.Screen.Opens || in.Preview != nil || in.Base != nil {
			t.Errorf("%s: opens %v with %#v of %#v, %v", kind, in.Screen.Opens, in.Preview, in.Base, err)
		}
	}
}

// What is of no screen's type is not even passed (it does not compile).
func TestScreenRangeOtherTypes(t *testing.T) {
	t.Parallel()
	for name, v := range map[string]any{
		"the input of an approval":  ApproveInput{},
		"the fast-forward's screen": readmodel.FFPreview{},
		"a kind's name":             readmodel.ScreenPublish,
	} {
		if _, ok := v.(readmodel.Screen); ok {
			t.Errorf("%s is a screen", name)
		}
	}
}

// What is not one of the six screens is refused as such, before anything else is looked at.
func TestScreenRangeRefusesOthers(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	p := newPubFix(t).publish
	proof := newSoftKey(t).proof(t, ChallengeItem{Change: "chg_1", Kind: readmodel.ScreenPublish, Fingerprint: strings.Repeat("a", 64)})
	for name, pv := range map[string]readmodel.Screen{
		"nil":                        nil,
		"a pointer to a screen":      &readmodel.PublishPreview{},
		"a pointer to respond_pr's":  &readmodel.RespondPreview{},
		"a pointer to merge_pr's":    &readmodel.MergePreview{},
		"a pointer to review_pr's":   &readmodel.ReviewPreview{},
		"a pointer to edit_pr's":     &readmodel.EditPreview{},
		"a pointer to link_pr's":     &readmodel.LinkPreview{},
		"a nil pointer to a screen":  (*readmodel.LinkPreview)(nil),
		"a type that holds a screen": struct{ readmodel.MergePreview }{},
	} {
		want := i18n.Errorf(tBadScreen, pv).Error()
		for way, approve := range map[string]func() error{
			"ApprovalDigests": func() error { _, err := p.ApprovalDigests(ctx, actor.UserWeb, pv); return err },
			"ApproveVerified": func() error { _, err := p.ApproveVerified(ctx, actor.UserWeb, pv, proof); return err },
			"ApproveAll": func() error {
				_, err := p.ApproveAll(ctx, pubUser, SendSelection{Screens: []readmodel.Screen{pv}, GroupID: "grp_1"})
				return err
			},
			"ApproveVerifiedGroup": func() error {
				_, err := p.ApproveVerifiedGroup(ctx, actor.UserWeb, "grp_1", 0, []readmodel.Screen{pv}, proof)
				return err
			},
		} {
			if err := approve(); err == nil || err.Error() != want {
				t.Errorf("%s of %s: %v, want %s", way, name, err, want)
			}
		}
	}
}

// softKey is a passkey in memory, which signs as a browser and an authenticator would.
type softKey struct {
	priv  *ecdsa.PrivateKey
	cred  webauthn.Credential
	count uint32
	web   *WebProver
}

func newSoftKey(t *testing.T) *softKey {
	t.Helper()
	priv, err := ecdsa.GenerateKey(elliptic.P256(), crand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	spki, err := x509.MarshalPKIXPublicKey(priv.Public())
	if err != nil {
		t.Fatal(err)
	}
	return &softKey{priv: priv, web: NewWebProver(anyCount{}, crand.Reader),
		cred: webauthn.Credential{ID: []byte("the key of the tests"), PublicKey: spki, Alg: webauthn.AlgES256}}
}

// anyCount are credentials that take every sign count.
type anyCount struct{ WebCredentials }

func (anyCount) RaiseSignCount([]byte, uint32) error { return nil }

// proof is the check of a challenge of items, all of webTestScope and all given to the page.
func (k *softKey) proof(t *testing.T, items ...ChallengeItem) *WebProof {
	t.Helper()
	return k.proofOf(t, WebSeen{webTestScope: items}, items...)
}

// proofOf is proof of a page that was given seen.
func (k *softKey) proofOf(t *testing.T, seen WebSeen, items ...ChallengeItem) *WebProof {
	t.Helper()
	in, err := k.web.NewChallengeInput(map[string][]ChallengeItem{webTestScope: items})
	if err != nil {
		t.Fatal(err)
	}
	ch, err := in.Challenge()
	if err != nil {
		t.Fatal(err)
	}
	k.count++
	const origin = "http://localhost:43123"
	client, err := json.Marshal(map[string]any{"type": "webauthn.get", "challenge": base64.RawURLEncoding.EncodeToString(ch),
		"origin": origin, "crossOrigin": false})
	if err != nil {
		t.Fatal(err)
	}
	rp, clientSum := sha256.Sum256([]byte("localhost")), sha256.Sum256(client)
	auth := binary.BigEndian.AppendUint32(append(rp[:], 0x05), k.count) // the user present and verified
	sum := sha256.Sum256(append(append([]byte{}, auth...), clientSum[:]...))
	sig, err := k.priv.Sign(crand.Reader, sum[:], crypto.SHA256)
	if err != nil {
		t.Fatal(err)
	}
	res, err := webauthn.VerifyAssertion(webauthn.Config{RPID: "localhost", Origin: origin}, []webauthn.Credential{k.cred},
		webauthn.AssertionInput{Challenge: ch, CredentialID: k.cred.ID, ClientDataJSON: client, AuthenticatorData: auth, Signature: sig})
	if err != nil {
		t.Fatal(err)
	}
	proof, err := k.web.NewWebProof(res, in, seen)
	if err != nil {
		t.Fatal(err)
	}
	return proof
}
