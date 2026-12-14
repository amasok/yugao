package tui

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/testsupport/fakegithub"
)

// ghSide is one side of TestFakeGitHubMatchesWire: a change, its pull request and the
// use cases on them, on wire (newPubFixture and the fake GitHub server) or on the fakes
// (fakeHub).
type ghSide struct {
	name    string
	change  string
	publish func(t *testing.T) // makes pull request #1 (P, y)
	edit    func(func(*fakegithub.ReviewData))
	suggest func(t *testing.T) string // a commit on GitHub's branch: its oid
	dirty   func(t *testing.T, on bool)
	merges  func() []fakegithub.Merge
	head    func() string // the change's head here
	user    Threads       // the user's writes of threads
	pub     Publisher
	sync    Syncer
	ff      FastForwarder
	reads   Reads
	words   *strings.Replacer // the side's ids, oids and paths → the same words on both
}

func wireSide(t *testing.T) *ghSide {
	t.Helper()
	ctx := context.Background()
	f := newPubFixture(t)
	o := f.ffOptions(t)
	s := &ghSide{name: "wire", change: f.change, user: f.tui.Review, pub: f.tui.Publish, sync: f.tui.Sync, ff: o.FastForward, reads: f.tui.Query,
		edit: func(fn func(*fakegithub.ReviewData)) { f.pulls.EditReview(1, fn) }, merges: f.pulls.Merges,
		head: func() string { return f.repo.OID("feat/x") }}
	base, head := f.repo.OID("main"), f.repo.OID("feat/x")
	dir, err := filepath.EvalSymlinks(f.repo.Dir)
	if err != nil {
		t.Fatal(err)
	}
	var remote string
	s.publish = func(t *testing.T) {
		pv, err := f.tui.Publish.Prepare(ctx, me, f.change, false)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := f.tui.Publish.Approve(ctx, me, app.ApproveInput{Change: pv.ChangeID, Repo: string(pv.Repo), Head: string(pv.Head), Base: string(pv.Base),
			PushURL: string(pv.PushURL), BaseOID: pv.BaseOID, HeadOID: pv.HeadOID, Title: string(pv.Title), Body: string(pv.Body), ViewerID: pv.ViewerID,
			Viewer: string(pv.Viewer), RepoID: pv.RepoID, PushRuns: pv.PushRunsOf}); err != nil {
			t.Fatal(err)
		}
		if res, err := f.tui.Publish.Send(ctx); err != nil || res.PRNumber != 1 {
			t.Fatalf("send: %+v %v", res, err)
		}
	}
	s.suggest = func(t *testing.T) string {
		remote = f.suggest(t, head, false)
		s.words = strings.NewReplacer(f.change, "CHG", base, "BASE", head, "HEAD", remote, "REMOTE", dir, "WORKTREE", f.repo.Dir, "WORKTREE")
		return remote
	}
	s.dirty = func(t *testing.T, on bool) {
		if on {
			f.repo.Write("a.go", "dirty\n")
		} else {
			f.repo.Git("checkout", "--", "a.go")
		}
	}
	s.words = strings.NewReplacer(f.change, "CHG", base, "BASE", head, "HEAD", dir, "WORKTREE", f.repo.Dir, "WORKTREE")
	return s
}

func fakeSide(t *testing.T) *ghSide {
	t.Helper()
	q, c := fakeFixture()
	h := q.hub()
	o := h.options()
	s := &ghSide{name: "fake", change: c.ov.ID, user: o.Review, pub: o.Publish, sync: o.Sync, ff: o.FastForward, reads: q,
		publish: func(*testing.T) { h.publish(c.ov.ID) },
		edit:    func(fn func(*fakegithub.ReviewData)) { h.editReview(c.ov.ID, fn) },
		merges:  h.Merges,
		head:    func() string { return q.fakeOverview(c.ov.ID).HeadOID },
		dirty:   func(_ *testing.T, on bool) { h.setDirty(c.ov.ID, on) }}
	s.suggest = func(*testing.T) string {
		remote := h.suggest(c.ov.ID, "Apply suggestions from code review", "octocat")
		s.words = strings.NewReplacer(c.ov.ID, "CHG", fakeBaseOID, "BASE", fakeHeadOID, "HEAD", remote, "REMOTE", h.worktree, "WORKTREE")
		return remote
	}
	s.words = strings.NewReplacer(c.ov.ID, "CHG", fakeBaseOID, "BASE", fakeHeadOID, "HEAD", h.worktree, "WORKTREE")
	return s
}

