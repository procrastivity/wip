package tiers

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"unicode"

	"github.com/procrastivity/wip/internal/store"
)

// WorktreeLiveness answers, read-only, which of wip's recorded linked
// Worktrees for one Clone git no longer has. `wip status` uses it to treat
// attention rows of deleted worktrees as gone without writing anything (D67:
// read verbs repair nothing); `wip plumbing clone prune` uses the same answer
// to decide which Worktrees to detach.
type WorktreeLiveness struct {
	// Known is false when the check could not run: the Clone's
	// git-common-dir is not on disk, or git failed. Callers must then treat
	// every Worktree as "liveness unknown", never as gone.
	Known bool
	// Gone holds the IDs of recorded linked Worktrees that git no longer
	// lists, or lists as prunable. The main worktree (empty Name) is never
	// in it. Empty, never nil, when Known is true.
	Gone map[string]bool
	// Reason says why Known is false, for diagnostics. Empty when Known.
	Reason string
}

// IsGone reports whether the Worktree with this ID is known to be deleted.
// It is false whenever the check could not run.
func (l WorktreeLiveness) IsGone(worktreeID string) bool {
	return l.Known && l.Gone[worktreeID]
}

// GoneWorktrees compares clone's recorded Worktrees against
// `git worktree list` of its git-common-dir. A linked Worktree is gone when
// git no longer lists it, or lists it as prunable (its directory was deleted
// without `git worktree remove`). A locked worktree whose directory is
// offline is not gone: git keeps it on purpose.
//
// Names are derived on CurrentWorktreeName's basis (the basename of the
// worktree's own git-dir, `<common>/worktrees/<name>`), which is not always
// the basename of the worktree's path: git appends a number when two
// worktree paths share a basename. They are read from git's admin entries
// (each `<common>/worktrees/<name>/gitdir` file names the worktree's .git),
// not by running git inside each worktree: a worktree's own .git file can
// be wrong (copied from another worktree), and GIT_DIR in the environment
// (a git hook) would make every worktree resolve to one name, so all the
// others would look gone.
//
// When a live-looking worktree cannot be named unambiguously (two admin
// entries point at one path, or a recorded worktree's admin entry has an
// unreadable gitdir file), the result is Known=false: a false "gone" makes
// `clone prune` detach a live worktree.
//
// The caller must pass only a Clone that lives on this host: the clones
// table carries no location, and another host's path can exist here too.
//
// The error result is for store and context failures only. A git failure
// or a missing git-common-dir is a Known=false result with a nil error.
func GoneWorktrees(ctx context.Context, v store.View, clone store.Clone) (WorktreeLiveness, error) {
	if info, err := os.Stat(clone.GitCommonDir); err != nil || !info.IsDir() {
		return WorktreeLiveness{Reason: fmt.Sprintf("git common dir %s is not on disk", clone.GitCommonDir)}, nil
	}
	live, unreadable, err := liveWorktreeNames(ctx, clone.GitCommonDir)
	if err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return WorktreeLiveness{}, ctxErr
		}
		return WorktreeLiveness{Reason: err.Error()}, nil
	}
	recorded, err := v.WorktreesOfClone(ctx, clone.ID)
	if err != nil {
		return WorktreeLiveness{}, err
	}
	gone := map[string]bool{}
	for _, w := range recorded {
		if w.Name == "" {
			continue // the main worktree is the Clone itself; never gone here
		}
		if live[w.Name] {
			continue
		}
		if why, ok := unreadable[w.Name]; ok {
			// git leaves such an entry out of its list, but the worktree
			// itself may still work: do not guess.
			return WorktreeLiveness{Reason: fmt.Sprintf("worktree %q: %s", w.Name, why)}, nil
		}
		gone[w.ID] = true
	}
	return WorktreeLiveness{Known: true, Gone: gone}, nil
}

