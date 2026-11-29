package main

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// ConfirmFunc asks the user to confirm the restore plan.
type ConfirmFunc func(prompt string) bool

// PlanEntry describes what RunRestore will do (or skip) for one item.
type PlanEntry struct {
	Item       Item   // the item this entry is for
	BackupPath string // resolved path to the item's content inside the backup dir
	Present    bool   // whether Item exists in the backup
	Action     string // human-readable description shown to the user
}

// stagingSuffix marks the temporary directory RunRestore stages an item's new
// content in.
const stagingSuffix = ".backupctl-new"

// resolveBackupPath locates item's content in backupDir, trying the tar.age
// path before the plain age path for secrets.
func resolveBackupPath(backupDir string, item Item) (string, bool, error) {
	var path string

	switch item.Type {
	case TypeSecret:
		tarPath := filepath.Join(backupDir, item.Name+".tar.age")

		tarExists, err := PathExists(tarPath)
		if err != nil {
			return "", false, err
		}

		if tarExists {
			return tarPath, true, nil
		}

		path = filepath.Join(backupDir, item.Name+".age")
	case TypeArchive:
		path = filepath.Join(backupDir, item.Name+".tar.gz")
	case TypeFile, TypeDir:
		path = filepath.Join(backupDir, item.Path)
	default:
		path = filepath.Join(backupDir, item.Path)
	}

	exists, err := PathExists(path)

	return path, exists, err
}

// BuildRestorePlan computes, for every enabled item in cfg, what restoring it
// will do.
func BuildRestorePlan(cfg Config, backupDir string) ([]PlanEntry, error) {
	var plan []PlanEntry

	for _, item := range cfg.Items {
		if item.Disabled {
			continue
		}

		backupPath, exists, err := resolveBackupPath(backupDir, item)
		if err != nil {
			return nil, err
		}

		action := planAction(item)
		if !exists {
			action = "SKIP (not present in backup)"
		}

		plan = append(
			plan,
			PlanEntry{
				Item:       item,
				BackupPath: backupPath,
				Present:    exists,
				Action:     action,
			},
		)
	}

	return plan, nil
}

