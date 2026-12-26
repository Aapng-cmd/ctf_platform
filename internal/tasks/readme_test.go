package tasks

import (
	"os"
	"path/filepath"
	"testing"
)

func TestReadmeWithEmptyCost(t *testing.T) {
	path := filepath.Join(t.TempDir(), "README.md")
	if err := os.WriteFile(path, []byte("# Task\n## Cost\n\n## Flag\nFLAG{x}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	spec := &JeopardySpec{Value: 100}
	applyReadme(spec, path)
	if spec.Value != 100 || spec.Flag != "FLAG{x}" {
		t.Fatalf("got value %d flag %q", spec.Value, spec.Flag)
	}
}
