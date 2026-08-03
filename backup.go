package main

import (
	"fmt"
	"os"
	"path/filepath"
)

// FailedItem records why one config.Item could not be backed up.
type FailedItem struct {
	Name string // the item's Name from config.yaml
	Err  error  // why it failed
}

// String renders a FailedItem as "name (cause)".
func (f FailedItem) String() string {
	return fmt.Sprintf("%s (%v)", f.Name, f.Err)
}

// Result tallies what happened to each enabled item in a RunBackup call.
type Result struct {
	Succeeded []string     // item names copied successfully
	Skipped   []string     // item names whose source didn't exist
	Failed    []FailedItem // item names that errored, with cause
}

// RunBackup copies every enabled item in cfg from homeDir into a new backup directory.
func RunBackup(cfg *Config, homeDir string, passphrase PassphraseFunc) (*Result, error) {
	// Build the new backup in a scratch directory.
	// Succeeded/Skipped/Failed accumulate via append as items are processed below.
	//
	//nolint:exhaustruct
	res := &Result{}
	tmpBackupDir := cfg.BackupDir + ".tmp"

	if err := os.RemoveAll(tmpBackupDir); err != nil {
		return nil, fmt.Errorf("clearing stale temp backup dir: %w", err)
	}

	if err := os.MkdirAll(tmpBackupDir, dirPerm); err != nil {
		return nil, err
	}

	workDir, err := os.MkdirTemp("", "backupctl-")
	if err != nil {
		return nil, err
	}

	defer func() { _ = os.RemoveAll(workDir) }()

	var passState secretPassphraseState

	// Process every enabled item; each outcome lands in res.
	for _, item := range cfg.Items {
		if !item.Disabled {
			recordItemOutcome(res, item, homeDir, tmpBackupDir, workDir, passphrase, &passState)
		}
	}

	// Any failure aborts the publish below, leaving the old backup intact.
	if len(res.Failed) > 0 {
		_ = os.RemoveAll(tmpBackupDir)

		return res, fmt.Errorf("%d item(s) failed, previous backup left untouched: %v", len(res.Failed), res.Failed)
	}

	// Publishing an all-skipped run would replace a good backup with an empty one.
	if len(res.Succeeded) == 0 {
		_ = os.RemoveAll(tmpBackupDir)

		return res, fmt.Errorf("no item succeeded (%d skipped), previous backup left untouched", len(res.Skipped))
	}

	if err := ReplaceDir(tmpBackupDir, cfg.BackupDir); err != nil {
		return res, fmt.Errorf("publishing new backup: %w", err)
	}

	return res, nil
}

// recordItemOutcome backs up one enabled item and appends its outcome to res.
func recordItemOutcome(
	res *Result,
	item Item,
	homeDir, tmpBackupDir, workDir string,
	passphrase PassphraseFunc,
	passState *secretPassphraseState,
) {
	srcAbs := filepath.Join(homeDir, item.Path)

	exists, err := PathExists(srcAbs)
	if err != nil {
		res.Failed = append(res.Failed, FailedItem{Name: item.Name, Err: err})

		return
	}

	if !exists {
		res.Skipped = append(res.Skipped, item.Name)

		return
	}

	if itemErr := backupItem(item, srcAbs, tmpBackupDir, workDir, passphrase, passState); itemErr != nil {
		res.Failed = append(res.Failed, FailedItem{Name: item.Name, Err: itemErr})

		return
	}

	res.Succeeded = append(res.Succeeded, item.Name)
}

// backupItem backs up a single enabled, present item into tmpBackupDir.
func backupItem(
	item Item,
	srcAbs, tmpBackupDir, workDir string,
	passphrase PassphraseFunc,
	passState *secretPassphraseState,
) error {
	switch item.Type {
	case TypeFile:
		return CopyFile(srcAbs, filepath.Join(tmpBackupDir, item.Path))
	case TypeDir:
		return CopyDir(srcAbs, filepath.Join(tmpBackupDir, item.Path), item.Exclude)
	case TypeArchive:
		return CreateTarGz(srcAbs, filepath.Join(tmpBackupDir, item.Name+".tar.gz"))
	case TypeSecret:
		return backupSecretItem(item, srcAbs, tmpBackupDir, workDir, passphrase, passState)
	default:
		return fmt.Errorf("unhandled item type %q", item.Type)
	}
}

// backupSecretItem tars item's contents to a scratch file in workDir.
func backupSecretItem(
	item Item,
	srcAbs, tmpBackupDir, workDir string,
	passphrase PassphraseFunc,
	passState *secretPassphraseState,
) error {
	if !passState.loaded {
		pass, err := passphrase()
		if err != nil {
			return err
		}

		passState.pass = pass
		passState.loaded = true
	}

	tmpTar := filepath.Join(workDir, item.Name+".tar.gz")
	if err := CreateTarGz(srcAbs, tmpTar); err != nil {
		return err
	}

	return EncryptFile(passState.pass, tmpTar, filepath.Join(tmpBackupDir, item.Name+".tar.age"))
}
