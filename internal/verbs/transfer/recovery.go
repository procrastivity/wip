package transfer

import (
	"path/filepath"

	"github.com/spf13/cobra"

	"github.com/procrastivity/wip/internal/iostreams"
	"github.com/procrastivity/wip/internal/localtransfer"
)

// RecoveryCommand operates on whole local stores, never selected work.
func RecoveryCommand(streams *iostreams.Streams) *cobra.Command {
	cmd := &cobra.Command{Use: "recovery", Short: "back up or restore a complete local store offline"}
	var source, snapshot, destination string
	backup := &cobra.Command{
		Use: "backup", Short: "retain a frozen database and sibling blobs (stop writers and cleanup during capture)", Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if err := localtransfer.Backup(cmd.Context(), source, snapshot); err != nil {
				return invalid(err)
			}
			return render(cmd, streams, "Keep this private snapshot intact. Restore to a new directory before use:", map[string]string{"snapshot": snapshot})
		},
	}
	backup.Flags().StringVar(&source, "source-db", "", "existing frozen Wip database")
	backup.Flags().StringVar(&snapshot, "out", "", "new snapshot directory")
	require(backup, "source-db", "out")
	restore := &cobra.Command{
		Use: "restore", Short: "verify a retained snapshot and restore into a new directory", Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if err := localtransfer.Restore(snapshot, destination); err != nil {
				return invalid(err)
			}
			return render(cmd, streams, "Restored offline. Review bindings and queued work before connecting:", map[string]string{"database": filepath.Join(destination, "wip.db")})
		},
	}
	restore.Flags().StringVar(&snapshot, "snapshot", "", "intact recovery snapshot directory")
	restore.Flags().StringVar(&destination, "out", "", "new working directory")
	require(restore, "snapshot", "out")
	cmd.AddCommand(backup, restore)
	annotate(cmd)
	return cmd
}
