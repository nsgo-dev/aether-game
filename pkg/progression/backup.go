//go:build !js

package progression

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
)

// ErrBackupUnsupported is returned by BackupTo on a backend without online snapshots (PostgreSQL: use pg_dump or the provider's snapshots instead).
var ErrBackupUnsupported = errors.New("progression: online backup is only supported for SQLite stores")

// BackupFilePrefix and BackupFileSuffix frame the names BackupToDir gives scheduled and on-demand backups.
const (
	BackupFilePrefix = "aether-"
	BackupFileSuffix = ".db"
	backupTimeLayout = "20060102T150405.000000000Z"
)

// BackupTo writes a consistent snapshot of the whole SQLite database to path while the store stays online. It uses VACUUM INTO, which reads the database inside one read transaction (writers keep committing to the WAL meanwhile), writes the copy to a temporary file next to path and renames it into place, so path never holds a partial backup. path must not exist yet.
func (s *SQLStore) BackupTo(ctx context.Context, path string) error {
	if s.dialect != DialectSQLite {
		return ErrBackupUnsupported
	}
	path = strings.TrimSpace(path)
	if path == "" {
		return errors.New("progression: empty backup path")
	}
	if _, err := os.Stat(path); err == nil {
		return fmt.Errorf("progression: backup %s already exists", path)
	} else if !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("progression: backup %s: %w", path, err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		return fmt.Errorf("progression: backup dir: %w", err)
	}
	tmp := fmt.Sprintf("%s.tmp-%d", path, time.Now().UnixNano())
	defer func() { _ = os.Remove(tmp) }()
	if _, err := s.db.ExecContext(ctx, `VACUUM INTO ?`, tmp); err != nil {
		return fmt.Errorf("progression: backup to %s: %w", path, err)
	}
	if err := os.Rename(tmp, path); err != nil {
		return fmt.Errorf("progression: backup to %s: %w", path, err)
	}
	return nil
}

// BackupInfo describes one backup file in a backup directory.
type BackupInfo struct {
	Name    string    `json:"name"`
	Size    int64     `json:"size"`
	ModTime time.Time `json:"modTime"`
}

// BackupFileName is the file name BackupToDir uses for a backup taken at t: sortable by time, unique to the nanosecond.
func BackupFileName(t time.Time) string {
	return BackupFilePrefix + t.UTC().Format(backupTimeLayout) + BackupFileSuffix
}

// IsBackupFileName reports whether name looks like a file BackupToDir wrote (a plain file name, no directories).
func IsBackupFileName(name string) bool {
	stamp := strings.TrimSuffix(strings.TrimPrefix(name, BackupFilePrefix), BackupFileSuffix)
	t, err := time.Parse(backupTimeLayout, stamp)
	return err == nil && name == BackupFileName(t)
}

// BackupToDir writes a backup named BackupFileName(now) into dir and then deletes the oldest backups so at most keep remain (keep <= 0 keeps every backup). It returns the new backup's path.
func (s *SQLStore) BackupToDir(ctx context.Context, dir string, keep int, now time.Time) (string, error) {
	dir = strings.TrimSpace(dir)
	if dir == "" {
		return "", errors.New("progression: empty backup directory")
	}
	path := filepath.Join(dir, BackupFileName(now))
	// Best effort: a leftover temp file must not block a new backup.
	_ = RemoveStaleBackupTemps(dir, now)
	if err := s.BackupTo(ctx, path); err != nil {
		return "", err
	}
	if keep > 0 {
		if err := PruneBackups(dir, keep); err != nil {
			return path, err
		}
	}
	return path, nil
}

// ListBackups lists the backups in dir, oldest first. A missing directory has no backups.
func ListBackups(dir string) ([]BackupInfo, error) {
	entries, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("progression: list backups: %w", err)
	}
	var out []BackupInfo
	for _, e := range entries {
		if e.IsDir() || !IsBackupFileName(e.Name()) {
			continue
		}
		info, err := e.Info()
		if err != nil || !info.Mode().IsRegular() {
			continue
		}
		out = append(out, BackupInfo{Name: e.Name(), Size: info.Size(), ModTime: info.ModTime().UTC()})
	}
	slices.SortFunc(out, func(a, b BackupInfo) int { return strings.Compare(a.Name, b.Name) })
	return out, nil
}

// staleBackupTempAge is how long a backup temp file must go unmodified before RemoveStaleBackupTemps treats it as abandoned. A running VACUUM INTO keeps writing its temp file, so a live backup is never this old.
const staleBackupTempAge = time.Hour

