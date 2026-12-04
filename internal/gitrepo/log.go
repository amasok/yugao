package gitrepo

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/termsafe"
)

// maxSubjects is the most commits Subjects reads in one call.
const maxSubjects = 1000

var errBadOID = errors.New("oid が正しくありません")

// Log is the commits of base..head (oldest first) with their parents and the values of
// their Yugao-Thread trailers (design.md 4 章). The records are cut by \x1e and their
// fields by \x1f: a record whose oid or parents are not oids (a message that holds those
// characters) is left out.
func (r *Repo) Log(ctx context.Context, base, head string) ([]review.LogCommit, error) {
	if !review.ValidOID(base) || !review.ValidOID(head) {
		return nil, errBadOID
	}
	out, err := r.git(ctx, "log", "--no-color", "--reverse", "--no-show-signature",
		"--format=%x1e%H%x1f%P%x1f%(trailers:key="+review.TrailerKey+",valueonly,separator=%x2C)%x1f%s",
		"--end-of-options", base+".."+head)
	if err != nil {
		return nil, err
	}
	return parseLog(out), nil
}

func parseLog(out string) []review.LogCommit {
	var cs []review.LogCommit
	for _, rec := range strings.Split(out, "\x1e") {
		f := strings.SplitN(rec, "\x1f", 4)
		if len(f) != 4 || !review.ValidOID(f[0]) {
			continue
		}
		c := review.LogCommit{OID: f[0], Subject: termsafe.String(strings.TrimRight(f[3], "\n"))}
		ok := true
		for _, p := range strings.Fields(f[1]) {
			if !review.ValidOID(p) {
				ok = false
			}
			c.Parents = append(c.Parents, p)
		}
		if !ok {
			continue
		}
		for _, v := range strings.Split(f[2], ",") {
			if v = strings.TrimSpace(v); v != "" {
				c.Trailers = append(c.Trailers, v)
			}
		}
		cs = append(cs, c)
	}
	return cs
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
	oid, err := r.revParse(ctx, strings.ToLower(rev))
	if err != nil {
		return "", fmt.Errorf("コミット %s がありません (短いときは、ほかのものと区別できる長さにしてください)", termsafe.String(rev))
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
		var ge *Error
		if errors.As(err, &ge) {
			// One of them is gone: read those the repository has.
			var have []string
			for _, oid := range part {
				ok, err := r.HasCommit(ctx, oid)
				if err != nil {
					return nil, err
				}
				if ok {
					have = append(have, oid)
				}
			}
			if len(have) == 0 {
				continue
			}
			text, err = r.subjects(ctx, have)
		}
		if err != nil {
			return nil, err
		}
		for _, rec := range strings.Split(text, "\x1e") {
			oid, subject, ok := strings.Cut(rec, "\x1f")
			if ok && review.ValidOID(oid) {
				out[oid] = termsafe.String(strings.TrimRight(subject, "\n"))
			}
		}
	}
	return out, nil
}

func (r *Repo) subjects(ctx context.Context, oids []string) (string, error) {
	args := append([]string{"log", "--no-color", "--no-walk=unsorted", "--no-show-signature", "--format=%x1e%H%x1f%s",
		"--end-of-options"}, oids...)
	return r.git(ctx, args...)
}
