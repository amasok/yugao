package github

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// CommitExists believes only an object that is a Commit with the very oid asked: GitHub's
// other answers (a tag, a tree, another oid, a null repository, garbage) never say yes.
func TestCommitExistsAttackAnswers(t *testing.T) {
	oid := strings.Repeat("a", 40)
	other := strings.Repeat("b", 40)
	for _, tc := range []struct {
		name string
		body string
		want bool
		err  bool
	}{
		{"commit", `{"data":{"rateLimit":{"remaining":9,"resetAt":"2031-05-05T12:00:00Z","cost":1},"repository":{"object":{"__typename":"Commit","oid":"` + oid + `"}}}}`, true, false},
		{"null object", `{"data":{"rateLimit":{"remaining":9,"resetAt":"2031-05-05T12:00:00Z","cost":1},"repository":{"object":null}}}`, false, false},
		{"tag", `{"data":{"rateLimit":{"remaining":9,"resetAt":"2031-05-05T12:00:00Z","cost":1},"repository":{"object":{"__typename":"Tag"}}}}`, false, false},
		{"tree with the oid", `{"data":{"rateLimit":{"remaining":9,"resetAt":"2031-05-05T12:00:00Z","cost":1},"repository":{"object":{"__typename":"Tree","oid":"` + oid + `"}}}}`, false, false},
		{"another commit", `{"data":{"rateLimit":{"remaining":9,"resetAt":"2031-05-05T12:00:00Z","cost":1},"repository":{"object":{"__typename":"Commit","oid":"` + other + `"}}}}`, false, false},
		{"upper-case oid", `{"data":{"rateLimit":{"remaining":9,"resetAt":"2031-05-05T12:00:00Z","cost":1},"repository":{"object":{"__typename":"Commit","oid":"` + strings.ToUpper(oid) + `"}}}}`, false, false},
		{"null repository", `{"data":{"rateLimit":{"remaining":9,"resetAt":"2031-05-05T12:00:00Z","cost":1},"repository":null}}`, false, true},
		{"not NOT_FOUND error", `{"data":{"repository":null},"errors":[{"type":"FORBIDDEN","message":"no"}]}`, false, true},
		{"repository is a string", `{"data":{"repository":"x"}}`, false, true},
		{"empty data", `{"data":{}}`, false, true},
		{"not json", `<html>`, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(tc.body))
			}))
			defer srv.Close()
			c := newClient(t, srv.URL, srv.Client())
			got, err := c.CommitExists(context.Background(), "octo", "hello", oid)
			if got != tc.want || (err != nil) != tc.err {
				t.Errorf("CommitExists = %v, %v; want %v, err=%v", got, err, tc.want, tc.err)
			}
		})
	}
}

// 5xx, 429 and a cut connection are errors, never "GitHub has not the commit".
func TestCommitExistsAttackHTTPFailures(t *testing.T) {
	oid := strings.Repeat("a", 40)
	for _, status := range []int{http.StatusBadGateway, http.StatusTooManyRequests, http.StatusUnauthorized, http.StatusForbidden} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(status)
		}))
		c := newClient(t, srv.URL, srv.Client())
		if ok, err := c.CommitExists(context.Background(), "octo", "hello", oid); ok || err == nil {
			t.Errorf("status %d: CommitExists = %v, %v", status, ok, err)
		}
		srv.Close()
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		panic(http.ErrAbortHandler)
	}))
	defer srv.Close()
	c := newClient(t, srv.URL, srv.Client())
	if ok, err := c.CommitExists(context.Background(), "octo", "hello", oid); ok || err == nil {
		t.Errorf("cut: CommitExists = %v, %v", ok, err)
	}
}