// planAction describes what restoring item will do.
func planAction(item Item) string {
	switch item.Type {
	case TypeFile:
		return "replace ~/" + item.Path
	case TypeDir:
		return fmt.Sprintf(
			"replace ~/%s (existing contents removed)",
			item.Path,
		)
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

// RestoreDirs bundles the directories one RunRestore call operates on.
type RestoreDirs struct {
	HomeDir   string // $HOME, where every item's Path is restored to
	BackupDir string // where the backed-up content is read from
}

// RestoreIO bundles how RunRestore asks for a passphrase, asks for
// confirmation, and prints output.
type RestoreIO struct {
	Passphrase PassphraseFunc // supplies the passphrase for type=secret items
	Confirm    ConfirmFunc    // asks the user to confirm the restore plan
	Out        io.Writer      // where the plan and progress are printed
}

// RunRestore restores every enabled item in cfg present in dirs.BackupDir into
// dirs.HomeDir.
func RunRestore(cfg Config, dirs RestoreDirs, deps RestoreIO) (Result, error) {
	// Without this, a missing backup dir makes the run report a successful
	// no-op.
	exists, err := PathExists(dirs.BackupDir)
	if err != nil {
		return Result{}, err
	}

	if !exists {
		return Result{}, fmt.Errorf(
			"backup directory %q does not exist (is the drive mounted? "+
				"backup_dir is resolved relative to the current directory)",
			dirs.BackupDir,
		)
	}

	// Show what will happen and require explicit confirmation before any
	// destructive action.
	plan, err := BuildRestorePlan(cfg, dirs.BackupDir)
	if err != nil {
		return Result{}, err
	}

	PrintPlan(deps.Out, plan)

	if !deps.Confirm("Type 'restore' to proceed: ") {
		_, _ = fmt.Fprintln(deps.Out, "Aborted, no changes made.")

		return NewResult(), nil
	}

	workDir, err := os.MkdirTemp("", "backupctl-restore-")
	if err != nil {
		return Result{}, err
	}

	defer func() { _ = os.RemoveAll(workDir) }()

	secretPass, err := resolveSecretPassphrase(cfg, deps.Passphrase)
	if err != nil {
		return Result{}, err
	}

	paths := RestorePaths{HomeDir: dirs.HomeDir, WorkDir: workDir}

	res := NewResult()
	for _, p := range plan {
		res = recordRestoreOutcome(res, p, paths, secretPass)
	}

	return res, nil
}

// RestorePaths bundles the directories recordRestoreOutcome needs for one
// RunRestore call.
type RestorePaths struct {
	HomeDir string // $HOME, where every item's Path is restored to
	WorkDir string // scratch directory for intermediate decrypt/extract files
}

// recordRestoreOutcome restores one plan entry and returns res with its outcome
// appended.
func recordRestoreOutcome(
	res Result,
	p PlanEntry,
	paths RestorePaths,
	secretPass string,
) Result {
	if !p.Present {
		return res.withSkipped(p.Item.Name)
	}

	item := p.Item
	targetAbs := filepath.Join(paths.HomeDir, item.Path)

	// Stage next to the target, not in $TMPDIR.
	staging := targetAbs + stagingSuffix
	if err := os.RemoveAll(staging); err != nil {
		return res.withFailed(FailedItem{Name: item.Name, Err: err})
	}

	target := RestoreTarget{
		SrcInBackup: p.BackupPath,
		Staging:     staging,
		TargetAbs:   targetAbs,
		WorkDir:     paths.WorkDir,
	}

	if err := restoreItem(item, target, secretPass); err != nil {
		_ = os.RemoveAll(staging)

		return res.withFailed(FailedItem{Name: item.Name, Err: err})
	}

	return res.withSucceeded(item.Name)
}

// RestoreTarget is the set of resolved paths needed to restore one item.
type RestoreTarget struct {
	SrcInBackup string // where the item's content lives inside the backup dir
	Staging     string // where the item's new content is staged before replacing TargetAbs
	TargetAbs   string // the final $HOME location the item is restored to
	WorkDir     string // scratch directory for intermediate decrypt/extract files
}

// restoreItem restores a single present item using target's resolved paths.
func restoreItem(item Item, target RestoreTarget, secretPass string) error {
	switch item.Type {
	case TypeFile:
		if err := CopyFile(target.SrcInBackup, target.Staging); err != nil {
			return err
		}
	case TypeDir:
		if err := CopyDir(target.SrcInBackup, target.Staging, nil); err != nil {
			return err
		}
	case TypeArchive:
		if err := ExtractTarGz(target.SrcInBackup, target.Staging); err != nil {
			return err
		}
	case TypeSecret:
		if err := restoreSecretItem(target, secretPass); err != nil {
			return err
		}
	default:
		return fmt.Errorf("unhandled item type %q", item.Type)
	}

	return ReplaceDir(target.Staging, target.TargetAbs)
}

// restoreSecretItem decrypts a tar.age into target.Staging as a directory, or
// an age file directly as a file.
func restoreSecretItem(target RestoreTarget, secretPass string) error {
	if !strings.HasSuffix(target.SrcInBackup, ".tar.age") {
		if err := DecryptFile(
			secretPass,
			target.SrcInBackup,
			target.Staging,
		); err != nil {
			return err
		}

		return os.Chmod(target.Staging, lockedFilePerm)
	}

	tmpTar := filepath.Join(target.WorkDir, "secret.tar.gz")
	if err := DecryptFile(secretPass, target.SrcInBackup, tmpTar); err != nil {
		return err
	}

	if err := ExtractTarGz(tmpTar, target.Staging); err != nil {
		return err
	}

	return LockDownPermissions(target.Staging)
}
