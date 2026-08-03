package main

import (
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"

	"filippo.io/age"
)

// lockedDirPerm and lockedFilePerm are the modes LockDownPermissions applies.
const (
	lockedDirPerm  = 0o700
	lockedFilePerm = 0o600
)

// PassphraseFunc supplies a passphrase for encrypting or decrypting a type:secret item's contents.
type PassphraseFunc func() (string, error)

// EncryptFile encrypts srcFile with passphrase, writing the result to destFile.
func EncryptFile(passphrase, srcFile, destFile string) error {
	recipient, err := age.NewScryptRecipient(passphrase)
	if err != nil {
		return err
	}

	// backupctl's entire purpose is operating on user-configured backup paths.
	//
	//nolint:gosec
	in, err := os.Open(srcFile)
	if err != nil {
		return err
	}

	defer func() { _ = in.Close() }()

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

	w, err := age.Encrypt(out, recipient)
	if err != nil {
		return err
	}

	defer func() { _ = w.Close() }()

	if _, err := io.Copy(w, in); err != nil {
		return err
	}

	return nil
}

// DecryptFile decrypts srcFile with passphrase, writing the result to destFile.
func DecryptFile(passphrase, srcFile, destFile string) error {
	identity, err := age.NewScryptIdentity(passphrase)
	if err != nil {
		return err
	}

	// backupctl's entire purpose is operating on user-configured backup paths.
	//
	//nolint:gosec
	in, err := os.Open(srcFile)
	if err != nil {
		return err
	}

	defer func() { _ = in.Close() }()

	r, err := age.Decrypt(in, identity)
	if err != nil {
		return fmt.Errorf("decrypting (wrong passphrase?): %w", err)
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

	if _, err := io.Copy(out, r); err != nil {
		return err
	}

	return nil
}

// LockDownPermissions sets 0700 on every directory and 0600 on every file under root, recursively.
func LockDownPermissions(root string) error {
	return filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}

		// backupctl's entire purpose is operating on user-configured backup paths.
		//
		//nolint:gosec
		if d.IsDir() {
			return os.Chmod(path, lockedDirPerm)
		}

		// backupctl's entire purpose is operating on user-configured backup paths.
		//
		//nolint:gosec
		return os.Chmod(path, lockedFilePerm)
	})
}
