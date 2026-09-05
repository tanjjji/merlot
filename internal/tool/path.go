package tool

import "path/filepath"

// resolvePath resolves a possibly-relative path against the session's
// working directory, returning a cleaned absolute path.
func resolvePath(workDir, path string) string {
	if filepath.IsAbs(path) {
		return filepath.Clean(path)
	}
	return filepath.Clean(filepath.Join(workDir, path))
}

// ResolvePath is the exported form of resolvePath, used by internal/agent
// so its "must be read before write" bookkeeping resolves paths exactly
// the way the tools themselves do.
func ResolvePath(workDir, path string) string {
	return resolvePath(workDir, path)
}
