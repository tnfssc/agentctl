package agentbin

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func write(t *testing.T, path, body string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(body), 0o755); err != nil { //nolint:gosec // test executable
		t.Fatal(err)
	}
}

func TestLookPath(t *testing.T) {
	wrappers, installed, empty := t.TempDir(), t.TempDir(), t.TempDir()
	write(t, filepath.Join(wrappers, "codex"), "#!/bin/sh\n"+Marker+": run in the shared agents' slice\nexit 127\n")
	write(t, filepath.Join(installed, "codex"), "#!/bin/sh\necho real\n")
	write(t, filepath.Join(installed, "plain"), "#!/bin/sh\n")

	t.Setenv("PATH", wrappers+string(os.PathListSeparator)+installed)
	if got, err := LookPath("codex"); err != nil || got != filepath.Join(wrappers, "codex") {
		t.Errorf("wrapper over an installed codex: got %q, %v; want the wrapper", got, err)
	}
	if got, err := LookPath("plain"); err != nil || got != filepath.Join(installed, "plain") {
		t.Errorf("unwrapped command: got %q, %v", got, err)
	}

	t.Setenv("PATH", wrappers+string(os.PathListSeparator)+empty)
	if _, err := LookPath("codex"); !errors.Is(err, exec.ErrNotFound) {
		t.Errorf("wrapper alone: err = %v, want exec.ErrNotFound", err)
	}
	if _, err := LookPath("missing"); !errors.Is(err, exec.ErrNotFound) {
		t.Errorf("missing: err = %v, want exec.ErrNotFound", err)
	}
}
