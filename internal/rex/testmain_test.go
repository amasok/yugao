package rex

import (
	"testing"

	"github.com/amasok/yugao/internal/testguard"
	"github.com/amasok/yugao/internal/testsupport/fakeherdr"
)

func TestMain(m *testing.M) { testguard.Main(m) }

// This binary is the fake rex when it was started as one.
func init() { fakeherdr.Run() }