// scrub is a deep copy of v with every string through r, and the times (ReadAt and
// CreatedAt are strings of times), the ids the sides make their own way, the fingerprints
// and the fast-forward's request (its oids and paths are in the preview's own fields) left
// out: what differs between two runs.
func scrub(v any, r *strings.Replacer) any {
	in := reflect.ValueOf(v)
	out := reflect.New(in.Type()).Elem()
	scrubValue(out, in, r)
	return out.Interface()
}

var timeType = reflect.TypeOf(time.Time{})

// idTypes are the types whose ID each side makes its own way (the operations, the threads
// and their comments).
var idTypes = map[reflect.Type]bool{reflect.TypeOf(readmodel.PublishOp{}): true,
	reflect.TypeOf(readmodel.Thread{}): true, reflect.TypeOf(readmodel.Comment{}): true}

func scrubValue(dst, src reflect.Value, r *strings.Replacer) {
	switch src.Kind() {
	case reflect.String:
		dst.SetString(r.Replace(src.String()))
	case reflect.Pointer:
		if src.IsNil() {
			return
		}
		p := reflect.New(src.Type().Elem())
		scrubValue(p.Elem(), src.Elem(), r)
		dst.Set(p)
	case reflect.Slice:
		if src.IsNil() {
			return
		}
		s := reflect.MakeSlice(src.Type(), src.Len(), src.Len())
		for i := 0; i < src.Len(); i++ {
			scrubValue(s.Index(i), src.Index(i), r)
		}
		dst.Set(s)
	case reflect.Map:
		if src.IsNil() {
			return
		}
		m := reflect.MakeMap(src.Type())
		for _, k := range src.MapKeys() {
			e := reflect.New(src.Type().Elem()).Elem()
			scrubValue(e, src.MapIndex(k), r)
			m.SetMapIndex(k, e)
		}
		dst.Set(m)
	case reflect.Struct:
		if src.Type() == timeType {
			return // the zero time
		}
		for i := 0; i < src.NumField(); i++ {
			name := src.Type().Field(i).Name
			if !src.Type().Field(i).IsExported() || name == "ReadAt" || name == "CreatedAt" || name == "OutboxFingerprint" || name == "Request" ||
				(name == "ID" && idTypes[src.Type()]) {
				continue
			}
			scrubValue(dst.Field(i), src.Field(i), r)
		}
	default:
		dst.Set(src)
	}
}

// differ are the places where a and b (of one type) differ, each with both values.
func differ(path string, a, b reflect.Value) []string {
	if a.Kind() == reflect.Pointer {
		if a.IsNil() || b.IsNil() {
			if a.IsNil() != b.IsNil() {
				return []string{fmt.Sprintf("%s: wire %s, fake %s", path, show(a), show(b))}
			}
			return nil
		}
		return differ(path, a.Elem(), b.Elem())
	}
	switch a.Kind() {
	case reflect.Struct:
		var out []string
		for i := 0; i < a.NumField(); i++ {
			if a.Type().Field(i).IsExported() {
				out = append(out, differ(path+"."+a.Type().Field(i).Name, a.Field(i), b.Field(i))...)
			}
		}
		return out
	case reflect.Slice:
		if a.Len() == b.Len() && a.IsNil() == b.IsNil() {
			var out []string
			for i := 0; i < a.Len(); i++ {
				out = append(out, differ(fmt.Sprintf("%s[%d]", path, i), a.Index(i), b.Index(i))...)
			}
			return out
		}
	}
	if !reflect.DeepEqual(a.Interface(), b.Interface()) {
		return []string{fmt.Sprintf("%s: wire %s, fake %s", path, show(a), show(b))}
	}
	return nil
}

// show is v for a message: its JSON (nil and empty told apart).
func show(v reflect.Value) string {
	if (v.Kind() == reflect.Slice || v.Kind() == reflect.Pointer || v.Kind() == reflect.Map) && v.IsNil() {
		return "nil"
	}
	j, _ := json.Marshal(v.Interface())
	return string(j)
}

// sameOn runs step on both sides and compares what it gives (scrubbed), and its error.
func sameOn[T any](t *testing.T, what string, w, k *ghSide, step func(s *ghSide) (T, error)) (T, T) {
	t.Helper()
	rv, rerr := step(w)
	kv, kerr := step(k)
	if fmt.Sprint(rerr) != fmt.Sprint(kerr) {
		t.Errorf("%s: wire's error %v, fake's %v", what, rerr, kerr)
	}
	rs, ks := scrub(rv, w.words), scrub(kv, k.words)
	if !reflect.DeepEqual(rs, ks) {
		t.Errorf("%s:\n%s", what, strings.Join(differ("", reflect.ValueOf(rs), reflect.ValueOf(ks)), "\n"))
	}
	return rv, kv
}

