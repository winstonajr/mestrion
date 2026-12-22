package cli

import (
	"bytes"
	"testing"
)

// #67: --jobs must be a positive integer.
func TestBackupRejectsNonPositiveJobs(t *testing.T) {
	for _, value := range []string{"--jobs=0", "--jobs=-2"} {
		var out, errOut bytes.Buffer
		if err := runBackup([]string{value}, &out, &errOut); err == nil {
			t.Fatalf("runBackup with %s should fail", value)
		}
	}
}
