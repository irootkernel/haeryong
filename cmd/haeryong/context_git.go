package main

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"haeryong.local/haeryong/internal/contextrefs"
)

func gitRef(kind, canonical string) string {
	return fmt.Sprintf("aq:git:%s:%x", kind, sha256.Sum256([]byte(canonical)))
}

func gitContextRefs(ctx context.Context, cwd string) (contextrefs.Refs, error) {
	env := append(contextrefs.WithoutEnv(os.Environ()), "LC_ALL=C", "GIT_OPTIONAL_LOCKS=0", "GIT_TERMINAL_PROMPT=0")
	git := func(args ...string) (string, error) {
		cmd := exec.CommandContext(ctx, "git", args...)
		cmd.Dir, cmd.Env = cwd, env
		out, err := cmd.Output()
		return strings.TrimSuffix(string(out), "\n"), err
	}
	inside, err := git("rev-parse", "--is-inside-work-tree")
	if err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) && strings.HasPrefix(string(exit.Stderr), "fatal: detected dubious ownership") {
			return nil, errors.New("Git refused the checkout due to dubious ownership")
		}
		if errors.As(err, &exit) && strings.HasPrefix(string(exit.Stderr), "fatal: not a git repository") && !hasGitMarkers(cwd) {
			if _, err = git("config", "--list", "--null"); err == nil {
				return contextrefs.Refs{}, nil
			}
		}
		return nil, errors.New("Git checkout discovery failed")
	}
	if inside == "false" {
		return contextrefs.Refs{}, nil
	}
	if inside != "true" {
		return nil, errors.New("Git returned an invalid worktree status")
	}
	refs := contextrefs.Refs{}
	for _, item := range []struct{ flag, kind string }{
		{"--git-common-dir", "repo"}, {"--show-toplevel", "worktree"},
	} {
		path, err := git("rev-parse", "--path-format=absolute", item.flag)
		if err != nil || !filepath.IsAbs(path) {
			return nil, errors.New("Git could not identify the " + item.kind + " directory")
		}
		canonical, err := gitRealpath(path)
		if err != nil {
			return nil, errors.New("Git " + item.kind + " directory is unavailable")
		}
		refs = append(refs, gitRef(item.kind, canonical))
	}
	return refs, nil
}

// A broken repository or an explicit Git override is an error, even when Git
// reports the same fatal status it uses for discovery outside a worktree.
func hasGitMarkers(cwd string) bool {
	for _, key := range []string{"GIT_DIR", "GIT_WORK_TREE", "GIT_COMMON_DIR"} {
		if os.Getenv(key) != "" {
			return true
		}
	}
	for dir := cwd; ; dir = filepath.Dir(dir) {
		if _, err := os.Lstat(filepath.Join(dir, ".git")); !errors.Is(err, os.ErrNotExist) {
			return true
		}
		bare := true
		for _, name := range []string{"HEAD", "objects", "refs"} {
			switch _, err := os.Lstat(filepath.Join(dir, name)); {
			case errors.Is(err, os.ErrNotExist):
				bare = false
			case err != nil:
				return true
			}
		}
		if bare {
			return true
		}
		if filepath.Dir(dir) == dir {
			return false
		}
	}
}
