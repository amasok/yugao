package app

import (
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/domain/review"
)

// boardTx is a ReadTx with the repository's names and no snapshot (#130).
type boardTx struct{ ReadTx }

func (boardTx) RepoMeta() (review.RepoMeta, bool, error) {
	return review.RepoMeta{Owner: "o", Name: "n"}, true, nil
}

func (boardTx) PRSnapshot(review.ChangeID) (review.PRSnapshot, bool, error) {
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
	t.Parallel()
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
	t.Parallel()
	_, q := New(nil, nil, nil, fakeLinks{any: true})
	b, err := q.ghBoard(boardTx{}, &changeView{change: signedChange()})
	if err != nil {
		t.Fatal(err)
	}
	if b == nil || b.LinkUnverified {
		t.Errorf("board = %+v, want the link verified", b)
	}
}

// NoLinkKey checks out no link and says ErrNoKey, so the sync tells "no key" apart.
func TestNoLinkKey(t *testing.T) {
	t.Parallel()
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

// The dependencies the safety rests on are required: a nil one stops at once, instead of
// a check being skipped later (#130).
func TestSafetyDependenciesAreRequired(t *testing.T) {
	t.Parallel()
	cases := map[string]func(){
		"New without a link verifier":     func() { New(nil, nil, nil, nil) },
		"NewSync without a link verifier": func() { NewSync(nil, nil, nil, nil, nil) },
		"WithSigner without a signer":     func() { NewSync(nil, nil, nil, nil, NoLinkKey{}).WithSigner(nil) },
		"WithTheirs without a signer": func() {
			NewSync(nil, nil, nil, nil, NoLinkKey{}).WithTheirs(nil, nil, nil, &fakeLock{})
		},
		"WithTheirs without a lock": func() {
			NewSync(nil, nil, nil, nil, NoLinkKey{}).WithTheirs(nil, nil, fakeLinks{}, nil)
		},
		"WithPRRefs without a lock": func() {
			r, _ := New(nil, nil, nil, NoLinkKey{})
			r.WithPRRefs(nil, nil)
		},
		"NewPublish without a lock":     func() { NewPublish(nil, nil, nil, nil, nil, nil, &fakeSigner{}) },
		"NewPublish without a signer":   func() { NewPublish(nil, nil, nil, nil, nil, &fakeLock{}, nil) },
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

// A nil pointer in the interface is not given either (#128): before, mustHave let it
// through and the check failed only when it was reached.
func TestSafetyDependenciesTypedNilAreRequired(t *testing.T) {
	t.Parallel()
	var (
		links  *fakeLinks
		lock   *fakeLock
		signer *fakeSigner
	)
	cases := map[string]func(){
		"New with a nil verifier":     func() { New(nil, nil, nil, links) },
		"NewSync with a nil verifier": func() { NewSync(nil, nil, nil, nil, links) },
		"WithSigner with a nil signer": func() {
			NewSync(nil, nil, nil, nil, NoLinkKey{}).WithSigner(links)
		},
		"WithTheirs with a nil signer": func() {
			NewSync(nil, nil, nil, nil, NoLinkKey{}).WithTheirs(nil, nil, links, &fakeLock{})
		},
		"WithTheirs with a nil lock": func() {
			NewSync(nil, nil, nil, nil, NoLinkKey{}).WithTheirs(nil, nil, fakeLinks{}, lock)
		},
		"WithPRRefs with a nil lock": func() {
			r, _ := New(nil, nil, nil, NoLinkKey{})
			r.WithPRRefs(nil, lock)
		},
		"NewPublish with a nil lock":     func() { NewPublish(nil, nil, nil, nil, nil, lock, &fakeSigner{}) },
		"NewPublish with a nil signer":   func() { NewPublish(nil, nil, nil, nil, nil, &fakeLock{}, signer) },
		"NewFastForward with a nil lock": func() { NewFastForward(nil, nil, nil, nil, nil, nil, lock, "") },
		"a nil func":                     func() { mustHave("F", "the hook", (func())(nil)) },
	}
	for name, f := range cases {
		t.Run(name, func(t *testing.T) {
			defer func() {
				r := recover()
				if s, _ := r.(string); !strings.Contains(s, "is a nil") {
					t.Errorf("panic %v, want a nil one named", r)
				}
			}()
			f()
		})
	}
	// A value that is not a pointer, and a pointer that is not nil, are given.
	mustHave("F", "the verifier", fakeLinks{})
	mustHave("F", "the lock", &fakeLock{})
}
