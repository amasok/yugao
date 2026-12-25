package github

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/amasok/yugao/internal/testsupport/fakegithub"
)

// Hostile answers to the list of a pull request's artifacts (openspec/changes/archive/2026-12-25-pr-artifacts
// design.md 3.2・7 章).

const attackElement = `{"id":1,"number":1,"name":"a","type":"generic","body":"b",` +
	`"creator":{"login":"me","id":5},"updated_by_actor":null,"commit_oid":null,` +
	`"created_at":"2031-05-05T11:00:00Z","updated_at":"2031-05-05T11:00:00Z"}`

func TestParseArtifactsHostileElements(t *testing.T) {
	t.Parallel()
	with := func(old, new string) string {
		out := strings.Replace(attackElement, old, new, 1)
		if out == attackElement {
			t.Fatalf("no %q in the element", old)
		}
		return out
	}
	for name, e := range map[string]string{
		"id as a string":           with(`"id":1,`, `"id":"1",`),
		"id zero":                  with(`"id":1,`, `"id":0,`),
		"id negative":              with(`"id":1,`, `"id":-1,`),
		"id with a fraction":       with(`"id":1,`, `"id":1.0,`),
		"id over 2^53":             with(`"id":1,`, `"id":9007199254740993,`),
		"id of 40 digits":          with(`"id":1,`, `"id":1000000000000000000000000000000000000000,`),
		"number over the bound":    with(`"number":1,`, `"number":1000000001,`),
		"number that wraps int32":  with(`"number":1,`, `"number":4294967297,`),
		"key spelled in capitals":  with(`"id":1,`, `"ID":1,`),
		"name with a bidi control": with(`"name":"a"`, `"name":"a\u202egpj"`),
		"name with an escape":      with(`"name":"a"`, `"name":"a\u001b[2J"`),
		"name with a NUL":          with(`"name":"a"`, `"name":"a\u0000b"`),
		"name starting in a space": with(`"name":"a"`, `"name":" a"`),
		"name starting in a dot":   with(`"name":"a"`, `"name":".."`),
		"name too long":            with(`"name":"a"`, `"name":"`+strings.Repeat("a", 232)+`"`),
		"body null":                with(`"body":"b"`, `"body":null`),
		"body an object":           with(`"body":"b"`, `"body":{}`),
		"creator null":             with(`"creator":{"login":"me","id":5}`, `"creator":null`),
		"creator without an id":    with(`"creator":{"login":"me","id":5}`, `"creator":{"login":"me"}`),
		"updater an empty object":  with(`"updated_by_actor":null`, `"updated_by_actor":{}`),
		"updater a string":         with(`"updated_by_actor":null`, `"updated_by_actor":"me"`),
		"commit of capitals":       with(`"commit_oid":null`, `"commit_oid":"`+strings.Repeat("AB", 20)+`"`),
		"commit a ref":             with(`"commit_oid":null`, `"commit_oid":"HEAD"`),
		"date without a zone":      with(`"created_at":"2031-05-05T11:00:00Z"`, `"created_at":"2031-05-05T11:00:00"`),
		"element an array":         `[1]`,
		"element null":             `null`,
	} {
		got, err := parseArtifacts([]byte("[" + e + "]"))
		if err != nil || len(got.Items) != 0 || got.Skipped != 1 || got.Count != 1 {
			t.Errorf("%s: %+v, %v", name, got, err)
		}
	}
	got, err := parseArtifacts([]byte("[" + with(`"login":"me"`, `"login":"a\u001b]0;x\u0007\n● you"`) + "]"))
	if err != nil || len(got.Items) != 1 || got.Items[0].Creator != "ghost" || got.Items[0].CreatorID != 5 {
		t.Errorf("a hostile login: %+v, %v", got, err)
	}
}

func TestParseArtifactsHostileLists(t *testing.T) {
	t.Parallel()
	deep := `[{"x":` + strings.Repeat("[", 100000) + strings.Repeat("]", 100000) + `}]`
	for name, raw := range map[string]string{
		"a key twice deep in an unknown field": `[` + strings.TrimSuffix(attackElement, "}") + `,"x":{"y":[{"k":1,"k":2}]}}]`,
		"a key twice by an escape":             `[{"id":1,"\u0069d":2}]`,
		"very deep":                            deep,
		"one past the depth bound":             `[{"x":` + strings.Repeat("[", maxJSONDepth-1) + strings.Repeat("]", maxJSONDepth-1) + `}]`,
		"a huge number":                        `[{"x":1e999999}]`,
		"cut short":                            `[` + attackElement,
		"two values":                           `[] []`,
		"a byte order mark":                    "\ufeff[]",
		"null":                                 `null`,
		"empty":                                ``,
	} {
		if got, err := parseArtifacts([]byte(raw)); !errors.Is(err, ErrArtifactsChanged) || len(got.Items) != 0 {
			t.Errorf("%s: %+v, %v", name, got, err)
		}
	}
}

// A next page named on another host is only a "there is more": the next request goes to the
// client's own base, and the token nowhere else. A body over the bound is not read, whatever
// the status.
func TestListArtifactsHostileServer(t *testing.T) {
	t.Parallel()
	var elsewhere atomic.Int32
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		elsewhere.Add(1)
	}))
	t.Cleanup(other.Close)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Query().Get("page") {
		case "3":
			w.WriteHeader(http.StatusInternalServerError)
			w.Write([]byte(strings.Repeat("x", MaxResponse+1)))
		default:
			w.Header().Set("Link", "<"+other.URL+`/steal?page=2>; rel="next"`)
			w.Write([]byte(`[]`))
		}
	}))
	t.Cleanup(srv.Close)
	c := newClient(t, srv.URL+"/graphql", srv.Client())
	for page := 1; page <= 2; page++ {
		got, err := c.ListArtifacts(context.Background(), "octo", "hello", 1, 50, page)
		if err != nil || !got.Next {
			t.Errorf("page %d: %+v, %v", page, got, err)
		}
	}
	if _, err := c.ListArtifacts(context.Background(), "octo", "hello", 1, 50, 3); !errors.Is(err, ErrTooLarge) {
		t.Errorf("a huge error answer: %v", err)
	}
	if elsewhere.Load() != 0 {
		t.Errorf("the other host was asked %d times", elsewhere.Load())
	}
}

// An owner or a name that would change the path asks nothing.
func TestListArtifactsPathTraversal(t *testing.T) {
	t.Parallel()
	f := fakegithub.New(t)
	c := newClient(t, f.URL+"/graphql", f.Client())
	for _, p := range [][2]string{
		{"..", "hello"}, {"octo", ".."}, {"octo", "."}, {"octo/x", "hello"}, {"octo", "a/../b"},
		{"octo", "%2e%2e"}, {"octo", "hello?x=1"}, {"octo", "hello#"}, {"octo", "a\r\nb"}, {"app[bot]", "hello"},
	} {
		if _, err := c.ListArtifacts(context.Background(), p[0], p[1], 1, 50, 1); err == nil {
			t.Errorf("%q: asked", p)
		}
	}
	if n := len(f.Requests()); n != 0 {
		t.Errorf("%d requests", n)
	}
}
