package sqlstore

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"
)

// BackupBeforeMigrate copies the database file at dbPath to a timestamped
// backup in the same directory. The backup name is:
//
//	<basename>.pre-v<version>.<20060102-150405>.bak
//
// Returns the backup path on success. If the source file does not exist
// (first run), returns ("", nil) — there is nothing to back up.
func BackupBeforeMigrate(dbPath string, version int) (string, error) {
	if _, err := os.Stat(dbPath); os.IsNotExist(err) {
		return "", nil
	}

	ts := time.Now().UTC().Format("20060102-150405")
	base := filepath.Base(dbPath)
	ext := filepath.Ext(base)
	name := base[:len(base)-len(ext)]

	backupName := fmt.Sprintf("%s.pre-v%d.%s.bak", name, version, ts)
	backupPath := filepath.Join(filepath.Dir(dbPath), backupName)

	if err := copyFile(dbPath, backupPath); err != nil {
		return "", fmt.Errorf("backup %s: %w", dbPath, err)
	}
	return backupPath, nil
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()

	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	defer out.Close()

	if _, err := io.Copy(out, in); err != nil {
		return err
	}
	return out.Sync()
}
