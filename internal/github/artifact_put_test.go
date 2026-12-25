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

var putOID = strings.Repeat("ab", 20)

func newArt(name string) NewArtifact {
	return NewArtifact{Owner: "octo", Repo: "hello", Number: 1, Name: name, Type: "generic", Body: "# ok\n<b>&", CommitOID: putOID}
}

// A put goes once, by its name in one segment of the path, with the type, the body and the
// commit; the answer says whether it was made or replaced.
func TestPutArtifact(t *testing.T) {
	t.Parallel()
	c, _, p := artifactsFake(t)
	got, err := c.PutArtifact(context.Background(), newArt("テスト 報告.v1"))
	if err != nil || !got.Created || got.Artifact.Number != 1 || got.Artifact.Name != "テスト 報告.v1" || got.Artifact.Body != "# ok\n<b>&" ||
		got.Artifact.CommitOID != putOID || got.Date.IsZero() {
		t.Fatalf("%+v, %v", got, err)
	}
	puts := p.ArtifactPuts()
	if len(puts) != 1 || puts[0].Name != "テスト 報告.v1" || !strings.HasSuffix(puts[0].Path, "/artifacts/%E3%83%86%E3%82%B9%E3%83%88%20%E5%A0%B1%E5%91%8A.v1") ||
		puts[0].Token != "Bearer "+secret || puts[0].Type != "generic" || puts[0].Body != "# ok\n<b>&" || puts[0].Commit != putOID {
		t.Errorf("%+v", puts)
	}
	again := newArt("テスト 報告.v1")
	again.Body = "two"
	got, err = c.PutArtifact(context.Background(), again)
	if err != nil || got.Created || got.Artifact.Number != 1 || len(p.Artifacts(1)) != 1 {
		t.Errorf("replacing: %+v, %v", got, err)
	}
}

// What is not of its form is refused before anything is sent.
func TestPutArtifactRefusesBadForms(t *testing.T) {
	t.Parallel()
	c, f, _ := artifactsFake(t)
	for name, change := range map[string]func(*NewArtifact){
		"digits":        func(a *NewArtifact) { a.Name = "12" },
		"a slash":       func(a *NewArtifact) { a.Name = "a/../../2" },
		"dots":          func(a *NewArtifact) { a.Name = ".." },
		"a query":       func(a *NewArtifact) { a.Name = "a?x=1" },
		"escaped":       func(a *NewArtifact) { a.Name = "a%2Fb" },
		"empty":         func(a *NewArtifact) { a.Name = "" },
		"an owner":      func(a *NewArtifact) { a.Owner = "octo/x" },
		"a repository":  func(a *NewArtifact) { a.Repo = ".." },
		"no number":     func(a *NewArtifact) { a.Number = 0 },
		"another type":  func(a *NewArtifact) { a.Type = "embedded_html" },
		"no body":       func(a *NewArtifact) { a.Body = "" },
		"no commit":     func(a *NewArtifact) { a.CommitOID = "" },
		"a short one":   func(a *NewArtifact) { a.CommitOID = "abc" },
		"a line's feed": func(a *NewArtifact) { a.Name = "a\nb" },
	} {
		a := newArt("report")
		change(&a)
		if _, err := c.PutArtifact(context.Background(), a); !errors.Is(err, ErrInvalid) || DeliveryOf(err) != Refused {
			t.Errorf("%s: %v", name, err)
		}
	}
	if n := len(f.Requests()); n != 0 {
		t.Errorf("%d requests sent", n)
	}
}

// What each end of a put says of whether GitHub did it.
func TestPutArtifactDelivery(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		fault fakegithub.ArtifactPutFault
		want  Delivery
	}{
		"404":           {fakegithub.ArtifactPutFault{Status: 404, Message: "Not Found"}, Refused},
		"409":           {fakegithub.ArtifactPutFault{Status: 409}, Refused},
		"422":           {fakegithub.ArtifactPutFault{Status: 422, Message: "no"}, Refused},
		"401":           {fakegithub.ArtifactPutFault{Status: 401}, Refused},
		"429":           {fakegithub.ArtifactPutFault{Status: 429, Header: map[string]string{"Retry-After": "60"}}, NotReached},
		"403 limit":     {fakegithub.ArtifactPutFault{Status: 403, Message: "You have exceeded a secondary rate limit"}, NotReached},
		"408":           {fakegithub.ArtifactPutFault{Status: 408}, Unknown},
		"500":           {fakegithub.ArtifactPutFault{Status: 500}, Unknown},
		"cut":           {fakegithub.ArtifactPutFault{Cut: true}, Unknown},
		"cut after":     {fakegithub.ArtifactPutFault{CutAfter: true}, Unknown},
		"202":           {fakegithub.ArtifactPutFault{AnswerStatus: 202}, Unknown},
		"not JSON":      {fakegithub.ArtifactPutFault{Raw: "ok"}, Unknown},
		"a key twice":   {fakegithub.ArtifactPutFault{Raw: `{"id":1,"id":2}`}, Unknown},
		"another shape": {fakegithub.ArtifactPutFault{Answer: map[string]any{"number": "1"}}, Unknown},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			c, _, p := artifactsFake(t)
			p.FailArtifactPut(&tc.fault)
			_, err := c.PutArtifact(context.Background(), newArt("report"))
			if err == nil || DeliveryOf(err) != tc.want {
				t.Errorf("%v: %v, want %v", err, DeliveryOf(err), tc.want)
			}
			if n := len(p.ArtifactPuts()); n != 1 {
				t.Errorf("%d puts arrived", n)
			}
		})
	}
}

// A redirect is not followed: the token and the body go to no other host.
func TestPutArtifactFollowsNoRedirect(t *testing.T) {
	t.Parallel()
	var hits atomic.Int32
	other := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { hits.Add(1) }))
	defer other.Close()
	c, _, p := artifactsFake(t)
	p.FailArtifactPut(&fakegithub.ArtifactPutFault{Redirect: other.URL + "/x"})
	if _, err := c.PutArtifact(context.Background(), newArt("report")); err == nil || strings.Contains(err.Error(), secret) {
		t.Errorf("%v", err)
	}
	if hits.Load() != 0 {
		t.Error("the redirect was followed")
	}
}

// The pull request and the viewer come in one answer.
func TestArtifactPull(t *testing.T) {
	t.Parallel()
	c, _, p := artifactsFake(t)
	p.EditReview(1, func(r *fakegithub.ReviewData) { r.HeadOID = putOID })
	got, err := c.ArtifactPull(context.Background(), "octo", "hello", 1)
	if err != nil || !got.Found || got.State != "OPEN" || got.HeadOID != putOID || !got.ViewerDidAuthor || got.CrossRepository ||
		got.Viewer != (Viewer{ID: "U_me", Login: "me", DatabaseID: p.ViewerDatabaseID()}) || got.ID == "" {
		t.Fatalf("%+v, %v", got, err)
	}
	p.EditReview(1, func(r *fakegithub.ReviewData) { r.HeadRepo = "fork/hello" })
	p.SetViewer("U_two", "two")
	if got, err = c.ArtifactPull(context.Background(), "octo", "hello", 1); err != nil || !got.CrossRepository || got.ViewerDidAuthor {
		t.Errorf("%+v, %v", got, err)
	}
	if got, err = c.ArtifactPull(context.Background(), "octo", "hello", 9); err != nil || got.Found || got.Viewer.ID != "U_two" {
		t.Errorf("not there: %+v, %v", got, err)
	}
}
