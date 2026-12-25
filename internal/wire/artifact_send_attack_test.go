package wire

import (
	"testing"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/testsupport/fakegithub"
)

// A put whose answer is lost, end to end (openspec/changes/archive/2026-12-25-pr-artifacts design-write.md 6
// 章): one that reached GitHub is not put again, one that did not is put once more, and a
// name of spaces and Japanese is the same name all the way.
func TestAttackArtifactAnswerLost(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name  string
		fault fakegithub.ArtifactPutFault
		puts  int
	}{
		{"reached", fakegithub.ArtifactPutFault{CutAfter: true}, 1},
		{"not reached", fakegithub.ArtifactPutFault{Cut: true}, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			const art = "テスト 報告.v1"
			f := published(t)
			f.reviewed(t)
			if _, err := f.s.Sync.SyncPR(ctx, user, f.change, app.SyncOptions{}); err != nil {
				t.Fatal(err)
			}
			if _, err := f.s.Review.ProposeArtifact(ctx, user, app.ArtifactInput{Change: f.change, Name: art, Body: "# ok\n"}); err != nil {
				t.Fatal(err)
			}
			pv, err := f.s.Publish.PrepareArtifact(ctx, user, f.change, art)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := f.s.Publish.ApproveArtifact(ctx, user, pv); err != nil {
				t.Fatal(err)
			}
			f.pulls.FailArtifactPut(&tc.fault)
			f.send(t)
			f.pulls.FailArtifactPut(nil)
			f.send(t)
			f.send(t)
			puts := f.pulls.ArtifactPuts()
			if len(puts) != tc.puts {
				t.Fatalf("%d puts: %+v", len(puts), puts)
			}
			for _, p := range puts {
				if p.Name != art || p.Body != "# ok\n" {
					t.Errorf("put %+v", p)
				}
			}
			all := f.pulls.Artifacts(1)
			list, err := f.s.Query.Artifacts(ctx, user, f.change)
			if len(all) != 1 || all[0].Name != art || err != nil || len(list.Drafts) != 0 || len(list.Left) != 0 {
				t.Errorf("GitHub has %+v, the list %+v, %v", all, list, err)
			}
		})
	}
}
