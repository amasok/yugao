package review

import (
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/i18n"
)

// TrailerKey is the trailer of a commit's message that names the thread it fixes (ADR 0102).
const TrailerKey = "Yugao-Thread"

// LinkSource is how a fix commit was linked to a thread.
type LinkSource string

const (
	LinkTrailer  LinkSource = "trailer"  // read from the commit's Yugao-Thread trailer
	LinkExplicit LinkSource = "explicit" // given to mark_addressed
)

// FixLink links a commit to a thread as its fix. Lost marks an explicit link whose commit
// is no longer in the change (the history was rewritten); a trailer link is linked again
// to the new commit instead.
type FixLink struct {
	ThreadID ThreadID
	OID      string
	Source   LinkSource
	Lost     bool
	LinkedBy actor.Actor
	LinkedAt time.Time
}

// FixesSince are the links made after at, in their order: with at when a plan was accepted,
// the fixes linked after it (openspec/changes/archive/2026-12-22-review-layout design-thread.md 4.3). A link
// made at the same time is not after it. None for a zero at.
func FixesSince(links []FixLink, at time.Time) []FixLink {
	if at.IsZero() {
		return nil
	}
	var out []FixLink
	for _, l := range links {
		if l.LinkedAt.After(at) {
			out = append(out, l)
		}
	}
	return out
}

// LogCommit is one commit of a change's range as the trailers are read: its parents and
// the raw values of its Yugao-Thread trailers (as the commit's writer wrote them: not to
// be trusted).
type LogCommit struct {
	OID      string
	Parents  []string
	Trailers []string
	Subject  string
}

// IsMerge reports whether c is a merge (two or more parents): a merge is never a fix.
func (c LogCommit) IsMerge() bool { return len(c.Parents) > 1 }

const (
	// MaxFixCommits is the most commits one mark_addressed may link.
	MaxFixCommits = 50
	// MaxLinksPerThread is the most fix commits a thread may have.
	MaxLinksPerThread = 200
	// maxTrailerRefs is the most trailer values read from one range: the rest is warned of.
	maxTrailerRefs = 5000
	// maxWarnings is the most warnings one reading gives (and one "ほか n 件").
	maxWarnings = 20
	// maxShown is the most of an untrusted value a warning shows.
	maxShown = 40
)

var (
	ErrTooManyFixCommits = i18n.Errorf(tTooManyFixCommits, MaxFixCommits)
	ErrTooManyLinks      = i18n.Errorf(tTooManyLinks, MaxLinksPerThread)
	ErrBadCommit         = i18n.Errorf(tBadCommit)
	revRE                = regexp.MustCompile(`^[0-9a-fA-F]{7,64}$`)
)

// ValidRev reports whether s may name a commit given to mark_addressed: hex, 7 to 64
// characters (a whole oid, or its start).
func ValidRev(s string) bool { return revRE.MatchString(s) }

// threadLineRE is a line of a commit's message that is a Yugao-Thread trailer and nothing
// else: the key from the line's start (in any case, as git reads a trailer's key) and one
// thread's id. A line in the middle of a sentence, a quoted one ("> Yugao-Thread: …") or
// an indented one is not it.
var threadLineRE = regexp.MustCompile(`(?m)^(?i:` + TrailerKey + `):[ \t]*(` + PrefixThread + ulidRE + `)[ \t\r]*$`)

// MessageThreadRefs are the thread ids of the lines of a commit's message that are a
// Yugao-Thread trailer alone (threadLineRE), in any paragraph: git reads trailers only
// from the last one, and an agent may write its Co-Authored-By as a paragraph after the
// Yugao-Thread one (#80). At most maxTrailerRefs+1 are read, which is enough for
// TrailerRefs to warn of the rest.
func MessageThreadRefs(msg string) []string {
	var out []string
	for _, m := range threadLineRE.FindAllStringSubmatch(msg, maxTrailerRefs+1) {
		out = append(out, m[1])
	}
	return out
}

// TrailerRef is a thread a commit's trailer names, in the form of a thread's id.
type TrailerRef struct {
	ThreadID ThreadID
	OID      string
}

// Short is the first 7 characters of an oid, for messages.
func Short(oid string) string {
	if len(oid) > 7 {
		return oid[:7]
	}
	return oid
}

// shown is an untrusted value as a warning shows it: cut short and quoted (%q writes a
// control or direction character as an escape). The entry points still pass warnings
// through termsafe.
func shown(s string) string {
	r := []rune(s)
	if len(r) > maxShown {
		s = string(r[:maxShown]) + "…"
	}
	return fmt.Sprintf("%q", s)
}

// Warnings collects the warnings of one reading, at most maxWarnings of them and a count
// of the rest.
type Warnings struct {
	list []string
	more int
}

// Add adds a warning.
func (w *Warnings) Add(format string, args ...any) {
	if len(w.list) >= maxWarnings {
		w.more++
		return
	}
	w.list = append(w.list, fmt.Sprintf(format, args...))
}

// AddText adds a warning made of t and args, written in i18n.Default() (the warnings are
// shown or kept as words, in the language of when they were read).
func (w *Warnings) AddText(t i18n.Text, args ...any) {
	if len(w.list) >= maxWarnings {
		w.more++
		return
	}
	w.list = append(w.list, t.F(i18n.Default(), args...))
}

// List is the warnings, with "ほか n 件" when there were more.
func (w *Warnings) List() []string {
	out := append([]string{}, w.list...)
	if w.more > 0 {
		out = append(out, tWarnMore.N(i18n.Default(), w.more, w.more))
	}
	return out
}

// TrailerRefs are the threads the commits' trailers name, each commit with each thread
// once (in the commits' order). A merge's trailers and values not in the form of a
// thread's id are not linked: they go to w. Whether the thread is the change's is for the
// caller to check. complete is false when there were too many to read them all: the
// caller must not take a trailer missing from refs as gone.
func TrailerRefs(commits []LogCommit, w *Warnings) (refs []TrailerRef, complete bool) {
	var out []TrailerRef
	seen := map[TrailerRef]bool{}
	n := 0
	for _, c := range commits {
		if len(c.Trailers) == 0 {
			continue
		}
		if c.IsMerge() {
			w.AddText(tWarnMerge, Short(c.OID), TrailerKey)
			continue
		}
		for _, v := range c.Trailers {
			v = strings.TrimSpace(v)
			if v == "" {
				continue
			}
			if n++; n > maxTrailerRefs {
				w.AddText(tWarnTooManyTrailers, TrailerKey, maxTrailerRefs+1)
				return out, false
			}
			id, err := ParseThreadID(v)
			if err != nil {
				w.AddText(tWarnNotThreadID, Short(c.OID), TrailerKey, shown(v))
				continue
			}
			ref := TrailerRef{ThreadID: id, OID: c.OID}
			if !seen[ref] {
				seen[ref] = true
				out = append(out, ref)
			}
		}
	}
	return out, true
}
