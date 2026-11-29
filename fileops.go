package main

import (
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
)

// PathExists reports whether path exists.
func PathExists(path string) (bool, error) {
	_, err := os.Lstat(path)
	if err == nil {
		return true, nil
	}

	if os.IsNotExist(err) {
		return false, nil
	}

	return false, err
}

// CopyFile copies src to dst, preserving permissions and modification time.
func CopyFile(src, dst string) error {
	info, err := os.Stat(src)
	if err != nil {
		return err
	}

	if err := os.MkdirAll(filepath.Dir(dst), dirPerm); err != nil {
		return err
	}

	// backupctl's entire purpose is copying user-configured backup paths.
	//
	//nolint:gosec
	in, err := os.Open(src)
	if err != nil {
		return err
	}

	defer func() { _ = in.Close() }()

	// Create dst with src's own mode instead of a fixed default.
	//
	//nolint:gosec
	out, err := os.OpenFile(
		dst,
		os.O_CREATE|os.O_TRUNC|os.O_WRONLY,
		info.Mode().Perm(),
	)
	if err != nil {
		return err
	}

	defer func() { _ = out.Close() }()

	if _, err := io.Copy(out, in); err != nil {
		return err
	}

	if err := out.Close(); err != nil {
		return err
	}

	// Match src's mtime so it doesn't look freshly modified.
	return os.Chtimes(dst, info.ModTime(), info.ModTime())
}

// matchesAny reports whether name matches any of patterns (glob syntax).
func matchesAny(name string, patterns []string) bool {
	for _, p := range patterns {
		if ok, _ := filepath.Match(p, name); ok {
			return true
		}
	}

	return false
}

// CopyDir recursively copies src to dst.
func CopyDir(src, dst string, exclude []string) error {
	// Lstat rejects a non-directory or symlinked root before WalkDir does.
	info, err := os.Lstat(src)
	if err != nil {
		return err
	}

	if !info.IsDir() {
		return fmt.Errorf("%s: expected a directory, found a file", src)
	}

	return filepath.WalkDir(
		src,
		func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}

			rel, err := filepath.Rel(src, path)
			if err != nil {
				return err
			}

			if rel == "." {
				return os.MkdirAll(dst, dirPerm)
			}

			// Excluded: skip the whole subtree if it's a directory, else just
			// this file.
			if matchesAny(d.Name(), exclude) {
				if d.IsDir() {
					return fs.SkipDir
				}

				return nil
			}
			// Symlinks are skipped, not followed or recreated.
			if d.Type()&fs.ModeSymlink != 0 {
				return nil
			}

			target := filepath.Join(dst, rel)
			if d.IsDir() {
				return os.MkdirAll(target, dirPerm)
			}

			return CopyFile(path, target)
		},
	)
}

// ReplaceDir makes newPath appear at targetPath.
func ReplaceDir(newPath, targetPath string) error {
	exists, err := PathExists(targetPath)
	if err != nil {
		return err
	}

	if !exists {
		if err := os.MkdirAll(filepath.Dir(targetPath), dirPerm); err != nil {
			return err
		}

		return os.Rename(newPath, targetPath)
	}

	staging := targetPath + ".replacing"
	if err := os.RemoveAll(staging); err != nil {
		return err
	}

	if err := os.Rename(targetPath, staging); err != nil {
		return fmt.Errorf("staging old content aside: %w", err)
	}

	if err := os.Rename(newPath, targetPath); err != nil {
		_ = os.Rename(staging, targetPath)

		return fmt.Errorf("moving new content into place: %w", err)
	}

	// The swap already succeeded; a leftover staging dir is cosmetic, not a
	// failure.
	_ = os.RemoveAll(staging)

	return nil
}
