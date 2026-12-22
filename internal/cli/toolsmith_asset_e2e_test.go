package cli_test

import (
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/procrastivity/wip/internal/manifest"
)

func TestToolsmithAsset_GuidanceWithoutStore(t *testing.T) {
	dir := t.TempDir()
	env := []string{
		"HOME=" + dir,
		"XDG_CONFIG_HOME=" + filepath.Join(dir, "config"),
		"XDG_DATA_HOME=" + filepath.Join(dir, "data"),
		"WIP_DB_PATH=" + filepath.Join(dir, "store", "wip.db"),
	}
	for _, tc := range []struct {
		name string
		want []string
		omit []string
	}{
		{"agent-write-guidance.md", []string{
			"Inspection through nonmutating commands does not require a Dispatch or refresh",
			"An isolated finding request does not authorize starting, selecting, or finishing work",
			"wip plumbing toolsmith asset agent-tracker-setup-guidance.md",
			"unless the user asked for it in the current turn",
		}, []string{"Configuring a tracker takes six commands", "WIP_GITLAB_TOKEN", "LINEAR_API_KEY"}},
		{"agent-tracker-setup-guidance.md", []string{
			"Configuring a tracker takes six commands",
			"wip plumbing toolsmith asset agent-write-guidance.md",
			"`wip plumbing outbox backend <name>`",
			"`github`, `gitlab` and `linear`",
			"is for Linear only; GitHub and GitLab",
			"`wip plumbing outbox project <project-uuid>` is optional and Linear-only",
			"`WIP_GITLAB_TOKEN`, `GITLAB_TOKEN`, then",
			"`WIP_GITHUB_TOKEN`, `GH_TOKEN`,",
			"`WIP_LINEAR_TOKEN`, `LINEAR_API_KEY`",
			"under the write guidance's current-turn approval rule",
		}, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := runInDir(t, dir, env, "plumbing", "toolsmith", "asset", tc.name)
			if r.exitCode != 0 || r.stderr != "" {
				t.Fatalf("asset: %+v", r)
			}
			for _, want := range tc.want {
				if !strings.Contains(r.stdout, want) {
					t.Errorf("guidance missing %q", want)
				}
			}
			for _, omit := range tc.omit {
				if strings.Contains(r.stdout, omit) {
					t.Errorf("ordinary guidance includes setup detail %q", omit)
				}
			}
		})
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("guidance created files outside a repository: %v", entries)
	}
}

