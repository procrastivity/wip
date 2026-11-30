package sync

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"syscall"
	"time"

	"github.com/procrastivity/wip/internal/store"
	"github.com/procrastivity/wip/internal/tiers"
)

type bootstrapResult struct {
	Directory string `json:"directory"`
	Repo      string `json:"repo,omitempty"`
	State     string `json:"state"`
	Message   string `json:"message"`
}

// bootstrap is an explicit account-wide auto-pairing policy, not a change to
// ordinary init or its configured routes. Only a complete, unique remote match
// may create a binding; existing destinations and opt-out state always win.
func bootstrap(ctx context.Context, actor store.Actor, directories []string, name, server, audience string, progress io.Writer) ([]bootstrapResult, error) {
	path, err := credentialDir()
	if err != nil {
		return nil, err
	}
	// Resume can outlive Amp's ten-second startup wait. Skip overlapping runs
	// instead of starting a second pass or leaving a stale pidfile after a crash.
	lock, err := os.OpenFile(path+".bootstrap.lock", os.O_CREATE|os.O_RDWR|syscall.O_NOFOLLOW, 0o600)
	if err != nil {
		return nil, err
	}
	defer func() { _ = lock.Close() }()
	info, err := lock.Stat()
	if err != nil {
		return nil, err
	}
	owner, ok := info.Sys().(*syscall.Stat_t)
	if !info.Mode().IsRegular() || info.Mode().Perm()&0o077 != 0 || !ok || owner.Uid != uint32(os.Geteuid()) {
		return nil, fmt.Errorf("sync: bootstrap lock must be owner-private")
	}
	if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		if err == syscall.EWOULDBLOCK {
			return []bootstrapResult{{State: "skipped", Message: "Another bootstrap is still running."}}, nil
		}
		return nil, err
	}

	results := make([]bootstrapResult, 0)
	if len(directories) == 0 {
		primary, err := os.Getwd()
		if err != nil {
			return nil, err
		}
		directories = append(directories, primary)
		additional := filepath.Join(filepath.Dir(primary), "repos")
		entries, err := os.ReadDir(additional)
		if err != nil && !os.IsNotExist(err) {
			results = append(results, bootstrapResult{Directory: additional, State: "warning", Message: err.Error()})
		}
		for _, entry := range entries {
			dir := filepath.Join(additional, entry.Name())
			if _, err := os.Stat(filepath.Join(dir, ".git")); err == nil {
				directories = append(directories, dir)
			}
		}
	}
	seen := make(map[string]bool)
	for _, dir := range directories {
		dir, err := filepath.Abs(dir)
		if err != nil {
			return results, err
		}
		if seen[dir] {
			continue
		}
		seen[dir] = true
		_, _ = fmt.Fprintf(progress, "wip bootstrap: %s: initializing and checking pairing\n", dir)
		result := bootstrapResult{Directory: dir}
		s, err := tiers.OpenStore()
		if err == nil {
			var initialized tiers.InitResult
			initialized, err = tiers.Init(ctx, s, actor, dir, "")
			closeErr := s.Close()
			if err == nil {
				err = closeErr
			}
			if err == nil {
				result.Repo = initialized.Repo.ID
				var outcome *OnboardingResult
				outcome, err = bootstrapSync(ctx, initialized.Repo, name, server, audience, progress)
				if outcome != nil {
					result.State, result.Message = outcome.State, outcome.Message
				}
			}
		}
		if err != nil {
			result.State, result.Message = "warning", err.Error()
		}
		_, _ = fmt.Fprintf(progress, "wip bootstrap: %s: %s: %s\n", dir, result.State, result.Message)
		results = append(results, result)
	}
	return results, nil
}

func bootstrapSync(ctx context.Context, repo store.Repo, name, server, audience string, progress io.Writer) (*OnboardingResult, error) {
	s, err := tiers.OpenStore()
	if err != nil {
		return nil, err
	}
	status, err := s.ExchangeStatus(ctx, repo.ID)
	var held bool
	var generation string
	if err == nil {
		held, err = s.ExchangeOnboardingHeld(ctx, repo.ID)
	}
	if err == nil {
		generation, err = s.ExchangeConnectionGeneration(ctx, name)
	}
	closeErr := s.Close()
	if err == nil {
		err = closeErr
	}
	if err != nil {
		return nil, err
	}
	if held || status.Paired && !status.Active {
		return &OnboardingResult{State: "local", Message: "Retained explicit pause/connection-forget hold; no login, pairing or sync attempted."}, nil
	}
	if status.Paired {
		return onboardingRun(ctx, repo.ID, &OnboardingResult{Binding: &status.Binding})
	}
	pending, err := readPendingCreation(repo.ID)
	if err != nil {
		return nil, err
	}
	if pending != nil {
		return nil, fmt.Errorf("pending creation retained; reconcile it with interactive wip init")
	}
	if repo.RemoteURL == "" {
		return &OnboardingResult{State: "local", Message: "No remote identity; local initialization succeeded."}, nil
	}
	selected, err := selectInitial(name, server, repo.RemoteURL)
	if err != nil {
		return nil, err
	}
	registry, err := loadRegistry()
	if err != nil {
		return nil, err
	}
	saved, exists := registry.Connections[name]
	if exists {
		if saved.Provider != "amp" || saved.LoggedOut || audience != "" && saved.Audience != audience {
			return nil, fmt.Errorf("retained saved connection; bootstrap will not replace its provider/audience or undo logout")
		}
	} else {
		loginCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
		err := loginAmp(loginCtx, name, selected.Server, audience, false, progress)
		cancel()
		if err != nil {
			return nil, err
		}
	}
	lookup, cancel := context.WithTimeout(ctx, 30*time.Second)
	groups, err := discoverRepos(lookup, selected)
	cancel()
	if err != nil {
		return nil, fmt.Errorf("repository lookup incomplete: %w", err)
	}
	selected, err = selectInitial(name, server, repo.RemoteURL)
	if err != nil {
		return nil, err
	}
	candidates, err := matchingCandidates(selected, groups, repo.RemoteURL, "")
	if err != nil {
		return nil, err
	}
	if len(candidates) != 1 {
		return nil, fmt.Errorf("local initialization succeeded; found %d matching Repos across the account; choose a destination with interactive wip init", len(candidates))
	}
	return onboardingPair(ctx, repo, candidates[0], true, &pairGeneration{Repo: status.Generation, Connection: generation})
}