// isBackupTempName reports whether name is a temp file BackupTo writes next to a backup (BackupFileName + ".tmp-<nanos>").
func isBackupTempName(name string) bool {
	base, suffix, ok := strings.Cut(name, ".tmp-")
	if !ok || !IsBackupFileName(base) {
		return false
	}
	nanos, err := strconv.ParseInt(suffix, 10, 64)
	return err == nil && nanos > 0 && strconv.FormatInt(nanos, 10) == suffix
}

// RemoveStaleBackupTemps deletes backup temp files in dir that were last modified more than staleBackupTempAge before now. BackupTo removes its temp file itself, but a process killed mid-backup (SIGKILL after the stop grace period) leaves it behind, and ListBackups/PruneBackups never see it because it lacks the .db suffix.
func RemoveStaleBackupTemps(dir string, now time.Time) error {
	entries, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("progression: list backup temps: %w", err)
	}
	var errs []error
	for _, e := range entries {
		if e.IsDir() || !isBackupTempName(e.Name()) {
			continue
		}
		info, err := e.Info()
		if err != nil || !info.Mode().IsRegular() || now.Sub(info.ModTime()) < staleBackupTempAge {
			continue
		}
		if err := os.Remove(filepath.Join(dir, e.Name())); err != nil && !errors.Is(err, os.ErrNotExist) {
			errs = append(errs, fmt.Errorf("progression: remove stale backup temp %s: %w", e.Name(), err))
		}
	}
	return errors.Join(errs...)
}

// PruneBackups deletes the oldest backups in dir until at most keep remain.
func PruneBackups(dir string, keep int) error {
	list, err := ListBackups(dir)
	if err != nil {
		return err
	}
	var errs []error
	for len(list) > max(keep, 0) {
		if err := os.Remove(filepath.Join(dir, list[0].Name)); err != nil && !errors.Is(err, os.ErrNotExist) {
			errs = append(errs, fmt.Errorf("progression: prune backup %s: %w", list[0].Name, err))
		}
		list = list[1:]
	}
	return errors.Join(errs...)
}

// RunBackupSchedule writes a backup into dir every interval until ctx ends, keeping the newest keep. report (when set) is called after every attempt with the new path or the error.
func RunBackupSchedule(ctx context.Context, store *SQLStore, dir string, interval time.Duration, keep int, report func(path string, err error)) {
	if store == nil || interval <= 0 {
		return
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-ticker.C:
			path, err := store.BackupToDir(ctx, dir, keep, now)
			if report != nil && ctx.Err() == nil {
				report(path, err)
			}
		}
	}
}

// ReadBackupCharacter loads one character's save from a backup file without modifying it: the file is opened read-only and no migrations run. A backup written by a newer schema than this binary knows is refused.
func ReadBackupCharacter(ctx context.Context, path, name string) (ProfileSnapshot, bool, error) {
	if _, err := os.Stat(path); err != nil {
		return ProfileSnapshot{}, false, fmt.Errorf("progression: open backup: %w", err)
	}
	db, err := sql.Open("sqlite", "file:"+path+"?mode=ro&_pragma=busy_timeout(5000)")
	if err != nil {
		return ProfileSnapshot{}, false, fmt.Errorf("progression: open backup %s: %w", path, err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	v, err := schemaVersion(ctx, db)
	if err != nil {
		return ProfileSnapshot{}, false, fmt.Errorf("progression: backup %s is not an Aether database: %w", path, err)
	}
	if latest := LatestSchemaVersion(); v > latest {
		return ProfileSnapshot{}, false, fmt.Errorf("%w: backup is at schema version %d, this binary supports up to %d", ErrSchemaTooNew, v, latest)
	}
	var raw []byte
	key := CanonicalName(name)
	err = db.QueryRowContext(ctx, `SELECT payload FROM characters WHERE name = ?`, key).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) && name != key {
		err = db.QueryRowContext(ctx, `SELECT payload FROM characters WHERE name = ?`, name).Scan(&raw)
	}
	if errors.Is(err, sql.ErrNoRows) {
		return ProfileSnapshot{}, false, nil
	}
	if err != nil {
		return ProfileSnapshot{}, false, fmt.Errorf("progression: read %q from backup: %w", name, err)
	}
	var snap ProfileSnapshot
	if err := json.Unmarshal(raw, &snap); err != nil {
		return ProfileSnapshot{}, false, fmt.Errorf("progression: decode %q from backup: %w", name, err)
	}
	return snap, true, nil
}
