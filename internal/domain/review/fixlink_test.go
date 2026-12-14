package review

import (
	"fmt"
	"strings"
	"testing"
)

func TestTrailerRefs(t *testing.T) {
	good := "th_01ARYZ6S41ZZZZZZZZZZZZZZZZ"
	other := "th_01ARYZ6S410000000000000000"
	oid := func(c byte) string { return strings.Repeat(string(c), 40) }
	commits := []LogCommit{
		{OID: oid('a'), Parents: []string{oid('0')}, Trailers: []string{good, " " + good + " ", other}},
		{OID: oid('b'), Parents: []string{oid('a')}, Trailers: []string{"th_short", "th_01aryz6s41zzzzzzzzzzzzzzzz", "\x1b[31m" + strings.Repeat("x", 100)}},
		{OID: oid('c'), Parents: []string{oid('b'), oid('9')}, Trailers: []string{good}},
		{OID: oid('d'), Parents: []string{oid('c')}},
	}
	var w Warnings
	refs, complete := TrailerRefs(commits, &w)
	if !complete {
		t.Error("not complete")
	}
	want := []TrailerRef{{ThreadID(good), oid('a')}, {ThreadID(other), oid('a')}}
	if fmt.Sprint(refs) != fmt.Sprint(want) {
		t.Errorf("refs = %v, want %v", refs, want)
	}
	ws := w.List()
	if len(ws) != 4 {
		t.Fatalf("warnings = %q", ws)
	}
	joined := strings.Join(ws, "\n")
	if strings.ContainsRune(joined, '\x1b') || strings.Contains(joined, strings.Repeat("x", 41)) || !strings.Contains(joined, "merge") {
		t.Errorf("warnings = %q", ws)
	}
}

func TestWarningsCap(t *testing.T) {
	var w Warnings
	for i := range maxWarnings + 5 {
		w.Add("w%d", i)
	}
	ws := w.List()
	if len(ws) != maxWarnings+1 || ws[maxWarnings] != "ほか 5 件の警告" {
		t.Errorf("warnings = %q", ws)
	}
}

func TestValidRev(t *testing.T) {
	for s, want := range map[string]bool{
		"abcdef1": true, "ABCDEF1": true, strings.Repeat("a", 64): true,
		"abcdef": false, strings.Repeat("a", 65): false, "-abcdef1": false, "abcdefg": false, "": false,
	} {
		if ValidRev(s) != want {
			t.Errorf("ValidRev(%q) = %v", s, !want)
		}
	}
}

// A line that is a Yugao-Thread trailer alone is read from any paragraph (#80); one in a
// sentence, quoted, indented or with something after the id is not.
func TestMessageThreadRefs(t *testing.T) {
	a := "th_01ARYZ6S41AAAAAAAAAAAAAAAA"
	b := "th_01ARYZ6S41BBBBBBBBBBBBBBBB"
	c := "th_01ARYZ6S41CCCCCCCCCCCCCCCC"
	msg := "Fix the search\n\n" +
		"See Yugao-Thread: th_01ARYZ6S41XXXXXXXXXXXXXXXX in the text\n" +
		"> Yugao-Thread: th_01ARYZ6S41XXXXXXXXXXXXXXXY\n" +
		"    Yugao-Thread: th_01ARYZ6S41XXXXXXXXXXXXXXXZ\n" +
		"Yugao-Thread: th_01ARYZ6S41XXXXXXXXXXXXXXX0 and more\n" +
		"Yugao-Thread: th_01ARYZ6S41XXXXXXXXXXXXXXX1, th_01ARYZ6S41XXXXXXXXXXXXXXX2\n" +
		"Yugao-Thread: th_short\n" +
		"Yugao-Thread: th_01aryz6s41xxxxxxxxxxxxxxx3\n\n" +
		"Yugao-Thread: " + a + "\n" +
		"yugao-thread:" + b + " \r\n\n" +
		"Co-Authored-By: Claude <noreply@anthropic.com>\n" +
		"Yugao-Thread: " + c
	if got := MessageThreadRefs(msg); strings.Join(got, ",") != a+","+b+","+c {
		t.Errorf("MessageThreadRefs = %q", got)
	}
	if got := MessageThreadRefs("subject only"); len(got) != 0 {
		t.Errorf("MessageThreadRefs(no lines) = %q", got)
	}
	// It reads no more than TrailerRefs needs to warn of the rest.
	many := strings.Repeat("Yugao-Thread: "+a+"\n", maxTrailerRefs+10)
	if got := MessageThreadRefs(many); len(got) != maxTrailerRefs+1 {
		t.Errorf("MessageThreadRefs(many) = %d", len(got))
	}
}
