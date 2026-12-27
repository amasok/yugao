package github

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"testing"
)

// A 429 is GitHub saying wait, whether or not it said for how long: the create was not
// done, so it is not "refused" (which would end the operation as failed).
func TestAttackBare429IsNotRefused(t *testing.T) {
	c := serve(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		fmt.Fprint(w, `{"message":"slow down"}`)
	})
	_, err := c.CreatePullRequest(context.Background(), newPR())
	if DeliveryOf(err) != NotReached {
		t.Errorf("429 without Retry-After: err = %v (%v), want NotReached", err, DeliveryOf(err))
	}
}

// A 403 of a secondary rate limit without a time is a wait too; another 403 is a refusal.
func TestAttackSecondaryLimit403(t *testing.T) {
	for msg, want := range map[string]Delivery{
		"You have exceeded a secondary rate limit. Please wait a few minutes before you try again.": NotReached,
		"Resource not accessible by integration":                                                    Refused,
	} {
		c := serve(t, func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusForbidden)
			fmt.Fprintf(w, `{"message":%q}`, msg)
		})
		_, err := c.CreatePullRequest(context.Background(), newPR())
		if DeliveryOf(err) != want {
			t.Errorf("403 %q: err = %v (%v), want %v", msg, err, DeliveryOf(err), want)
		}
	}
}

// What a log keeps of an error has nothing GitHub or the system wrote.
func TestLogCause(t *testing.T) {
	for want, err := range map[string]interface{ LogCause() string }{
		"github: HTTP 502":             &APIError{Status: 502, Message: "secret"},
		"github: HTTP 200 NOT_FOUND":   &APIError{Status: 200, Message: "secret", Type: "NOT_FOUND"},
		"github: HTTP 200":             &APIError{Status: 200, Type: "a secret\nword"},
		"github: no answer":            &TransportError{Err: errors.New("proxy http://u:secret@h")},
		"github: gh auth token failed": &GHError{Message: "secret"},
	} {
		if got := err.LogCause(); got != want {
			t.Errorf("%q, want %q", got, want)
		}
	}
}

// A 408 (the server gave up waiting for the request) is no answer to what was asked.
func TestAttackRequestTimeout408(t *testing.T) {
	c := serve(t, func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusRequestTimeout) })
	_, err := c.CreatePullRequest(context.Background(), newPR())
	if DeliveryOf(err) == Refused {
		t.Errorf("408 is Refused: the same request would not necessarily be refused again (err %v)", err)
	}
}