// liveWorktreeNames returns the names (CurrentWorktreeName's basis) of the
// linked worktrees git still has for commonDir. Prunable entries are left
// out; so is the main worktree, which git always lists first. unreadable
// maps the name of each admin entry whose gitdir file cannot be read to
// why; git does not list such entries at all.
func liveWorktreeNames(ctx context.Context, commonDir string) (live map[string]bool, unreadable map[string]string, err error) {
	// --git-dir names the repository: git must not discover it. A common
	// dir that fails git's repository check (truncated HEAD, missing
	// refs/) would otherwise make git search upward and answer for a
	// parent repository, which lists none of this Clone's worktrees. With
	// --git-dir, git fails instead. It also passes safe.bareRepository=
	// explicit, which refuses discovery from inside a bare repository.
	out, err := runGitClean(ctx, commonDir, "--git-dir="+commonDir, "worktree", "list", "--porcelain", "-z")
	if err != nil {
		if strings.Contains(err.Error(), "unknown switch `z'") {
			// git before 2.36 has no -z here. Paths in the non -z output
			// can be quoted or split by a newline: do not parse it.
			return nil, nil, fmt.Errorf("worktree liveness needs git 2.36 or later (git worktree list -z): %w", err)
		}
		return nil, nil, err
	}
	entries := parseWorktreePorcelain(out)
	if len(entries) == 0 {
		return nil, nil, fmt.Errorf("git worktree list in %s: no worktrees listed", commonDir)
	}
	// git lists the main worktree first: the common dir itself when it is
	// bare (or not named .git), else the directory that holds it as .git.
	// Anything else means git answered for another repository.
	if want, main := resolvePath(commonDir), entries[0].Path; resolvePath(main) != want &&
		resolvePath(filepath.Join(main, ".git")) != want {
		return nil, nil, fmt.Errorf("git worktree list for %s: main worktree %s is not this repository's", commonDir, main)
	}
	admin, unreadable, err := readWorktreeAdmin(commonDir)
	if err != nil {
		return nil, nil, err
	}
	live = map[string]bool{}
	for _, e := range entries[1:] {
		if e.Bare || e.Prunable {
			continue
		}
		// A locked worktree may be offline (removable media), so its
		// directory need not exist: the admin entry still names it.
		names := admin[resolvePath(e.Path)]
		switch len(names) {
		case 0:
			return nil, nil, fmt.Errorf("name worktree %s: no entry under %s points at it",
				e.Path, filepath.Join(commonDir, "worktrees"))
		case 1:
			live[names[0]] = true
		default:
			return nil, nil, fmt.Errorf("name worktree %s: entries %s under %s all point at it",
				e.Path, strings.Join(names, ", "), filepath.Join(commonDir, "worktrees"))
		}
	}
	return live, unreadable, nil
}

// readWorktreeAdmin reads every `<commonDir>/worktrees/<name>/gitdir`
// file. admin maps each worktree path (the gitdir file's path less its
// trailing "/.git", resolved as git resolves it) to the names of the
// entries that point at it; more than one name is ambiguous. unreadable
// maps the name of each entry whose gitdir file cannot be read to why.
func readWorktreeAdmin(commonDir string) (admin map[string][]string, unreadable map[string]string, err error) {
	// Resolve the common dir first: a relative gitdir climbs out of the
	// entry with "..", which must walk the real directories, not the
	// names of a symlinked path to them.
	root := filepath.Join(resolvePath(commonDir), "worktrees")
	admin = map[string][]string{}
	unreadable = map[string]string{}
	dirents, err := os.ReadDir(root)
	if errors.Is(err, fs.ErrNotExist) {
		return admin, unreadable, nil // no linked worktrees
	}
	if err != nil {
		return nil, nil, fmt.Errorf("read worktree entries: %w", err)
	}
	for _, d := range dirents {
		if !d.IsDir() {
			continue
		}
		name := d.Name()
		raw, err := os.ReadFile(filepath.Join(root, name, "gitdir"))
		if err != nil {
			unreadable[name] = fmt.Sprintf("cannot read its gitdir file: %v", err)
			continue
		}
		// git's get_linked_worktree: trim trailing whitespace, strip a
		// trailing "/.git", and resolve a relative path against the entry.
		p := strings.TrimSuffix(strings.TrimRightFunc(string(raw), unicode.IsSpace), "/.git")
		if p == "" {
			unreadable[name] = "its gitdir file is empty"
			continue
		}
		if !filepath.IsAbs(p) {
			p = filepath.Join(root, name, p)
		}
		key := resolvePath(p)
		admin[key] = append(admin[key], name)
	}
	return admin, unreadable, nil
}

