package gitrepo

import (
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/termsafe"
)

// maxSubjects is the most commits Subjects reads in one call.
const maxSubjects = 1000

var errBadOID = i18n.Errorf(tBadOID)

var errUnreadableLog = i18n.Errorf(tUnreadableLog)

// Log is the commits of base..head (oldest first) with their parents and the values of
// their Yugao-Thread trailers (design.md 4 章). The commits and their parents come from
// rev-list, which prints no message; the trailers and subjects come from log with every
// field cut by NUL, which a commit message cannot hold. A message is never trusted to say
// which commit it is: the log's records must be rev-list's commits, each once, in order.
func (r *Repo) Log(ctx context.Context, base, head string) ([]review.LogCommit, error) {
	if !review.ValidOID(base) || !review.ValidOID(head) {
		return nil, errBadOID
	}
	list, err := r.git(ctx, "rev-list", "--reverse", "--parents", "--end-of-options", base+".."+head)
	if err != nil {
		return nil, err
	}
	cs, err := parseRevList(list)
	if err != nil {
		return nil, err
	}
	out, err := r.git(ctx, "log", "-z", "--no-color", "--reverse", "--no-show-signature",
		"--format=%H%x00%(trailers:key="+review.TrailerKey+",valueonly,separator=%x2C)%x00%s",
		"--end-of-options", base+".."+head)
	if err != nil {
		return nil, err
	}
	if err := addMessages(cs, out); err != nil {
		return nil, err
	}
	// git reads trailers only from a message's last paragraph; a Yugao-Thread line in an
	// earlier one (a Co-Authored-By paragraph after it, #80) is read from the whole message
	// of only the commits that have such a line (--grep), so that the long messages of the
	// others are not read.
	bodies, err := r.git(ctx, "log", "-z", "--no-color", "--reverse", "--no-show-signature",
		"--extended-regexp", "--regexp-ignore-case", "--grep=^"+review.TrailerKey+":",
		"--format=%H%x00%B", "--end-of-options", base+".."+head)
	if err != nil {
		return nil, err
	}
	if err := addBodyRefs(cs, bodies); err != nil {
		return nil, err
	}
	return cs, nil
}

// addBodyRefs reads log -z's records (oid and whole message, cut by NUL) of some of cs's
// commits, in cs's order and each once, and adds to each the threads of its lines that
// are a Yugao-Thread trailer alone (review.MessageThreadRefs) that its trailers lack.
func addBodyRefs(cs []review.LogCommit, out string) error {
	if out == "" {
		return nil
	}
	f := strings.Split(strings.TrimSuffix(out, "\x00"), "\x00")
	if len(f)%2 != 0 {
		return errUnreadableLog
	}
	next := 0
	for i := 0; i < len(f); i += 2 {
		oid := strings.TrimLeft(f[i], "\n")
		for next < len(cs) && cs[next].OID != oid {
			next++
		}
		if next == len(cs) {
			return errUnreadableLog
		}
		c := &cs[next]
		next++
		have := map[string]bool{}
		for _, v := range c.Trailers {
			have[v] = true
		}
		for _, v := range review.MessageThreadRefs(f[i+1]) {
			if !have[v] {
				have[v] = true
				c.Trailers = append(c.Trailers, v)
			}
		}
	}
	return nil
}

// parseRevList reads rev-list --parents: each line a commit and its parents.
func parseRevList(out string) ([]review.LogCommit, error) {
	var cs []review.LogCommit
	for _, line := range strings.Split(strings.TrimSpace(out), "\n") {
		f := strings.Fields(line)
		if len(f) == 0 {
			continue
		}
		for _, oid := range f {
			if !review.ValidOID(oid) {
				return nil, i18n.Errorf(tRevListOID)
			}
		}
		cs = append(cs, review.LogCommit{OID: f[0], Parents: f[1:]})
	}
	return cs, nil
}

// addMessages reads log -z's records (oid, trailers, subject, each cut by NUL) into cs,
// which they must match one to one, in order.
func addMessages(cs []review.LogCommit, out string) error {
	f := strings.Split(strings.TrimSuffix(out, "\x00"), "\x00")
	if out == "" {
		f = nil
	}
	if len(f) != 3*len(cs) {
		return errUnreadableLog
	}
	for i := range cs {
		oid, trailers, subject := f[3*i], f[3*i+1], f[3*i+2]
		if strings.TrimLeft(oid, "\n") != cs[i].OID {
			return errUnreadableLog
		}
		cs[i].Subject = termsafe.String(strings.TrimRight(subject, "\n"))
		for _, v := range strings.Split(trailers, ",") {
			if v = strings.TrimSpace(v); v != "" {
				cs[i].Trailers = append(cs[i].Trailers, v)
			}
		}
	}
	return nil
}

