package localtransfer

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
)

const recoverySeal = "wip-recovery-v1.sha256"

// Backup captures the entire frozen store, without opening or migrating the
// original. Only the normalized database and its sibling blobs are retained.
func Backup(ctx context.Context, source, out string) error {
	source, err := physicalDB(source)
	if err != nil {
		return err
	}
	return publishStore(out, filepath.Dir(source), func(stage string) error {
		if _, err := Capture(ctx, source, stage); err != nil {
			return err
		}
		path := filepath.Join(stage, "wip.db")
		if err := verifySpills(ctx, path); err != nil {
			return err
		}
		digest, err := Fingerprint(path)
		if err != nil {
			return err
		}
		return writePrivate(filepath.Join(filepath.Dir(stage), recoverySeal), []byte(digest+"\n"))
	})
}

// Restore never opens the retained database. Compare the actual staged bytes
// against the seal before making a working database available.
func Restore(snapshot, out string) error {
	if snapshot == "" {
		return fmt.Errorf("recovery: specify a snapshot directory")
	}
	seal := filepath.Join(snapshot, recoverySeal)
	const sealSize = 2*sha256.Size + 1 // hex digest and newline
	if info, err := os.Lstat(seal); err != nil || !info.Mode().IsRegular() || info.Size() != sealSize {
		return fmt.Errorf("recovery: missing or invalid snapshot seal at %s", seal)
	}
	want, err := os.ReadFile(seal)
	if err != nil {
		return err
	}
	source := filepath.Join(snapshot, "wip.db")
	if _, err := os.Lstat(source + "-wal"); !os.IsNotExist(err) {
		return fmt.Errorf("recovery: expected a frozen snapshot without a WAL")
	}
	return publishStore(out, snapshot, func(stage string) error {
		if err := os.Mkdir(stage, 0o700); err != nil {
			return err
		}
		path := filepath.Join(stage, "wip.db")
		if err := copyFile(source, path); err != nil {
			return err
		}
		if err := copyBlobs(filepath.Join(snapshot, "blobs"), filepath.Join(stage, "blobs")); err != nil {
			return err
		}
		got, err := Fingerprint(path)
		if err != nil {
			return err
		}
		if got+"\n" != string(want) {
			return fmt.Errorf("recovery: snapshot database or blobs changed since capture")
		}
		return nil
	})
}

// Reserve a new directory exclusively. Publish wip.db last, so interruption
// during a copy cannot leave a database pointing at a partial blob set.
func publishStore(out, protected string, prepare func(string) error) error {
	out, err := filepath.Abs(out)
	if err != nil {
		return err
	}
	parent, err := filepath.EvalSymlinks(filepath.Dir(out))
	if err != nil {
		return err
	}
	protected, err = filepath.Abs(protected)
	if err != nil {
		return err
	}
	protected, err = filepath.EvalSymlinks(protected)
	if err != nil {
		return err
	}
	out = filepath.Join(parent, filepath.Base(out))
	if rel, err := filepath.Rel(protected, out); err == nil && filepath.IsLocal(rel) {
		return fmt.Errorf("recovery: choose an output outside %s", protected)
	}
	if err := os.Mkdir(out, 0o700); err != nil {
		return err
	}
	complete := false
	defer func() {
		if !complete {
			_ = os.RemoveAll(out)
		}
	}()
	stage := filepath.Join(out, ".partial")
	if err := prepare(stage); err != nil {
		return err
	}
	if err := os.Rename(filepath.Join(stage, "blobs"), filepath.Join(out, "blobs")); err != nil && !os.IsNotExist(err) {
		return err
	}
	pending := filepath.Join(out, ".pending.db")
	if err := os.Rename(filepath.Join(stage, "wip.db"), pending); err != nil {
		return err
	}
	if err := os.RemoveAll(stage); err != nil {
		return err
	}
	if err := os.Rename(pending, filepath.Join(out, "wip.db")); err != nil {
		return err
	}
	complete = true
	return nil
}

// SQLite integrity_check cannot see a missing or corrupt external segment.
// Check every reference, including historical rows, without loading large logs
// into memory or following a path outside the copied flat blob directory.
func verifySpills(ctx context.Context, path string) error {
	u := url.URL{Scheme: "file", Path: path}
	db, err := sql.Open("sqlite", u.String()+"?mode=ro&immutable=1")
	if err != nil {
		return err
	}
	defer func() { _ = db.Close() }()
	rows, err := db.QueryContext(ctx, `SELECT blob_ref, byte_len, sha256 FROM content WHERE blob_ref IS NOT NULL`)
	if err != nil {
		return fmt.Errorf("recovery: read Wip content: %w", err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var ref, digest string
		var size int64
		if err := rows.Scan(&ref, &size, &digest); err != nil {
			return err
		}
		if !filepath.IsLocal(ref) || filepath.Base(ref) != ref {
			return fmt.Errorf("recovery: invalid blob reference %q", ref)
		}
		f, err := os.Open(filepath.Join(filepath.Dir(path), "blobs", ref))
		if err != nil {
			return err
		}
		h := sha256.New()
		n, err := io.Copy(h, f)
		_ = f.Close()
		if err != nil {
			return err
		}
		if n != size || hex.EncodeToString(h.Sum(nil)) != digest {
			return fmt.Errorf("recovery: blob %s does not match its recorded length or SHA-256", ref)
		}
	}
	return rows.Err()
}
