package install

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
)

var (
	githubRepo = regexp.MustCompile(`^[a-zA-Z0-9_.-]+/[a-zA-Z0-9_.-]+$`)
	gitOID     = regexp.MustCompile(`(?i)^(?:[0-9a-f]{40}|[0-9a-f]{64})$`)
)

func checkout(ctx context.Context, source, dst string) (string, error) {
	repo, version, err := parseGitSource(source)
	if err != nil {
		return "", err
	}
	return checkoutGit(ctx, repo, dst, version, "https")
}

func parseGitSource(source string) (repo, version string, err error) {
	if shorthand, ok := strings.CutPrefix(source, "github:"); ok {
		name, pin, pinned := strings.Cut(shorthand, "@")
		owner, project, _ := strings.Cut(name, "/")
		if !githubRepo.MatchString(name) || owner == "." || owner == ".." || project == "." || project == ".." {
			return "", "", errors.New("GitHub source must be github:owner/repo")
		}
		if !strings.HasSuffix(name, ".git") {
			name += ".git"
		}
		if pinned && pin == "" {
			return "", "", errors.New("missing version after @ in Git source")
		}
		return "https://github.com/" + name, pin, nil
	}

	// Only an @ in the path starts a pin; an @ in the authority is URL userinfo.
	scheme, authority, _ := strings.Cut(source, "://")
	if !strings.EqualFold(scheme, "https") {
		return "", "", errors.New("use an HTTPS Git URL or github:owner/repo")
	}
	host, path, hasPath := strings.Cut(authority, "/")
	path, version, pinned := strings.Cut(path, "@")
	if !hasPath || path == "" {
		return "", "", errors.New("specify an HTTPS repository path")
	}
	u, err := url.Parse("https://" + host + "/" + path)
	if err != nil || u.Hostname() == "" || u.User != nil || strings.ContainsAny(host+path, "?#") {
		return "", "", errors.New("use a valid HTTPS URL without credentials, query, or fragment")
	}
	if pinned && version == "" {
		return "", "", errors.New("missing version after @ in Git source")
	}
	return u.String(), version, nil
}

func checkoutGit(ctx context.Context, repo, dst, version, protocol string) (string, error) {
	env := gitEnv(protocol)
	run := func(dir, operation string, args ...string) (string, error) {
		args = append([]string{"-c", "core.hooksPath=" + os.DevNull, "-c", "http.followRedirects=false"}, args...)
		//nolint:gosec // Git is fixed; caller arguments are validated or delimited.
		cmd := exec.CommandContext(ctx, "git", args...)
		cmd.Dir, cmd.Env = dir, env
		// Git diagnostics can contain URLs or arbitrary remote text.
		cmd.Stderr = io.Discard
		out, err := cmd.Output()
		if err != nil {
			if ctx.Err() != nil {
				err = ctx.Err()
			}
			return "", fmt.Errorf("git %s: %w", operation, err)
		}
		return strings.TrimSuffix(string(out), "\n"), nil
	}

	// A full clone brings in tags and commits reachable from advertised refs,
	// without relying on servers accepting requests for arbitrary object IDs.
	if _, err := run("", "clone (check the repository is reachable over HTTPS without authentication)",
		"clone", "--no-local", "--template=", "--no-recurse-submodules", "--no-checkout", "--", repo, dst); err != nil {
		return "", err
	}

	oid := strings.ToLower(version)
	// A full hexadecimal ID is always a commit pin, never a fallback tag name.
	pinnedCommit := gitOID.MatchString(version)
	if !pinnedCommit {
		ref, operation := "HEAD", "find default branch"
		if version != "" {
			ref, operation = "refs/tags/"+version, "find exact tag"
		}
		var err error
		oid, err = run(dst, operation, "show-ref", "--verify", "--hash", "--", ref)
		if err != nil {
			return "", err
		}
		if !gitOID.MatchString(oid) {
			return "", errors.New("ref does not identify a Git object")
		}
	}

	commit, err := run(dst, "resolve commit (check the repository contains the requested commit)",
		"rev-parse", "--verify", "--end-of-options", oid+"^{commit}")
	if err != nil {
		return "", err
	}
	if !gitOID.MatchString(commit) || (pinnedCommit && commit != oid) {
		return "", errors.New("revision does not identify a Git commit")
	}
	if _, err := run(
		dst,
		"checkout commit",
		"checkout",
		"--detach",
		"--no-recurse-submodules",
		commit,
		"--",
	); err != nil {
		return "", err
	}
	if err := os.RemoveAll(filepath.Join(dst, ".git")); err != nil {
		return "", fmt.Errorf("remove Git metadata: %w", err)
	}
	return commit, nil
}

func gitEnv(protocol string) []string {
	// Ignore configuration and environment overrides that can add URL rewrites,
	// credential helpers, filters, or hooks. Hide home-based netrc credentials too.
	env := make([]string, 0)
	for _, entry := range os.Environ() {
		key, _, _ := strings.Cut(entry, "=")
		key = strings.ToUpper(key)
		if strings.HasPrefix(key, "GIT_") {
			continue
		}
		switch key {
		case "HOME", "NETRC", "CURL_HOME", "SSH_ASKPASS":
			continue
		}
		env = append(env, entry)
	}
	return append(env,
		"HOME="+os.DevNull,
		"GIT_CONFIG_GLOBAL="+os.DevNull,
		"GIT_CONFIG_NOSYSTEM=1",
		"GIT_ATTR_NOSYSTEM=1",
		"GIT_NO_REPLACE_OBJECTS=1",
		"GIT_TERMINAL_PROMPT=0",
		"GIT_ALLOW_PROTOCOL="+protocol,
	)
}
