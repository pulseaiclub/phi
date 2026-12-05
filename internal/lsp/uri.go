package lsp

import (
	"fmt"
	"net/url"
	"path/filepath"
	"runtime"
	"strings"
)

// pathToURI converts an absolute path into a file:// URI. Spaces and other
// reserved characters must be percent-encoded or servers misparse the URI.
func pathToURI(p string) string {
	p = filepath.ToSlash(p)
	if runtime.GOOS == "windows" && !strings.HasPrefix(p, "/") {
		p = "/" + p
	}
	u := url.URL{Scheme: "file", Path: p}
	return u.String()
}

// uriToPath converts a file:// URI back into a local path. Non-file URIs are
// rejected rather than silently converted.
func uriToPath(uri string) (string, error) {
	u, err := url.Parse(uri)
	if err != nil {
		return "", fmt.Errorf("parse uri %q: %w", uri, err)
	}
	if u.Scheme != "file" && u.Scheme != "" {
		return "", fmt.Errorf("not a file uri: %s", uri)
	}
	p := u.Path
	// A file URI's leading slash is the drive-letter placeholder on Windows
	// ("file:///C:/x" -> "C:\x"); a bare path arrives without a scheme and
	// keeps its own leading slash.
	if runtime.GOOS == "windows" && u.Scheme == "file" {
		p = strings.TrimPrefix(p, "/")
	}
	return filepath.FromSlash(p), nil
}

// canonicalURI normalizes file:// URIs (percent-encoding, path cleaning,
// Windows drive-letter casing) so diagnostics published by a server match
// lookups constructed with pathToURI. Non-file URIs are returned unchanged.
func canonicalURI(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || !strings.EqualFold(u.Scheme, "file") {
		return raw
	}
	p, err := uriToPath(raw)
	if err != nil {
		return raw
	}
	// Windows drive letters are case-insensitive on disk but string-compared
	// in our maps, so pin them to upper case ("c:" -> "C:").
	if len(p) >= 2 && p[1] == ':' && p[0] >= 'a' && p[0] <= 'z' {
		p = string(p[0]-'a'+'A') + p[1:]
	} else if len(p) >= 3 && p[0] == '/' && p[2] == ':' && p[1] >= 'a' && p[1] <= 'z' {
		p = "/" + string(p[1]-'a'+'A') + p[2:]
	}
	return pathToURI(filepath.Clean(p))
}
