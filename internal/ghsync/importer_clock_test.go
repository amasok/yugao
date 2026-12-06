package ghsync

import (
	"context"
	"net/http"
	"sync"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/github"
)

// dateTransport answers with the Date headers of dates in turn (the last one after), as
// GitHub does: in whole seconds, its clock not this computer's.
type dateTransport struct {
	next  http.RoundTripper
	mu    sync.Mutex
	dates []time.Time
}

func (d *dateTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	resp, err := d.next.RoundTrip(r)
	if err != nil {
		return resp, err
	}
	d.mu.Lock()
	date := d.dates[0]
	if len(d.dates) > 1 {
		d.dates = d.dates[1:]
	}
	d.mu.Unlock()
	resp.Header.Set("Date", date.UTC().Format(http.TimeFormat))
	return resp, nil
}

// A sync's read_at is GitHub's time, from the first reading on, and does not go back when
// an answer's Date (whole seconds) is behind the time kept (#41): else a sync soon after
// another, the one after sending, looks older than the reading stored and is dropped.
func TestReadAtIsGitHubsAndDoesNotGoBack(t *testing.T) {
	_, f, _, link := newImporter(t)
	gh := time.Date(2030, 1, 1, 0, 0, 5, 0, time.UTC)
	tr := &dateTransport{next: f.Client().Transport, dates: []time.Time{gh, gh, gh.Add(-time.Second), gh.Add(-time.Second)}}
	if tr.next == nil {
		tr.next = http.DefaultTransport
	}
	imp := NewImporter(ImportWith(func(context.Context) (*github.Client, error) {
		return github.New("gho_test", github.WithEndpoint(f.URL+"/graphql"), github.WithHTTPClient(&http.Client{Transport: tr}))
	}))
	var last time.Time
	for n := range 4 {
		got, _, err := imp.ReadPR(context.Background(), link)
		if err != nil {
			t.Fatal(err)
		}
		if got.ReadAt.Before(gh.Add(-time.Minute)) || got.ReadAt.After(gh.Add(time.Minute)) {
			t.Errorf("reading %d: read_at %v is not GitHub's time (%v)", n, got.ReadAt, gh)
		}
		if got.ReadAt.Before(last) {
			t.Errorf("reading %d: read_at %v went back from %v", n, got.ReadAt, last)
		}
		last = got.ReadAt
	}
}
