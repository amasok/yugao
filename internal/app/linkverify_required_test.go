package app

import (
	"context"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/domain/review"
)

// boardTx is a ReadTx with the repository's names and no snapshot (#130).
type boardTx struct{ ReadTx }

func (boardTx) RepoMeta() (review.RepoMeta, bool, error) {
	return review.RepoMeta{Owner: "o", Name: "n"}, true, nil
}

func (boardTx) PRSnapshot(string) (review.PRSnapshot, bool, error) {
	return review.PRSnapshot{}, false, nil
}

// signedChange is a change linked to a pull request, its link carrying a signature.
func signedChange() review.Change {
	return review.Change{ID: "c1", PRNumber: 7, PRNodeID: "PR_1", HeadBranch: "topic", BaseBranch: "main",
		PRLinkSig: strings.Repeat("ab", 32)}
}

// With no key, a signed link is not taken as checked: the query shows it unverified,
// like the sync does (#130: before, a query without a verifier took any signature).
func TestQueryBoardSignedLinkWithNoKeyIsUnverified(t *testing.T) {
	_, q := New(nil, nil, nil, NoLinkKey{})
	b, err := q.ghBoard(boardTx{}, &changeView{change: signedChange()})
	if err != nil {
		t.Fatal(err)
	}
	if b == nil || !b.LinkUnverified {
		t.Errorf("board = %+v, want the link unverified", b)
	}
}

// A verifier that checks the signature out makes the link verified (the other side).
func TestQueryBoardSignedLinkCheckedIsVerified(t *testing.T) {
	_, q := New(nil, nil, nil, okLinks{})
	b, err := q.ghBoard(boardTx{}, &changeView{change: signedChange()})
	if err != nil {
		t.Fatal(err)
	}
	if b == nil || b.LinkUnverified {
		t.Errorf("board = %+v, want the link verified", b)
	}
}

type okLinks struct{}

func (okLinks) VerifyLink([]byte, string) (bool, error) { return true, nil }

// NoLinkKey checks out no link and says ErrNoKey, so the sync tells "no key" apart.
func TestNoLinkKey(t *testing.T) {
	ok, err := NoLinkKey{}.VerifyLink([]byte("m"), "sig")
	if ok || err != ErrNoKey {
		t.Errorf("VerifyLink = %v, %v", ok, err)
	}
	s := NewSync(nil, nil, nil, nil, NoLinkKey{})
	if !s.noKey() {
		t.Error("noKey = false with NoLinkKey")
	}
	if s.linkOK(signedChange(), review.RepoMeta{Owner: "o", Name: "n"}) {
		t.Error("a signed link checked out with no key")
	}
}

type nopLock struct{}

func (nopLock) LockSend(context.Context) (func(), error) { return func() {}, nil }

type nopSigner struct{}

func (nopSigner) Sign([]byte) (string, error)         { return "", nil }
func (nopSigner) Verify([]byte, string) (bool, error) { return false, nil }
func (nopSigner) Revoke(string) error                 { return nil }
func (nopSigner) Revoked(string) (bool, error)        { return false, nil }

type nopTheirsSigner struct{}

func (nopTheirsSigner) SignTheirs([]byte) (string, error) { return "", nil }

// The dependencies the safety rests on are required: a nil one stops at once, instead of
// a check being skipped later (#130).
func TestSafetyDependenciesAreRequired(t *testing.T) {
	cases := map[string]func(){
		"New without a link verifier":     func() { New(nil, nil, nil, nil) },
		"NewSync without a link verifier": func() { NewSync(nil, nil, nil, nil, nil) },
		"WithSigner without a signer":     func() { NewSync(nil, nil, nil, nil, NoLinkKey{}).WithSigner(nil) },
		"WithTheirs without a signer": func() {
			NewSync(nil, nil, nil, nil, NoLinkKey{}).WithTheirs(nil, nil, nil, nopLock{})
		},
		"WithTheirs without a lock": func() {
			NewSync(nil, nil, nil, nil, NoLinkKey{}).WithTheirs(nil, nil, nopTheirsSigner{}, nil)
		},
		"WithPRRefs without a lock": func() {
			r, _ := New(nil, nil, nil, NoLinkKey{})
			r.WithPRRefs(nil, nil)
		},
		"NewPublish without a lock":     func() { NewPublish(nil, nil, nil, nil, nil, nopSigner{}) },
		"NewPublish without a signer":   func() { NewPublish(nil, nil, nil, nil, nopLock{}, nil) },
		"NewFastForward without a lock": func() { NewFastForward(nil, nil, nil, nil, nil, nil, nil, "") },
	}
	for name, f := range cases {
		t.Run(name, func(t *testing.T) {
			defer func() {
				if recover() == nil {
					t.Error("no panic")
				}
			}()
			f()
		})
	}
}
