package main

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/spf13/cobra"
	"golang.org/x/term"
)

// main wires up and runs the backupctl CLI.
func main() {
	homeDir, err := os.UserHomeDir()
	if err != nil {
		fmt.Fprintln(os.Stderr, "error: could not determine home directory:", err)
		os.Exit(1)
	}

	if err := newRootCmd(homeDir).Execute(); err != nil {
		os.Exit(1)
	}
}

// newRootCmd builds the backupctl command tree: backup and restore.
func newRootCmd(homeDir string) *cobra.Command {
	// only the fields backupctl's CLI uses are set; the rest default to cobra's zero values.
	//
	//nolint:exhaustruct
	root := &cobra.Command{
		Use:          "backupctl",
		Short:        "Safe, config-driven backup and restore",
		SilenceUsage: true,
		RunE: func(_ *cobra.Command, _ []string) error {
			return errors.New("expected a subcommand: backup or restore")
		},
	}
	root.AddCommand(newBackupCmd(homeDir))
	root.AddCommand(newRestoreCmd(homeDir))

	return root
}

// newBackupCmd builds the `backup` subcommand.
func newBackupCmd(homeDir string) *cobra.Command {
	var configPath, backupDirOverride string

	// only the fields backupctl's CLI uses are set; the rest default to cobra's zero values.
	//
	//nolint:exhaustruct
	cmd := &cobra.Command{
		Use:          "backup",
		Short:        "Copy $HOME into the backup directory",
		SilenceUsage: true,
		RunE: func(_ *cobra.Command, _ []string) error {
			cfg, err := LoadConfig(configPath)
			if err != nil {
				return err
			}

			if backupDirOverride != "" {
				cfg.BackupDir = backupDirOverride
			}

			result, err := RunBackup(cfg, homeDir, promptAndConfirmPassphrase)
			printBackupSummary(result)

			return err
		},
	}
	cmd.Flags().StringVar(&configPath, "config", "config.yaml", "path to config.yaml")
	cmd.Flags().StringVar(&backupDirOverride, "backup-dir", "", "override backup_dir from config")

	return cmd
}

// newRestoreCmd builds the `restore` subcommand.
func newRestoreCmd(homeDir string) *cobra.Command {
	var configPath, backupDirOverride string

	// only the fields backupctl's CLI uses are set; the rest default to cobra's zero values.
	//
	//nolint:exhaustruct
	cmd := &cobra.Command{
		Use:          "restore",
		Short:        "Copy the backup directory into $HOME",
		SilenceUsage: true,
		RunE: func(_ *cobra.Command, _ []string) error {
			cfg, err := LoadConfig(configPath)
			if err != nil {
				return err
			}

			backupDir := cfg.BackupDir
			if backupDirOverride != "" {
				backupDir = backupDirOverride
			}

			dirs := RestoreDirs{HomeDir: homeDir, BackupDir: backupDir}
			deps := RestoreIO{Passphrase: promptPassphrase, Confirm: confirmTyped, Out: os.Stdout}

			result, err := RunRestore(cfg, dirs, deps)
			if err != nil {
				return err
			}

			printRestoreSummary(result)

			if len(result.Failed) > 0 {
				return fmt.Errorf("%d item(s) failed to restore", len(result.Failed))
			}

			return nil
		},
	}
	cmd.Flags().StringVar(&configPath, "config", "config.yaml", "path to config.yaml")
	cmd.Flags().StringVar(&backupDirOverride, "backup-dir", "", "override backup_dir from config")

	return cmd
}

// readPassword shows prompt and reads a line from the terminal without echo.
func readPassword(prompt string) (string, error) {
	fmt.Fprint(os.Stderr, prompt)

	// Stdin's fd is always small and non-negative in practice; this conversion cannot overflow.
	//
	//nolint:gosec
	b, err := term.ReadPassword(int(os.Stdin.Fd()))

	fmt.Fprintln(os.Stderr)

	if err != nil {
		return "", err
	}

	return string(b), nil
}

// promptPassphrase asks once for the passphrase; used by restore.
func promptPassphrase() (string, error) {
	return readPassword("Passphrase for encrypted secrets: ")
}

// confirmedPassphrase prompts twice.
func confirmedPassphrase(read func(prompt string) (string, error)) (string, error) {
	first, err := read("Passphrase for encrypted secrets: ")
	if err != nil {
		return "", err
	}

	if first == "" {
		return "", errors.New("passphrase must not be empty")
	}

	second, err := read("Confirm passphrase: ")
	if err != nil {
		return "", err
	}

	if first != second {
		return "", errors.New("passphrases do not match, nothing was written")
	}

	return first, nil
}

// promptAndConfirmPassphrase asks twice for the passphrase; used by backup.
func promptAndConfirmPassphrase() (string, error) {
	return confirmedPassphrase(readPassword)
}

// confirmTyped shows prompt and requires the user to type "restore" exactly.
func confirmTyped(prompt string) bool {
	_, _ = fmt.Fprint(os.Stdout, prompt)

	reader := bufio.NewReader(os.Stdin)
	line, _ := reader.ReadString('\n')

	return strings.TrimSpace(line) == "restore"
}

// printBackupSummary prints counts and per-item detail for a backup run.
func printBackupSummary(res Result) {
	fmt.Printf(
		"Backup summary: %d succeeded, %d skipped, %d failed\n",
		len(res.Succeeded),
		len(res.Skipped),
		len(res.Failed),
	)

	for _, n := range res.Skipped {
		fmt.Printf("  skipped (source not found): %s\n", n)
	}

	for _, f := range res.Failed {
		fmt.Printf("  failed: %s: %v\n", f.Name, f.Err)
	}
}

// printRestoreSummary prints counts and per-item detail for a restore run.
func printRestoreSummary(res Result) {
	fmt.Printf(
		"Restore summary: %d restored, %d skipped, %d failed\n",
		len(res.Succeeded),
		len(res.Skipped),
		len(res.Failed),
	)

	for _, n := range res.Skipped {
		fmt.Printf("  skipped (not present in backup): %s\n", n)
	}

	for _, f := range res.Failed {
		fmt.Printf("  failed: %s: %v\n", f.Name, f.Err)
	}
}
