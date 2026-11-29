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

// Result tallies what happened to each enabled item in a RunBackup or
// RunRestore call.
type Result struct {
	Succeeded []string     // item names copied successfully
	Skipped   []string     // item names whose source didn't exist
	Failed    []FailedItem // item names that errored, with cause
}

// NewResult returns an empty Result ready to accumulate outcomes into.
func NewResult() Result {
	return Result{
		Succeeded: []string{},
		Skipped:   []string{},
		Failed:    []FailedItem{},
	}
}

// withSucceeded returns r with name appended to Succeeded.
func (r Result) withSucceeded(name string) Result {
	r.Succeeded = append(r.Succeeded, name)

	return r
}

// withSkipped returns r with name appended to Skipped.
func (r Result) withSkipped(name string) Result {
	r.Skipped = append(r.Skipped, name)

	return r
}

// withFailed returns r with item appended to Failed.
func (r Result) withFailed(item FailedItem) Result {
	r.Failed = append(r.Failed, item)

	return r
}

// BackupPaths bundles the directories one RunBackup call operates on.
type BackupPaths struct {
	HomeDir      string // $HOME, where every item's Path is resolved against
	TmpBackupDir string // scratch backup directory, published over BackupDir on success
	WorkDir      string // scratch directory for intermediate tar/encrypt files
}

// RunBackup copies every enabled item in cfg from homeDir into a new backup
// directory.
func RunBackup(
	cfg Config,
	homeDir string,
	passphrase PassphraseFunc,
) (Result, error) {
	tmpBackupDir := cfg.BackupDir + ".tmp"
	if err := os.RemoveAll(tmpBackupDir); err != nil {
		return Result{}, fmt.Errorf("clearing stale temp backup dir: %w", err)
	}

	if err := os.MkdirAll(tmpBackupDir, dirPerm); err != nil {
		return Result{}, err
	}

	workDir, err := os.MkdirTemp("", "backupctl-")
	if err != nil {
		return Result{}, err
	}

	defer func() { _ = os.RemoveAll(workDir) }()

	secretPass, err := resolveSecretPassphrase(cfg, passphrase)
	if err != nil {
		return Result{}, err
	}

	paths := BackupPaths{
		HomeDir:      homeDir,
		TmpBackupDir: tmpBackupDir,
		WorkDir:      workDir,
	}
	res := NewResult()

	// Process every enabled item; each outcome lands in res.
	for _, item := range cfg.Items {
		if !item.Disabled {
			res = recordItemOutcome(res, item, paths, secretPass)
		}
	}

	return publishBackup(res, paths.TmpBackupDir, cfg.BackupDir)
}

// publishBackup replaces backupDir with tmpBackupDir, unless the run failed
// or backed up nothing.
func publishBackup(
	res Result,
	tmpBackupDir, backupDir string,
) (Result, error) {
	// Any failure aborts the publish below, leaving the old backup intact.
	if len(res.Failed) > 0 {
		_ = os.RemoveAll(tmpBackupDir)

		return res, fmt.Errorf(
			"%d item(s) failed, previous backup left untouched: %v",
			len(res.Failed),
			res.Failed,
		)
	}

	// Publishing an all-skipped run would replace a good backup with an empty
	// one.
	if len(res.Succeeded) == 0 {
		_ = os.RemoveAll(tmpBackupDir)

		return res, fmt.Errorf(
			"no item succeeded (%d skipped), previous backup left untouched",
			len(res.Skipped),
		)
	}

	if err := ReplaceDir(tmpBackupDir, backupDir); err != nil {
		return res, fmt.Errorf("publishing new backup: %w", err)
	}

	return res, nil
}

// recordItemOutcome backs up one enabled item and returns res with its outcome
// appended.
func recordItemOutcome(
	res Result,
	item Item,
	paths BackupPaths,
	secretPass string,
) Result {
	srcAbs := filepath.Join(paths.HomeDir, item.Path)

	exists, err := PathExists(srcAbs)
	if err != nil {
		return res.withFailed(FailedItem{Name: item.Name, Err: err})
	}

	if !exists {
		return res.withSkipped(item.Name)
	}

	if err := backupItem(item, srcAbs, paths, secretPass); err != nil {
		return res.withFailed(FailedItem{Name: item.Name, Err: err})
	}

	return res.withSucceeded(item.Name)
}

// backupItem backs up a single enabled, present item into paths.TmpBackupDir.
func backupItem(
	item Item,
	srcAbs string,
	paths BackupPaths,
	secretPass string,
) error {
	switch item.Type {
	case TypeFile:
		return CopyFile(srcAbs, filepath.Join(paths.TmpBackupDir, item.Path))
	case TypeDir:
		return CopyDir(
			srcAbs,
			filepath.Join(paths.TmpBackupDir, item.Path),
			item.Exclude,
		)
	case TypeArchive:
		return CreateTarGz(
			srcAbs,
			filepath.Join(paths.TmpBackupDir, item.Name+".tar.gz"),
		)
	case TypeSecret:
		return backupSecretItem(item, srcAbs, paths, secretPass)
	default:
		return fmt.Errorf("unhandled item type %q", item.Type)
	}
}

// backupSecretItem age-encrypts srcAbs directly if it's a file, or tars it
// first if it's a directory.
func backupSecretItem(
	item Item,
	srcAbs string,
	paths BackupPaths,
	secretPass string,
) error {
	info, err := os.Lstat(srcAbs)
	if err != nil {
		return err
	}

	if !info.IsDir() {
		return EncryptFile(
			secretPass,
			srcAbs,
			filepath.Join(paths.TmpBackupDir, item.Name+".age"),
		)
	}

	tmpTar := filepath.Join(paths.WorkDir, item.Name+".tar.gz")
	if err := CreateTarGz(srcAbs, tmpTar); err != nil {
		return err
	}

	return EncryptFile(
		secretPass,
		tmpTar,
		filepath.Join(paths.TmpBackupDir, item.Name+".tar.age"),
	)
}
