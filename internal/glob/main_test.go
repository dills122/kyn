package glob

import (
	"fmt"
	"os"
	"testing"
)

// TestMain fails the whole package run if any test made Bind see a
// value-disagreeing tie, wherever it happened.
func TestMain(m *testing.M) {
	code := m.Run()
	if tieSeen.Load() {
		fmt.Fprintln(os.Stderr, "FAIL: Bind saw two longest candidates that bind different values")
		code = 1
	}
	os.Exit(code)
}
