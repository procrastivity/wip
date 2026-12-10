package tiers

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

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
// worktree paths share a basename.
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
	live, err := liveWorktreeNames(ctx, clone.GitCommonDir)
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
		if !live[w.Name] {
			gone[w.ID] = true
		}
	}
	return WorktreeLiveness{Known: true, Gone: gone}, nil
}

// liveWorktreeNames returns the names (CurrentWorktreeName's basis) of the
// linked worktrees git still has for commonDir. Prunable entries are left
// out; so is the main worktree, which git always lists first.
func liveWorktreeNames(ctx context.Context, commonDir string) (map[string]bool, error) {
	out, err := runGit(ctx, commonDir, "worktree", "list", "--porcelain", "-z")
	if err != nil {
		return nil, err
	}
	entries := parseWorktreePorcelain(out)
	if len(entries) == 0 {
		return nil, fmt.Errorf("git worktree list in %s: no worktrees listed", commonDir)
	}
	live := map[string]bool{}
	for _, e := range entries[1:] {
		if e.Bare || e.Prunable {
			continue
		}
		name, err := CurrentWorktreeName(ctx, e.Path, commonDir)
		if err != nil {
			if !e.Locked {
				return nil, fmt.Errorf("name worktree %s: %w", e.Path, err)
			}
			// A locked worktree may be offline (removable media): its
			// directory is missing, so git cannot run inside it.
			name, err = adminWorktreeName(commonDir, e.Path)
			if err != nil {
				return nil, err
			}
		}
		if name != "" {
			live[name] = true
		}
	}
	return live, nil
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

// adminWorktreeName finds the `<commonDir>/worktrees/<name>` entry whose
// gitdir file points at path/.git. git built the porcelain path from that
// same file, so this names a worktree whose directory is not on disk.
func adminWorktreeName(commonDir, path string) (string, error) {
	admin := filepath.Join(commonDir, "worktrees")
	dirents, err := os.ReadDir(admin)
	if err != nil {
		return "", fmt.Errorf("name worktree %s: %w", path, err)
	}
	want := filepath.Clean(filepath.Join(path, ".git"))
	for _, d := range dirents {
		if !d.IsDir() {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(admin, d.Name(), "gitdir"))
		if err != nil {
			continue
		}
		got := strings.TrimSpace(string(raw))
		if !filepath.IsAbs(got) {
			got = filepath.Join(admin, d.Name(), got)
		}
		if filepath.Clean(got) == want {
			return d.Name(), nil
		}
	}
	return "", fmt.Errorf("name worktree %s: no entry under %s points at it", path, admin)
}