// The fakes of Publish (the merge), Sync and FastForward do what wire does (#153 段 l):
// the same pull request on the fake GitHub server and on the hub gives the same sync,
// overview and heads, the same merge screen or the same refusal in the same words, the
// same merge sent (or refused, and approved again), and the same fast-forward screen,
// guide and result. A fake that drifted would let a test of the merge screen or of F pass
// on what wire never shows.
func TestFakeGitHubMatchesWire(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	approved := func(head string, edit func(*fakegithub.ReviewData)) func(*fakegithub.ReviewData) {
		return func(d *fakegithub.ReviewData) {
			d.HeadOID = head
			d.ReviewDecision = "APPROVED"
			d.ChecksState = "SUCCESS"
			d.Latest = []fakegithub.Review{{Author: "octocat", Association: "MEMBER", State: "APPROVED"}}
			if edit != nil {
				edit(d)
			}
		}
	}
	// The pull requests of the merge screen's tests (merge_test.go, merge_attack_test.go),
	// and the method each chooses.
	cases := []struct {
		name   string
		edit   func(*fakegithub.ReviewData)
		method string
	}{
		{"clean", nil, "REBASE"},
		{"no rebase", func(d *fakegithub.ReviewData) { d.NoRebase = true }, "SQUASH"},
		{"blocked", func(d *fakegithub.ReviewData) { d.MergeState = "BLOCKED" }, ""},
		{"changes requested", func(d *fakegithub.ReviewData) { d.ReviewDecision = "CHANGES_REQUESTED" }, ""},
		{"not given, pending", func(d *fakegithub.ReviewData) { d.NoMergeState, d.ChecksState = true, "PENDING" }, ""},
		{"control characters", func(d *fakegithub.ReviewData) {
			d.MergeState, d.ChecksState = "UNSTABLE", "FAILURE"
			d.Checks = []fakegithub.Check{{Name: "lint\x1b]52;c;aGk=\x07‮", Conclusion: "FAILURE"}}
			d.Latest = []fakegithub.Review{{Author: "oct\x1b]0;x\x07ocat", Association: "MEMBER", State: "APPROVED"}}
		}, "SQUASH"},
		{"refused", func(d *fakegithub.ReviewData) {
			d.MergeRefusal = "Required status check is expected.\x1b]52;c;aGk=\x07"
		}, "SQUASH"},
		{"only rebase", func(d *fakegithub.ReviewData) { d.NoMerge, d.NoSquash = true, true }, "REBASE"},
		{"github ahead", nil, ""},
		{"local threads", nil, "SQUASH"},
		{"no head", func(d *fakegithub.ReviewData) { d.HeadOID = "" }, ""},
		// What the screen's tests do not reach yet, kept the same all the same.
		{"behind", func(d *fakegithub.ReviewData) { d.MergeState = "BEHIND" }, ""},
		{"dirty", func(d *fakegithub.ReviewData) { d.MergeState = "DIRTY" }, ""},
		{"draft", func(d *fakegithub.ReviewData) { d.MergeState = "DRAFT" }, ""},
		{"unknown", func(d *fakegithub.ReviewData) { d.MergeState = "UNKNOWN" }, ""},
		{"not mergeable", func(d *fakegithub.ReviewData) {
			d.NoMergeState, d.Mergeable, d.ReviewDecision = true, "CONFLICTING", "REVIEW_REQUIRED"
		}, ""},
		{"running", func(d *fakegithub.ReviewData) {
			d.MergeState, d.ChecksState = "UNSTABLE", "PENDING"
			d.Checks = []fakegithub.Check{{Name: "e2e", Status: "IN_PROGRESS"}}
		}, "SQUASH"},
		{"pending, none named", func(d *fakegithub.ReviewData) { d.MergeState, d.ChecksState = "UNSTABLE", "PENDING" }, "SQUASH"},
		{"base moved", func(d *fakegithub.ReviewData) { d.BaseRef = "develop" }, ""},
		{"no method", func(d *fakegithub.ReviewData) { d.NoMerge, d.NoSquash, d.NoRebase = true, true, true }, ""},
		{"unknown head", func(d *fakegithub.ReviewData) { d.HeadOID = strings.Repeat("ab", 20) }, ""},
		{"outside reviewer", func(d *fakegithub.ReviewData) {
			d.Latest = append(d.Latest, fakegithub.Review{Author: "passer", Association: "CONTRIBUTOR", State: "APPROVED"},
				fakegithub.Review{Author: "owner", Association: "OWNER", State: "COMMENTED"})
		}, "SQUASH"},
	}
	for _, tc := range cases {
		t.Run("merge/"+tc.name, func(t *testing.T) {
			t.Parallel()
			w, k := wireSide(t), fakeSide(t)
			overview := func(s *ghSide) (readmodel.Overview, error) { return s.reads.Overview(ctx, me, s.change) }
			for _, s := range []*ghSide{w, k} {
				s.publish(t)
			}
			sameOn(t, "overview published", w, k, overview)
			for _, s := range []*ghSide{w, k} {
				s.edit(approved(s.head(), tc.edit))
				if tc.name == "local threads" {
					// Two local threads, one resolved: the screen notes the one open.
					for _, body := range []string{"残す", "解く"} {
						th, err := s.user.AddComment(ctx, me, app.CommentInput{Change: s.change, Body: body})
						if err != nil {
							t.Fatal(err)
						}
						if body == "解く" {
							if _, err := s.user.Resolve(ctx, me, string(th.ID)); err != nil {
								t.Fatal(err)
							}
						}
					}
				}
				if tc.name == "github ahead" {
					remote := s.suggest(t)
					s.edit(func(d *fakegithub.ReviewData) { d.HeadOID = remote })
				}
			}
			sameOn(t, "sync", w, k, func(s *ghSide) (readmodel.SyncResult, error) {
				return s.sync.SyncPR(ctx, me, s.change, app.SyncOptions{})
			})
			sameOn(t, "overview synced", w, k, overview)
			sameOn(t, "heads", w, k, func(s *ghSide) (app.HeadRelation, error) { return s.sync.HeadRelation(ctx, s.change) })
			rp, kp := sameOn(t, "merge screen", w, k, func(s *ghSide) (readmodel.MergePreview, error) {
				return s.pub.PrepareMerge(ctx, me, s.change)
			})
			sameOn(t, "overview after the screen", w, k, overview)
			if tc.method == "" {
				return
			}
			merge := func(step string, rp, kp readmodel.MergePreview, method string) {
				rp.Method, kp.Method = method, method
				pvs := map[*ghSide]readmodel.MergePreview{w: rp, k: kp}
				sameOn(t, step+": approve", w, k, func(s *ghSide) (int, error) {
					ops, err := s.pub.ApproveMerge(ctx, me, pvs[s])
					return len(ops), err
				})
				sameOn(t, step+": overview approved", w, k, overview)
				sameOn(t, step+": send", w, k, func(s *ghSide) (readmodel.SendResult, error) { return s.pub.Send(ctx) })
				sameOn(t, step+": overview sent", w, k, overview)
				sameOn(t, step+": merges", w, k, func(s *ghSide) ([]fakegithub.Merge, error) { return s.merges(), nil })
				sameOn(t, step+": heads", w, k, func(s *ghSide) (app.HeadRelation, error) { return s.sync.HeadRelation(ctx, s.change) })
			}
			merge("merge", rp, kp, tc.method)
			if tc.name != "refused" {
				sameOn(t, "merge screen of the merged", w, k, func(s *ghSide) (readmodel.MergePreview, error) {
					return s.pub.PrepareMerge(ctx, me, s.change)
				})
				return
			}
			for _, s := range []*ghSide{w, k} {
				s.edit(func(d *fakegithub.ReviewData) { d.MergeRefusal = "" })
			}
			rp, kp = sameOn(t, "merge screen again", w, k, func(s *ghSide) (readmodel.MergePreview, error) {
				return s.pub.PrepareMerge(ctx, me, s.change)
			})
			merge("merge again", rp, kp, "MERGE")
		})
	}
	t.Run("fast-forward", func(t *testing.T) {
		t.Parallel()
		w, k := wireSide(t), fakeSide(t)
		overview := func(s *ghSide) (readmodel.Overview, error) { return s.reads.Overview(ctx, me, s.change) }
		for _, s := range []*ghSide{w, k} {
			s.publish(t)
			s.suggest(t)
		}
		prepare := func(s *ghSide) (readmodel.FFPreview, error) { return s.ff.PrepareFastForward(ctx, me, s.change) }
		rp, kp := sameOn(t, "screen", w, k, prepare)
		for _, s := range []*ghSide{w, k} {
			s.dirty(t, true)
		}
		sameOn(t, "screen, dirty", w, k, prepare)
		pvs := map[*ghSide]readmodel.FFPreview{w: rp, k: kp}
		run := func(s *ghSide) (readmodel.FFResult, error) { return s.ff.RunFastForward(ctx, me, pvs[s]) }
		sameOn(t, "run, dirty", w, k, run)
		sameOn(t, "overview, dirty", w, k, overview)
		for _, s := range []*ghSide{w, k} {
			s.dirty(t, false)
		}
		sameOn(t, "run", w, k, run)
		sameOn(t, "overview", w, k, overview)
		sameOn(t, "heads", w, k, func(s *ghSide) (app.HeadRelation, error) { return s.sync.HeadRelation(ctx, s.change) })
		sameOn(t, "run again", w, k, run)
	})
}
