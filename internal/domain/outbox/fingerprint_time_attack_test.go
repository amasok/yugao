package outbox

import (
	"reflect"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/review"
)

// A commit's time is shown only (openspec/changes/local-canvas design-review.md 1.3): no
// approval's fingerprint holds a time or a commit, so reading it cannot move a digest (a
// commit ahead of now has none until now passes it).
func TestFingerprintHoldsNoCommitTimeAttack(t *testing.T) {
	t.Parallel()
	seen := map[reflect.Type]bool{}
	var walk func(path string, ty reflect.Type)
	walk = func(path string, ty reflect.Type) {
		if ty == reflect.TypeOf(time.Time{}) || ty == reflect.TypeOf(review.Commit{}) {
			t.Errorf("%s is a %s", path, ty)
			return
		}
		if seen[ty] {
			return
		}
		seen[ty] = true
		switch ty.Kind() {
		case reflect.Pointer, reflect.Slice, reflect.Array, reflect.Map:
			walk(path+"[]", ty.Elem())
		case reflect.Struct:
			for i := range ty.NumField() {
				walk(path+"."+ty.Field(i).Name, ty.Field(i).Type)
			}
		}
	}
	walk("Fingerprint", reflect.TypeOf(Fingerprint{}))
}
