package fakegithub

import (
	"testing"

	"github.com/amasok/yugao/internal/testguard"
)

// TestMain keeps the tests away from the user's own folders.
func TestMain(m *testing.M) { testguard.Main(m) }
