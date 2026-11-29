package main

import (
	"archive/tar"
	"compress/gzip"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// dirPerm is the mode used for directories backupctl creates.
const dirPerm = 0o750

// CreateTarGz tars and gzips srcDir into destFile.
func CreateTarGz(srcDir, destFile string) error {
	// Lstat rejects a non-directory or symlinked root before WalkDir does.
	info, err := os.Lstat(srcDir)
	if err != nil {
		return err
	}

	if !info.IsDir() {
		return fmt.Errorf("%s: expected a directory, found a file", srcDir)
	}

	if err := os.MkdirAll(filepath.Dir(destFile), dirPerm); err != nil {
		return err
	}

	// backupctl's entire purpose is operating on user-configured backup paths.
	//
	//nolint:gosec
	out, err := os.Create(destFile)
	if err != nil {
		return err
	}

	defer func() { _ = out.Close() }()

	// tar writes into gzw, which writes compressed bytes into out.
	gzw := gzip.NewWriter(out)
	tw := tar.NewWriter(gzw)

	// Add every file and directory under srcDir to the archive.
	walkErr := filepath.WalkDir(
		srcDir,
		func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}

			return addToTar(tw, srcDir, path, d)
		},
	)
	if walkErr != nil {
		return walkErr
	}

	// Close in order: each writer flushes into the next.
	if err := tw.Close(); err != nil {
		return err
	}

	if err := gzw.Close(); err != nil {
		return err
	}

	return out.Close()
}

// addToTar writes one filepath.WalkDir entry into tw.
func addToTar(tw *tar.Writer, srcDir, path string, d fs.DirEntry) error {
	rel, err := filepath.Rel(srcDir, path)
	if err != nil {
		return err
	}

	if rel == "." {
		return nil
	}
	// Symlinks are skipped, not archived.
	if d.Type()&fs.ModeSymlink != 0 {
		return nil
	}

	info, err := d.Info()
	if err != nil {
		return err
	}

	hdr, err := tar.FileInfoHeader(info, "")
	if err != nil {
		return err
	}

	hdr.Name = filepath.ToSlash(rel)
	if d.IsDir() {
		hdr.Name += "/"
	}

	if err := tw.WriteHeader(hdr); err != nil {
		return err
	}

	if d.IsDir() {
		return nil
	}

	// backupctl's entire purpose is operating on user-configured backup paths.
	//
	//nolint:gosec
	f, err := os.Open(path)
	if err != nil {
		return err
	}

	defer func() { _ = f.Close() }()

	_, err = io.Copy(tw, f)

	return err
}

// ExtractTarGz extracts the tar.gz archive at srcFile into destDir.
func ExtractTarGz(srcFile, destDir string) error {
	// backupctl's entire purpose is operating on user-configured backup paths.
	//
	//nolint:gosec
	in, err := os.Open(srcFile)
	if err != nil {
		return err
	}

	defer func() { _ = in.Close() }()

	gzr, err := gzip.NewReader(in)
	if err != nil {
		return err
	}

	defer func() { _ = gzr.Close() }()

	tr := tar.NewReader(gzr)
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}

		if err != nil {
			return err
		}

		// Zip-slip guard: reject any entry path that would land outside
		// destDir.
		cleanName := filepath.Clean(hdr.Name)
		if cleanName == ".." || strings.HasPrefix(cleanName, "../") ||
			filepath.IsAbs(cleanName) {
			return fmt.Errorf("archive entry escapes destination: %q", hdr.Name)
		}

		target := filepath.Join(destDir, cleanName)

		if err := extractEntry(tr, hdr, target); err != nil {
			return err
		}
	}

	return nil
}

// extractEntry writes one tar entry to disk.
func extractEntry(tr *tar.Reader, hdr *tar.Header, target string) error {
	switch hdr.Typeflag {
	case tar.TypeDir:
		return os.MkdirAll(target, dirPerm)
	case tar.TypeReg:
		return extractRegularFile(tr, hdr, target)
	default:
		return nil
	}
}

// extractRegularFile writes a tar.TypeReg entry's content to target.
func extractRegularFile(tr *tar.Reader, hdr *tar.Header, target string) error {
	if err := os.MkdirAll(filepath.Dir(target), dirPerm); err != nil {
		return err
	}

	// backupctl's entire purpose is operating on user-configured backup paths.
	//
	//nolint:gosec
	out, err := os.OpenFile(
		target,
		os.O_CREATE|os.O_TRUNC|os.O_WRONLY,
		os.FileMode(hdr.Mode).Perm(),
	)
	if err != nil {
		return err
	}

	if _, err := io.Copy(out, tr); err != nil {
		_ = out.Close()

		return err
	}

	if err := out.Close(); err != nil {
		return err
	}

	return os.Chtimes(target, hdr.ModTime, hdr.ModTime)
}