func TestToolsmithAsset_LiveResolution(t *testing.T) {
	// Copy the built binary into the installed layout so this covers the
	// shipped-default link as well as embedded and live user overrides.
	prefix := t.TempDir()
	exe := filepath.Join(prefix, "bin", "wip")
	share := filepath.Join(prefix, "share", "wip", "assets")
	config := filepath.Join(prefix, "config")
	for _, dir := range []string{filepath.Dir(exe), share, filepath.Join(config, "wip")} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	data, err := os.ReadFile(binPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(exe, data, 0o755); err != nil {
		t.Fatal(err)
	}
	// runInDir uses binPath; restore it before any other test executes.
	previous := binPath
	binPath = exe
	t.Cleanup(func() { binPath = previous })
	env := []string{"XDG_CONFIG_HOME=" + config, "WIP_DB_PATH=" + filepath.Join(prefix, "absent", "store.db")}
	for _, name := range []string{"agent-write-guidance.md", "agent-tracker-setup-guidance.md"} {
		args := []string{"plumbing", "toolsmith", "asset", name, "--json", "--verbose"}
		check := func(link, content string) {
			t.Helper()
			r := run(t, env, args...)
			if r.exitCode != 0 {
				t.Fatalf("asset: %+v", r)
			}
			got := mustJSON[struct {
				Path         string `json:"path"`
				Link         string `json:"link"`
				ResolvedFrom string `json:"resolved_from"`
				SHA256       string `json:"sha256"`
				Content      string `json:"content"`
			}](t, r.stdout)
			if got.Path != name || got.Link != link || got.ResolvedFrom == "" || !strings.Contains(r.stderr, link) {
				t.Fatalf("wrong resolution: %+v stderr=%q", got, r.stderr)
			}
			if content != "" && got.Content != content {
				t.Fatalf("content = %q, want exact bytes %q", got.Content, content)
			}
			if got.SHA256 != fmt.Sprintf("%x", sha256.Sum256([]byte(got.Content))) {
				t.Fatal("checksum does not describe returned content")
			}
		}
		check("embedded", "")
		if err := os.WriteFile(filepath.Join(share, name), []byte("shipped "+name), 0o644); err != nil {
			t.Fatal(err)
		}
		check("shipped", "shipped "+name)
		override := filepath.Join(config, "wip", name)
		for _, body := range []string{"override one " + name, "override two " + name} {
			if err := os.WriteFile(override, []byte(body), 0o644); err != nil {
				t.Fatal(err)
			}
			check("override", body)
			human := run(t, env, "plumbing", "toolsmith", "asset", name)
			if human.exitCode != 0 || human.stdout != body || human.stderr != "" {
				t.Fatalf("human output must preserve bytes without a header/newline: %+v", human)
			}
		}
		if err := os.Remove(override); err != nil {
			t.Fatal(err)
		}
		// A directory cannot be read as an override file. Preserve the
		// resolver's existing fallback rather than add fail-closed behavior.
		if err := os.Mkdir(override, 0o755); err != nil {
			t.Fatal(err)
		}
		check("shipped", "shipped "+name)
	}
}

func TestToolsmithAsset_InvalidNamesAndArguments(t *testing.T) {
	dir := t.TempDir()
	env := []string{"XDG_CONFIG_HOME=" + dir, "WIP_DB_PATH=" + filepath.Join(dir, "missing.db")}
	// A traversal must refuse an existing file, not merely fail to find
	// a nonexistent one. Resolve joins override names beneath dir/wip.
	if err := os.Mkdir(filepath.Join(dir, "wip"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "outside.md"), []byte("not an asset"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"missing.md", "../outside.md", "/etc/passwd", `..\outside.md`} {
		r := runInDir(t, dir, env, "plumbing", "toolsmith", "asset", name, "--json")
		if r.exitCode != 1 || r.stdout != "" || !strings.Contains(r.stderr, `"code":"not-found.asset"`) {
			t.Errorf("asset %q: %+v", name, r)
		}
	}
	for _, args := range [][]string{
		{"plumbing", "toolsmith", "asset"},
		{"plumbing", "toolsmith", "asset", "agent-write-guidance.md", "extra"},
	} {
		if r := runInDir(t, dir, env, args...); r.exitCode != 2 || r.stdout != "" {
			t.Errorf("bad arguments %v: %+v", args, r)
		}
	}
}

func TestToolsmithAsset_Manifest(t *testing.T) {
	r := run(t, []string{"XDG_CONFIG_HOME=" + t.TempDir()}, "manifest", "--json")
	if r.exitCode != 0 {
		t.Fatalf("manifest: %+v", r)
	}
	m := mustJSON[manifest.Manifest](t, r.stdout)
	found := false
	for _, v := range m.Verbs {
		if v.Name == "plumbing toolsmith asset" {
			found = true
			if v.Usage != "<name>" || v.Kind != "plumbing" || len(v.OutputSchema) == 0 {
				t.Errorf("asset has incomplete manifest contract: %+v", v)
			}
		} else if strings.HasPrefix(v.Name, "plumbing toolsmith") {
			t.Errorf("unexpected reserved-group verb %q", v.Name)
		}
	}
	if !found {
		t.Error("manifest omits grouped asset verb")
	}
	for _, name := range []string{"agent-write-guidance.md", "agent-tracker-setup-guidance.md"} {
		found = false
		for _, a := range m.Assets {
			if a.Path == name {
				found = true
			}
		}
		if !found {
			t.Errorf("manifest omits shipped guidance asset %q", name)
		}
	}
}