// resolvePath cleans p and resolves symlinks in the longest prefix of it
// that exists, like git's strbuf_realpath_forgiving. Porcelain paths and
// gitdir paths then compare equal even when one of them went through a
// symlink and the worktree directory itself is missing (locked offline).
func resolvePath(p string) string {
	p = filepath.Clean(p)
	if r, err := filepath.EvalSymlinks(p); err == nil {
		return r
	}
	parent := filepath.Dir(p)
	if parent == p {
		return p
	}
	return filepath.Join(resolvePath(parent), filepath.Base(p))
}

// repoEnvVars are the variables that point git at a repository, or at
// parts of one, other than the one it would discover from its working
// directory. git exports some of them to hooks (GIT_DIR, GIT_INDEX_FILE,
// GIT_PREFIX, ...), so a wip run from a hook inherits them. The list is
// `git rev-parse --local-env-vars` (the set git itself clears before it
// works in another repository, as for submodules) plus GIT_NAMESPACE.
// Variables that only limit discovery (GIT_CEILING_DIRECTORIES,
// GIT_DISCOVERY_ACROSS_FILESYSTEM) and user-level settings (HOME,
// GIT_CONFIG_GLOBAL, GIT_CONFIG_NOSYSTEM) are kept: they cannot redirect
// git to another repository, and tests and users rely on them.
var repoEnvVars = map[string]bool{
	"GIT_ALTERNATE_OBJECT_DIRECTORIES": true,
	"GIT_CONFIG":                       true,
	"GIT_CONFIG_PARAMETERS":            true,
	"GIT_CONFIG_COUNT":                 true,
	"GIT_OBJECT_DIRECTORY":             true,
	"GIT_DIR":                          true,
	"GIT_WORK_TREE":                    true,
	"GIT_IMPLICIT_WORK_TREE":           true,
	"GIT_GRAFT_FILE":                   true,
	"GIT_INDEX_FILE":                   true,
	"GIT_NO_REPLACE_OBJECTS":           true,
	"GIT_REPLACE_REF_BASE":             true,
	"GIT_PREFIX":                       true,
	"GIT_SHALLOW_FILE":                 true,
	"GIT_COMMON_DIR":                   true,
	"GIT_NAMESPACE":                    true,
}

// runGitClean is runGit with repoEnvVars removed from the environment, so
// only the arguments (such as --git-dir) can point git at a repository.
func runGitClean(ctx context.Context, dir string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Dir = dir
	for _, kv := range os.Environ() {
		if name, _, _ := strings.Cut(kv, "="); !repoEnvVars[name] {
			cmd.Env = append(cmd.Env, kv)
		}
	}
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("git %s: %w: %s", strings.Join(args, " "), err, strings.TrimSpace(stderr.String()))
	}
	return strings.TrimSpace(stdout.String()), nil
}

// porcelainWorktree is one record of `git worktree list --porcelain -z`.
type porcelainWorktree struct {
	Path     string
	Bare     bool
	Locked   bool
	Prunable bool
}

// parseWorktreePorcelain parses `git worktree list --porcelain -z`: each
// attribute ends with NUL, and an empty attribute ends a record. Attributes
// this check does not need (HEAD, branch, detached) are skipped.
func parseWorktreePorcelain(out string) []porcelainWorktree {
	var list []porcelainWorktree
	inRecord := false
	for _, field := range strings.Split(out, "\x00") {
		switch {
		case field == "":
			inRecord = false
		case strings.HasPrefix(field, "worktree "):
			list = append(list, porcelainWorktree{Path: strings.TrimPrefix(field, "worktree ")})
			inRecord = true
		case !inRecord:
			// An attribute outside a record: ignore it.
		case field == "bare":
			list[len(list)-1].Bare = true
		case field == "locked" || strings.HasPrefix(field, "locked "):
			list[len(list)-1].Locked = true
		case field == "prunable" || strings.HasPrefix(field, "prunable "):
			list[len(list)-1].Prunable = true
		}
	}
	return list
}
