// Package toolsmith exposes the reserved Toolsmith substrate (C8.6).
// Asset reads use the existing resolution chain and never open a store.
package toolsmith

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"strings"

	"github.com/spf13/cobra"

	"github.com/procrastivity/wip/internal/asset"
	"github.com/procrastivity/wip/internal/cliflags"
	"github.com/procrastivity/wip/internal/iostreams"
	"github.com/procrastivity/wip/internal/manifest"
	"github.com/procrastivity/wip/internal/surface"
	"github.com/procrastivity/wip/internal/wiperr"
)

// Command constructs the non-runnable reserved group. Wip has no shape
// documents yet; asset is its only member.
func Command(streams *iostreams.Streams) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "toolsmith",
		Short: "Toolsmith assets and shape documents",
	}
	cmd.AddCommand(assetCommand(streams))
	return cmd
}

func assetCommand(streams *iostreams.Streams) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "asset <name>",
		Short: "print an asset through the override, shipped, and embedded resolution chain",
		Long: "Read an asset-relative name, such as agent-write-guidance.md or " +
			"agent-tracker-setup-guidance.md, without opening a store or contacting a tracker. " +
			"Human output is the exact resolved bytes, with no header or added newline. " +
			"--json emits path, link, resolved_from, sha256, and content; --verbose reports " +
			"the resolution source on stderr. Use manifest --json to discover shipped assets.",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			name := args[0]
			// Resolve joins names to filesystem roots. Validate before that
			// join, including Windows separators even on a Unix host.
			if name == "." || !fs.ValidPath(name) || strings.Contains(name, `\`) {
				return wiperr.New("not-found.asset", fmt.Sprintf("no asset at %q: use an asset-relative name without traversal", name))
			}
			resolved, err := asset.Resolve(name)
			if err != nil {
				return wiperr.New("not-found.asset", fmt.Sprintf("no asset at %q: %v", name, err))
			}
			link, from := resolved.Source.String(), resolved.Path
			if resolved.Source == asset.SourceDefault {
				link = "shipped"
			}
			if resolved.Source == asset.SourceEmbedded {
				from = "embedded"
			}
			flags := cliflags.FromContext(cmd.Context())
			if flags.Verbose {
				if _, err := fmt.Fprintf(streams.Err, "asset: resolved %s via %s (%s)\n", name, link, from); err != nil {
					return err
				}
			}
			if flags.JSON {
				return json.NewEncoder(streams.Out).Encode(struct {
					Path         string `json:"path"`
					Link         string `json:"link"`
					ResolvedFrom string `json:"resolved_from"`
					SHA256       string `json:"sha256"`
					Content      string `json:"content"`
				}{name, link, from, manifest.Checksum(resolved.Bytes()), string(resolved.Bytes())})
			}
			_, err = streams.Out.Write(resolved.Bytes())
			return err
		},
	}
	manifest.SetOutputSchema(cmd, json.RawMessage(`{
		"type":"object",
		"properties":{
			"path":{"type":"string"},
			"link":{"type":"string","enum":["override","shipped","embedded"]},
			"resolved_from":{"type":"string"},
			"sha256":{"type":"string"},
			"content":{"type":"string"}
		},
		"required":["path","link","resolved_from","sha256","content"]
	}`))
	surface.Annotate(cmd, surface.Plumbing)
	return cmd
}
