package configurator

import (
	"os"
	"testing"
)

// TestMain keeps the tests off the network: the page state would otherwise
// ask GitHub for the newest release.
func TestMain(m *testing.M) {
	os.Setenv("SVALBARD_NO_UPDATE_CHECK", "1")
	os.Exit(m.Run())
}
