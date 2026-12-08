package ghsync

import (
	"context"
	"sync"
	"testing"

	"github.com/amasok/yugao/internal/github"
	"github.com/amasok/yugao/internal/testsupport/fakegithub"
)

// #43 の 1: after the account is switched and gh fails, the old account's client is not
// kept to write as.
func TestViewerAttackFailedAskDoesNotKeepTheOldClient(t *testing.T) {
	a := fakegithub.New(t)
	a.Answer("Viewer", `{"viewer":{"id":"U_me","login":"me"}}`)
	calls := 0
	s := New(nil, WithClient(func(context.Context) (*github.Client, error) {
		calls++
		if calls > 1 {
			return nil, github.ErrGHNotFound
		}
		return github.New("gho_test", github.WithEndpoint(a.URL+"/graphql"), github.WithHTTPClient(a.Client()))
	}))
	if _, err := s.Viewer(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Viewer(ctx); err == nil {
		t.Fatal("the second check passed though gh failed")
	}
	if _, err := s.RepositoryID(ctx, "octo", "hello"); err == nil {
		t.Error("a write-side call went through the old account's client")
	}
}

// Many checks at once: no race, each gets an answer.
func TestViewerAttackConcurrent(t *testing.T) {
	a := fakegithub.New(t)
	a.Answer("Viewer", `{"viewer":{"id":"U_me","login":"me"}}`)
	s := New(nil, WithClient(func(context.Context) (*github.Client, error) {
		return github.New("gho_test", github.WithEndpoint(a.URL+"/graphql"), github.WithHTTPClient(a.Client()))
	}))
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if v, err := s.Viewer(ctx); err != nil || v.Login != "me" {
				t.Errorf("viewer = %+v %v", v, err)
			}
		}()
	}
	wg.Wait()
}
