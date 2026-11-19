//go:build unix

package runtime

import (
	"fmt"
	"io"
	"os"
	"syscall"
)

// readSecretFile reads a local secret file under the rules the
// supervisor applies to its own: a regular file (never a symlink),
// owned by the current user, no group or other access, bounded size.
// Errors name the path, never content.
func readSecretFile(path string) ([]byte, error) {
	fi, err := os.Lstat(path)
	if err != nil {
		return nil, fmt.Errorf("secret file %s: %w", path, err)
	}
	if fi.Mode()&os.ModeSymlink != 0 {
		return nil, fmt.Errorf("secret file %s is a symlink", path)
	}
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW, 0)
	if err != nil {
		return nil, fmt.Errorf("secret file %s: %w", path, err)
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !st.Mode().IsRegular() {
		return nil, fmt.Errorf("secret file %s is not a regular file", path)
	}
	if st.Mode().Perm()&0o077 != 0 {
		return nil, fmt.Errorf("secret file %s has mode %04o: want 0600 (no group or other access)",
			path, st.Mode().Perm())
	}
	if sys, ok := st.Sys().(*syscall.Stat_t); ok && int(sys.Uid) != os.Getuid() {
		return nil, fmt.Errorf("secret file %s is not owned by the current user", path)
	}
	if st.Size() > MaxSecretLen+2 {
		return nil, fmt.Errorf("secret file %s is larger than %d bytes", path, MaxSecretLen)
	}
	return io.ReadAll(io.LimitReader(f, MaxSecretLen+3))
}
