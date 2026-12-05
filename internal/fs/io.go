package fs

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"time"
)

var utf8BOM = []byte{0xef, 0xbb, 0xbf}

// ReadFile reads a managed text file, removing an optional UTF-8 BOM.
func ReadFile(path string) ([]byte, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read %q: %w", path, err)
	}
	return bytes.TrimPrefix(data, utf8BOM), nil
}

// WriteFileAtomic writes data to a sibling temporary file and atomically replaces path.
func WriteFileAtomic(path string, data []byte, perm os.FileMode) (writeErr error) {
	if perm == 0 {
		perm = 0o600
	}
	if info, err := os.Stat(path); err == nil {
		perm = info.Mode().Perm()
	} else if !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("stat %q before write: %w", path, err)
	}

	directory := filepath.Dir(path)
	temporary, err := os.CreateTemp(directory, ".filebase-tmp-*")
	if err != nil {
		return fmt.Errorf("create temporary file beside %q: %w", path, err)
	}
	temporaryPath := temporary.Name()
	defer func() {
		if err := os.Remove(temporaryPath); err != nil && !errors.Is(err, os.ErrNotExist) {
			if writeErr == nil {
				writeErr = fmt.Errorf("remove temporary file for %q: %w", path, err)
			} else {
				writeErr = fmt.Errorf("%w; remove temporary file for %q: %v", writeErr, path, err)
			}
		}
	}()

	if err := temporary.Chmod(perm); err != nil {
		_ = temporary.Close()
		return fmt.Errorf("set permissions on temporary file for %q: %w", path, err)
	}
	if _, err := temporary.Write(data); err != nil {
		_ = temporary.Close()
		return fmt.Errorf("write temporary file for %q: %w", path, err)
	}
	if err := temporary.Sync(); err != nil {
		_ = temporary.Close()
		return fmt.Errorf("sync temporary file for %q: %w", path, err)
	}
	if err := temporary.Close(); err != nil {
		return fmt.Errorf("close temporary file for %q: %w", path, err)
	}
	if err := replaceFile(temporaryPath, path); err != nil {
		return fmt.Errorf("replace %q: %w", path, err)
	}
	if runtime.GOOS != "windows" {
		directoryHandle, err := os.Open(directory)
		if err != nil {
			return fmt.Errorf("open directory %q after replacing %q: %w", directory, path, err)
		}
		syncErr := directoryHandle.Sync()
		closeErr := directoryHandle.Close()
		if syncErr != nil {
			return fmt.Errorf("sync directory %q after replacing %q: %w", directory, path, syncErr)
		}
		if closeErr != nil {
			return fmt.Errorf("close directory %q after replacing %q: %w", directory, path, closeErr)
		}
	}
	return nil
}

func replaceFile(source, target string) error {
	const attempts = 5
	for attempt := 0; ; attempt++ {
		err := os.Rename(source, target)
		if err == nil {
			return nil
		}
		if runtime.GOOS != "windows" || attempt == attempts-1 {
			return err
		}
		time.Sleep(time.Duration(attempt+1) * 25 * time.Millisecond)
	}
}
