package ghsync

import (
	"context"
	"net/http"
	"sync"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/github"
	"github.com/amasok/yugao/internal/testsupport/fakegithub"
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

// A sync's read_at does not go back (#41): not from the first reading's (this computer's
// time, with fractions of a second) to GitHub's Date of its answer (whole seconds, so up to
// a second behind), nor when a later answer's Date is behind the time kept. Else a sync
// soon after another, the one after sending, looks older than the reading stored and is
// dropped.
func TestReadAtDoesNotGoBack(t *testing.T) {
	now := time.Now().UTC()
	behind := now.Add(-2 * time.Second).Truncate(time.Second)
	ahead := time.Date(2030, 1, 1, 0, 0, 5, 0, time.UTC)
	for _, tc := range []struct {
		name  string
		dates []time.Time
	}{
		{"GitHub's Date behind this computer's time", []time.Time{behind}},
		{"a later Date behind the one kept", []time.Time{ahead, ahead, ahead.Add(-time.Second), ahead.Add(-time.Second)}},
	} {
		for _, theirs := range []bool{false, true} {
			t.Run(tc.name+map[bool]string{false: " ReadPR", true: " ReadTheirs"}[theirs], func(t *testing.T) {
				testReadAt(t, theirs, tc.dates)
			})
		}
	}
}

func testReadAt(t *testing.T, theirs bool, dates []time.Time) {
	_, f, pulls, link := newImporter(t)
	pulls.EditReview(link.Number, func(r *fakegithub.ReviewData) { r.BaseOID = goodOID })
	tr := &dateTransport{next: f.Client().Transport, dates: dates}
	if tr.next == nil {
		tr.next = http.DefaultTransport
	}
	imp := NewImporter(ImportWith(func(context.Context) (*github.Client, error) {
		return github.New("gho_test", github.WithEndpoint(f.URL+"/graphql"), github.WithHTTPClient(&http.Client{Transport: tr}))
	}))
	var last time.Time
	for n := range 4 {
		var got review.PRRead
		var err error
		if theirs {
			got, _, err = imp.ReadTheirs(context.Background(), link.Owner, link.Name, link.Number)
		} else {
			got, _, err = imp.ReadPR(context.Background(), link)
		}
		if err != nil {
			t.Fatal(err)
		}
		if got.ReadAt.Before(last) {
			t.Errorf("reading %d: read_at %v went back from %v", n, got.ReadAt, last)
		}
		last = got.ReadAt
	}
}
