package review

import (
	"strings"
	"testing"
)

const atkTh = "th_01ARYZ6S41AAAAAAAAAAAAAAAA"

func TestAttackMessageThreadRefs(t *testing.T) {
	for name, c := range map[string]struct {
		msg  string
		want int
	}{
		"empty":            {"", 0},
		"plain":            {"Yugao-Thread: " + atkTh, 1},
		"crlf":             {"x\r\nYugao-Thread: " + atkTh + "\r\ny", 1},
		"bare cr":          {"x\rYugao-Thread: " + atkTh + "\ry", 0},
		"nul after":        {"Yugao-Thread: " + atkTh + "\x00", 0},
		"form feed":        {"Yugao-Thread: " + atkTh + "\f", 0},
		"vertical tab":     {"Yugao-Thread: " + atkTh + "\v", 0},
		"nbsp after":       {"Yugao-Thread: " + atkTh + " ", 0},
		"nbsp before":      {" Yugao-Thread: " + atkTh, 0},
		"fullwidth colon":  {"Yugao-Thread： " + atkTh, 0},
		"newline in gap":   {"Yugao-Thread:\n" + atkTh, 0},
		"next line is id":  {"Yugao-Thread: \n" + atkTh, 0},
		"quote":            {"> Yugao-Thread: " + atkTh, 0},
		"trailing dot":     {"Yugao-Thread: " + atkTh + ".", 0},
		"upper key":        {"YUGAO-THREAD: " + atkTh, 1},
		"bom start":        {string(rune(0xFEFF)) + "Yugao-Thread: " + atkTh, 0},
		"id in lower":      {"Yugao-Thread: th_01aryz6s41aaaaaaaaaaaaaaaa", 0},
		"id with I L O U":  {"Yugao-Thread: th_01ARYZ6S41AAAAAAAAAAAAAAAI", 0},
		"upper prefix":     {"Yugao-Thread: TH_01ARYZ6S41AAAAAAAAAAAAAAAA", 0},
		"tab then id":      {"Yugao-Thread:\t\t" + atkTh, 1},
		"id then tab":      {"Yugao-Thread: " + atkTh + " \t ", 1},
		"id then crlf end": {"Yugao-Thread: " + atkTh + "\r\n", 1},
	} {
		if got := MessageThreadRefs(c.msg); len(got) != c.want {
			t.Errorf("%s: got %q, want %d", name, got, c.want)
		}
	}
}

// The reading stops at maxTrailerRefs+1 refs however long the message is, and does so
// fast.
func TestAttackMessageThreadRefsCap(t *testing.T) {
	var b strings.Builder
	for i := 0; i < maxTrailerRefs*3; i++ {
		b.WriteString("Yugao-Thread: " + atkTh + "\n")
	}
	if got := MessageThreadRefs(b.String()); len(got) != maxTrailerRefs+1 {
		t.Fatalf("got %d refs", len(got))
	}
	// Lines that almost match, in bulk, are linear.
	big := strings.Repeat("Yugao-Thread: th_01ARYZ6S41AAAAAAAAAAAAAAA \n", 200000)
	if got := MessageThreadRefs(big); len(got) != 0 {
		t.Fatalf("got %d refs", len(got))
	}
}

// Body refs go through the same limit and warning as the trailers of git.
func TestAttackTrailerRefsBodyOverLimit(t *testing.T) {
	var b strings.Builder
	for i := 0; i < maxTrailerRefs+10; i++ {
		b.WriteString("Yugao-Thread: " + atkTh + "\n")
	}
	refs := MessageThreadRefs(b.String())
	c := LogCommit{OID: strings.Repeat("a", 40), Trailers: refs}
	var w Warnings
	_, complete := TrailerRefs([]LogCommit{c}, &w)
	if complete || len(w.List()) == 0 {
		t.Fatalf("complete = %v, warnings = %q", complete, w.List())
	}
}
