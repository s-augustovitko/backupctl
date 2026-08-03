package main

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
)

// ConfirmFunc asks the user to confirm the restore plan.
type ConfirmFunc func(prompt string) bool

// PlanEntry describes what RunRestore will do (or skip) for one item.
type PlanEntry struct {
	Item    Item   // the item this entry is for
	Present bool   // whether Item exists in the backup
	Action  string // human-readable description shown to the user
}

// stagingSuffix marks the temporary directory RunRestore stages an item's new content in.
const stagingSuffix = ".backupctl-new"

// backupItemPath is where item's backed-up content lives inside backupDir.
func backupItemPath(backupDir string, item Item) string {
	switch item.Type {
	case TypeFile, TypeDir:
		return filepath.Join(backupDir, item.Path)
	case TypeArchive:
		return filepath.Join(backupDir, item.Name+".tar.gz")
	case TypeSecret:
		return filepath.Join(backupDir, item.Name+".tar.age")
	default:
		return filepath.Join(backupDir, item.Path)
	}
}

// BuildRestorePlan computes, for every enabled item in cfg, what restoring it will do.
func BuildRestorePlan(cfg *Config, backupDir string) ([]PlanEntry, error) {
	var plan []PlanEntry

	for _, item := range cfg.Items {
		if item.Disabled {
			continue
		}

		backupPath := backupItemPath(backupDir, item)

		exists, err := PathExists(backupPath)
		if err != nil {
			return nil, err
		}

		action := planAction(item)
		if !exists {
			action = "SKIP (not present in backup)"
		}

		plan = append(plan, PlanEntry{Item: item, Present: exists, Action: action})
	}

	return plan, nil
}

// planAction describes what restoring item will do.
func planAction(item Item) string {
	switch item.Type {
	case TypeFile:
		return "replace ~/" + item.Path
	case TypeDir:
		return fmt.Sprintf("replace ~/%s (existing contents removed)", item.Path)
	case TypeArchive:
		return fmt.Sprintf("replace ~/%s from archive", item.Path)
	case TypeSecret:
		return "decrypt and replace ~/" + item.Path
	default:
		return fmt.Sprintf("unhandled item type %q", item.Type)
	}
}

// PrintPlan writes a human-readable summary of what RunRestore will do.
func PrintPlan(w io.Writer, plan []PlanEntry) {
	_, _ = fmt.Fprintln(w, "The following actions will be performed:")

	for _, p := range plan {
		_, _ = fmt.Fprintf(w, "  - %s: %s\n", p.Item.Name, p.Action)
	}
}

// RunRestore restores every enabled item in cfg present in backupDir into homeDir.
func RunRestore(
	cfg *Config,
	homeDir, backupDir string,
	passphrase PassphraseFunc,
	confirm ConfirmFunc,
	out io.Writer,
) (*Result, error) {
	// Without this, a missing backup dir makes the run report a successful no-op.
	exists, err := PathExists(backupDir)
	if err != nil {
		return nil, err
	}

	if !exists {
		return nil, fmt.Errorf(
			"backup directory %q does not exist (is the drive mounted? "+
				"backup_dir is resolved relative to the current directory)",
			backupDir,
		)
	}

	// Show what will happen and require explicit confirmation before any destructive action.
	plan, err := BuildRestorePlan(cfg, backupDir)
	if err != nil {
		return nil, err
	}

	PrintPlan(out, plan)

	// Restored/Skipped/Failed accumulate via append as items are processed below.
	res := &Result{
		Succeeded: []string{},
		Skipped:   []string{},
		Failed:    []FailedItem{},
	}

	if !confirm("Type 'restore' to proceed: ") {
		_, _ = fmt.Fprintln(out, "Aborted, no changes made.")

		// Restored/Skipped/Failed default to nil: nothing was attempted.
		return res, nil
	}

	workDir, err := os.MkdirTemp("", "backupctl-restore-")
	if err != nil {
		return nil, err
	}

	defer func() { _ = os.RemoveAll(workDir) }()

	// Restore every planned item; each outcome lands in res.
	var passState secretPassphraseState
	for _, p := range plan {
		recordRestoreOutcome(res, p, homeDir, backupDir, workDir, passphrase, &passState)
	}

	return res, nil
}

// secretPassphraseState caches the passphrase across the RunRestore loop.
type secretPassphraseState struct {
	pass   string // the passphrase, once obtained
	loaded bool   // whether pass has been obtained yet
}

// recordRestoreOutcome restores one plan entry and appends its outcome to res.
func recordRestoreOutcome(
	res *Result,
	p PlanEntry,
	homeDir, backupDir, workDir string,
	passphrase PassphraseFunc,
	passState *secretPassphraseState,
) {
	if !p.Present {
		res.Skipped = append(res.Skipped, p.Item.Name)

		return
	}

	item := p.Item
	targetAbs := filepath.Join(homeDir, item.Path)
	srcInBackup := backupItemPath(backupDir, item)

	// Stage next to the target, not in $TMPDIR.
	staging := targetAbs + stagingSuffix
	if err := os.RemoveAll(staging); err != nil {
		res.Failed = append(res.Failed, FailedItem{Name: item.Name, Err: err})

		return
	}

	if err := restoreItem(item, srcInBackup, staging, targetAbs, workDir, passphrase, passState); err != nil {
		_ = os.RemoveAll(staging)

		res.Failed = append(res.Failed, FailedItem{Name: item.Name, Err: err})

		return
	}

	res.Succeeded = append(res.Succeeded, item.Name)
}

// restoreItem restores a single present item from srcInBackup.
func restoreItem(
	item Item,
	srcInBackup, staging, targetAbs, workDir string,
	passphrase PassphraseFunc,
	passState *secretPassphraseState,
) error {
	switch item.Type {
	case TypeFile:
		if err := CopyFile(srcInBackup, staging); err != nil {
			return err
		}
	case TypeDir:
		if err := CopyDir(srcInBackup, staging, nil); err != nil {
			return err
		}
	case TypeArchive:
		if err := ExtractTarGz(srcInBackup, staging); err != nil {
			return err
		}
	case TypeSecret:
		if err := restoreSecretItem(srcInBackup, staging, workDir, item.Name, passphrase, passState); err != nil {
			return err
		}
	default:
		return fmt.Errorf("unhandled item type %q", item.Type)
	}

	return ReplaceDir(staging, targetAbs)
}

// restoreSecretItem decrypts srcInBackup to a scratch file in workDir.
func restoreSecretItem(
	srcInBackup, staging, workDir, itemName string,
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

	tmpTar := filepath.Join(workDir, itemName+".tar.gz")
	if err := DecryptFile(passState.pass, srcInBackup, tmpTar); err != nil {
		return err
	}

	if err := ExtractTarGz(tmpTar, staging); err != nil {
		return err
	}

	return LockDownPermissions(staging)
}
