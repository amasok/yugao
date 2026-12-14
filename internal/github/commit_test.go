package github

import (
	"context"
	"errors"
	"strings"
	"testing"
)

// CommitExists says whether GitHub has the commit; a repository it does not resolve is
// refused, and values not of their form are not sent.
func TestCommitExists(t *testing.T) {
	_, p, c := fakePulls(t)
	ctx := context.Background()
	has := strings.Repeat("a", 40)
	p.Commits(func(oid string) bool { return oid == has })
	if ok, err := c.CommitExists(ctx, "octo", "hello", has); err != nil || !ok {
		t.Errorf("CommitExists(has) = %v, %v", ok, err)
	}
	if ok, err := c.CommitExists(ctx, "octo", "hello", strings.Repeat("b", 40)); err != nil || ok {
		t.Errorf("CommitExists(not) = %v, %v", ok, err)
	}
	_, err := c.CommitExists(ctx, "octo", "nope", has)
	var ae *APIError
	if !errors.As(err, &ae) || ae.Type != "NOT_FOUND" || DeliveryOf(err) != Refused {
		t.Errorf("err = %v", err)
	}
	for _, oid := range []string{"", "abc", strings.Repeat("g", 40), has + "\n"} {
		if _, err := c.CommitExists(ctx, "octo", "hello", oid); !errors.Is(err, ErrInvalid) {
			t.Errorf("CommitExists(%q) = %v", oid, err)
		}
	}
	if _, err := c.CommitExists(ctx, "octo", "a b", has); !errors.Is(err, ErrInvalid) {
		t.Errorf("err = %v", err)
	}
}
