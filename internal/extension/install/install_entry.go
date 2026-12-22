package install

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/pulseaiclub/phi/internal/extension/loader"
)

// findInstallEntry verifies that a cloned plugin has a loadable source entry.
func findInstallEntry(dir string) (string, error) {
	m, err := loader.ReadManifest(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return "", errors.New("cloned repo has no phi.yaml (Lua extensions need phi.yaml + entry)")
		}
		return "", err
	}
	if filepath.IsAbs(m.Entry) {
		return "", fmt.Errorf("phi.yaml entry %q must be relative to the extension directory", m.Entry)
	}
	entry := filepath.Join(dir, filepath.Clean(m.Entry))
	rel, err := filepath.Rel(dir, entry)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("phi.yaml entry %q escapes the extension directory", m.Entry)
	}
	if st, err := os.Stat(entry); err != nil {
		return "", fmt.Errorf("phi.yaml entry %q not found: %w", m.Entry, err)
	} else if !st.Mode().IsRegular() {
		return "", fmt.Errorf("phi.yaml entry %q is not a regular file", m.Entry)
	}
	return entry, nil
}
