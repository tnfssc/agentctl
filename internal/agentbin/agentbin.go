// Package agentbin finds agent CLIs on PATH the way agentctl runs them. The
// memory guide (`agentctl guide memory`) puts wrapper scripts first on PATH
// that hand each agent to the real command further down. Where that command
// is missing (a project's version manager pins a Node without the agent's
// global npm package, say), the wrapper still resolves but exits 127, so a
// plain exec.LookPath would call an absent agent installed.
package agentbin

import (
	"bytes"
	"io"
	"os"
	"os/exec"
	"path/filepath"
)

// Marker is the comment the memory guide's wrappers carry on their second
// line; it is how agentctl recognizes them.
const Marker = "# agentctl guide memory"

// LookPath is exec.LookPath, except that a guide wrapper counts only when a
// real command of the same name is further down PATH. It then returns the
// wrapper, so the agent still runs where the wrapper puts it.
func LookPath(name string) (string, error) {
	first, err := exec.LookPath(name)
	if err != nil || !wrapper(first) {
		return first, err
	}
	for _, dir := range filepath.SplitList(os.Getenv("PATH")) {
		if !filepath.IsAbs(dir) {
			continue
		}
		if p, err := exec.LookPath(filepath.Join(dir, name)); err == nil && !wrapper(p) {
			return first, nil
		}
	}
	return "", &exec.Error{Name: name, Err: exec.ErrNotFound}
}

func wrapper(path string) bool {
	f, err := os.Open(path) //nolint:gosec // a command found on PATH, only read
	if err != nil {
		return false
	}
	defer func() { _ = f.Close() }()
	head := make([]byte, 256)
	n, _ := io.ReadFull(f, head)
	return bytes.HasPrefix(head[:n], []byte("#!")) && bytes.Contains(head[:n], []byte(Marker))
}