// IsAncestor reports whether the commit a is an ancestor of b (or b itself).
func (r *Repo) IsAncestor(ctx context.Context, a, b string) (bool, error) {
	if !review.ValidOID(a) || !review.ValidOID(b) {
		return false, errBadOID
	}
	_, err := r.git(ctx, "merge-base", "--is-ancestor", "--end-of-options", a, b)
	var ge *Error
	if errors.As(err, &ge) && ge.Exit == 1 {
		return false, nil
	}
	return err == nil, err
}

// HasCommit reports whether the repository has the commit oid (a rewritten history's old
// commits may be gone).
func (r *Repo) HasCommit(ctx context.Context, oid string) (bool, error) {
	if !review.ValidOID(oid) {
		return false, errBadOID
	}
	_, err := r.git(ctx, "cat-file", "-e", "--end-of-options", oid+"^{commit}")
	var ge *Error
	if errors.As(err, &ge) && ge.Exit > 0 {
		// git said no (1, or 128 "Not a valid object name"); a timeout is an error.
		return false, nil
	}
	return err == nil, err
}

// ResolveCommit is the whole oid of the commit rev names: hex, a whole oid or its start
// (review.ValidRev).
func (r *Repo) ResolveCommit(ctx context.Context, rev string) (string, error) {
	if !review.ValidRev(rev) {
		return "", review.ErrBadCommit
	}
	rev = strings.ToLower(rev)
	oid, err := r.revParse(ctx, rev)
	// The answer must be an oid that rev starts: git reads hex also as a ref name (a branch
	// "abcdef0"), and how it reads hex longer than an oid differs between versions (the
	// git of CI's ubuntu took a whole oid and one more character as a commit).
	if err != nil || !strings.HasPrefix(oid, rev) {
		return "", i18n.Errorf(tNoCommit, termsafe.String(rev))
	}
	return oid, nil
}

// Subjects are the subjects of the commits oids that the repository has, by oid (one that
// is gone is left out).
func (r *Repo) Subjects(ctx context.Context, oids []string) (map[string]string, error) {
	out := map[string]string{}
	for _, oid := range oids {
		if !review.ValidOID(oid) {
			return nil, errBadOID
		}
	}
	for len(oids) > 0 {
		n := min(len(oids), maxSubjects)
		part := oids[:n]
		oids = oids[n:]
		text, err := r.subjects(ctx, part)
		if err != nil {
			return nil, err
		}
		// Fields cut by NUL, which a message cannot hold: an oid, then its subject. An
		// answer that does not read so gives no subjects rather than wrong ones.
		f := strings.Split(strings.TrimSuffix(text, "\x00"), "\x00")
		if len(f)%2 != 0 {
			continue
		}
		asked := map[string]bool{}
		for _, oid := range part {
			asked[oid] = true
		}
		got := map[string]string{}
		seen := map[string]int{}
		for i := 0; i+1 < len(f); i += 2 {
			oid := strings.TrimLeft(f[i], "\n")
			if !asked[oid] {
				got = nil
				break
			}
			seen[oid]++
			got[oid] = termsafe.String(strings.TrimRight(f[i+1], "\n"))
		}
		for oid, s := range got {
			if seen[oid] == 1 {
				out[oid] = s
			}
		}
	}
	return r.verifyFound(ctx, out)
}

// verifyFound gives the subjects found again from each commit read and hashed again
// (verifiedSubjects, ADR 0100): git does not check what it reads, and .git's objects can
// be written from the sandbox. A commit that does not hash to its id is left out, as a
// gone one is.
func (r *Repo) verifyFound(ctx context.Context, found map[string]string) (map[string]string, error) {
	oids := make([]string, 0, len(found))
	for oid := range found {
		oids = append(oids, oid)
	}
	slices.Sort(oids)
	out := make(map[string]string, len(oids))
	if subj, err := r.verifiedSubjects(ctx, oids); err == nil {
		for i, oid := range oids {
			out[oid] = termsafe.String(subj[i].subject)
		}
		return out, nil
	}
	// One of them is not what its id says: each alone, the others kept.
	for _, oid := range oids {
		subj, err := r.verifiedSubjects(ctx, []string{oid})
		if err != nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			continue
		}
		out[oid] = termsafe.String(subj[0].subject)
	}
	return out, nil
}

// subjects is one log of the commits oids, with the gone ones left out by git itself
// (--ignore-missing; an object that is not a commit gives nothing either): one call
// however many are gone.
func (r *Repo) subjects(ctx context.Context, oids []string) (string, error) {
	args := append([]string{"log", "-z", "--no-color", "--no-walk=unsorted", "--ignore-missing", "--no-show-signature", "--format=%H%x00%s",
		"--end-of-options"}, oids...)
	return r.git(ctx, args...)
}
