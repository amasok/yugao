package store

import (
	"encoding/json"
	"testing"
	"time"
)

// A time of the store whose year in UTC is not of 1 to 9999 is read as no time, so that JSON
// can be made of every time the store gives; the others are read as they were.
func TestParseTimeYearOutOfJSON(t *testing.T) {
	t.Parallel()
	for _, s := range []string{
		"9999-12-31T23:00:00-05:00", "9999-12-31T23:59:59.999999999-00:01", "0000-01-01T00:00:00+05:00",
		"0000-06-01T00:00:00Z", "0000-12-31T23:59:59.999999999Z", "0001-01-01T00:00:00+00:01",
		"0000-01-01T00:00:00.000000000Z", "not a time", "",
	} {
		got := parseTime(s)
		if !got.IsZero() {
			t.Errorf("parseTime(%q) = %s, want no time", s, got)
		}
		if _, err := json.Marshal(got.UTC()); err != nil {
			t.Errorf("parseTime(%q): %v", s, err)
		}
	}
	for s, want := range map[string]time.Time{
		"9999-12-31T23:59:59.999999999Z": time.Date(9999, 12, 31, 23, 59, 59, 999999999, time.UTC),
		"9999-12-31T23:00:00+05:00":      time.Date(9999, 12, 31, 18, 0, 0, 0, time.UTC),
		"0001-01-01T00:00:00.000000001Z": time.Date(1, 1, 1, 0, 0, 0, 1, time.UTC),
		"0001-01-01T00:00:00-05:00":      time.Date(1, 1, 1, 5, 0, 0, 0, time.UTC),
		"2026-12-25T01:02:03.000000004Z": time.Date(2026, 12, 25, 1, 2, 3, 4, time.UTC),
		"2026-12-25T01:02:03Z":           time.Date(2026, 12, 25, 1, 2, 3, 0, time.UTC),
		// A zone JSON cannot hold reads: the time is told in UTC.
		"2026-12-25T00:00:00+24:00": time.Date(2026, 12, 24, 0, 0, 0, 0, time.UTC),
		"2026-12-25T00:00:00-23:60": time.Date(2026, 12, 26, 0, 0, 0, 0, time.UTC),
	} {
		got := parseTime(s)
		if !got.Equal(want) {
			t.Errorf("parseTime(%q) = %s, want %s", s, got, want)
		}
		if _, err := json.Marshal(got.UTC()); err != nil {
			t.Errorf("parseTime(%q): %v", s, err)
		}
		if _, err := json.Marshal(got); err != nil {
			t.Errorf("parseTime(%q) as read: %v", s, err)
		}
		if got.Location() != time.UTC {
			t.Errorf("parseTime(%q) is in %s, want UTC", s, got.Location())
		}
	}
}
