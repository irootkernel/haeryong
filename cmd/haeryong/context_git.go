package main

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"haeryong.local/haeryong/internal/contextrefs"
)

func gitRef(kind, canonical string) string {
	return fmt.Sprintf("aq:git:%s:%x", kind, sha256.Sum256([]byte(canonical)))
}

func gitContextRefs(ctx context.Context, cwd string) (contextrefs.Refs, error) {
	env := append(contextrefs.WithoutEnv(environFor(ctx)), "LC_ALL=C", "GIT_OPTIONAL_LOCKS=0", "GIT_TERMINAL_PROMPT=0")
	git := func(args ...string) (string, cmdExecResult) {
		res := runCommandCtx(ctx, cwd, env, nil, "git", args...)
		return strings.TrimSuffix(string(res.Stdout), "\n"), res
	}
	inside, res := git("rev-parse", "--is-inside-work-tree")
	if res.Err != nil {
		if res.ExitCode > 0 && strings.HasPrefix(string(res.Stderr), "fatal: detected dubious ownership") {
			return nil, errors.New("Git refused the checkout due to dubious ownership")
		}
		if res.ExitCode > 0 && strings.HasPrefix(string(res.Stderr), "fatal: not a git repository") && !hasGitMarkers(ctx, cwd) {
			if _, cfgRes := git("config", "--list", "--null"); cfgRes.Err == nil {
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
		path, pathRes := git("rev-parse", "--path-format=absolute", item.flag)
		if pathRes.Err != nil || !filepath.IsAbs(path) {
			return nil, errors.New("Git could not identify the " + item.kind + " directory")
		}
		canonical, err := realpathCtx(ctx, path)
		if err != nil {
			return nil, errors.New("Git " + item.kind + " directory is unavailable")
		}
		refs = append(refs, gitRef(item.kind, canonical))
	}
	return refs, nil
}

// A broken repository or an explicit Git override is an error, even when Git
// reports the same fatal status it uses for discovery outside a worktree.
func hasGitMarkers(ctx context.Context, cwd string) bool {
	fsys := fsFor(ctx)
	lookup := envLookupFor(ctx)
	for _, key := range []string{"GIT_DIR", "GIT_WORK_TREE", "GIT_COMMON_DIR"} {
		if v, _ := lookup(key); v != "" {
			return true
		}
	}
	for dir := cwd; ; dir = filepath.Dir(dir) {
		if _, err := fsys.Lstat(filepath.Join(dir, ".git")); !errors.Is(err, os.ErrNotExist) {
			return true
		}
		bare := true
		for _, name := range []string{"HEAD", "objects", "refs"} {
			switch _, err := fsys.Lstat(filepath.Join(dir, name)); {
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
