package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"gopkg.in/yaml.v3"
)

// ItemType identifies how an Item is backed up and restored.
type ItemType string

const (
	// TypeFile copies a single file, preserving its relative path under $HOME.
	TypeFile ItemType = "file"
	// TypeDir recursively copies a directory, honoring Exclude.
	TypeDir ItemType = "dir"
	// TypeSecret age-encrypts a file directly, or tars a directory first and
	// encrypts that.
	TypeSecret ItemType = "secret"
	// TypeArchive tars and gzips a directory into a single file.
	TypeArchive ItemType = "archive"
)

// Item is one entry in Config.Items: a single path under $HOME to back up.
type Item struct {
	Name     string   `yaml:"name"`               // unique identifier for logs and the restore plan
	Type     ItemType `yaml:"type"`               // how this item is backed up and restored
	Path     string   `yaml:"path"`               // relative to $HOME
	Exclude  []string `yaml:"exclude,omitempty"`  // glob patterns skipped at any depth (type=dir only)
	Disabled bool     `yaml:"disabled,omitempty"` // false (default) means enabled
}

// Config is the top-level shape of config.yaml.
type Config struct {
	BackupDir string `yaml:"backup_dir"` // where backup writes to and restore reads from
	Items     []Item `yaml:"items"`      // everything to back up
}

// LoadConfig reads and validates the YAML file at path.
func LoadConfig(path string) (Config, error) {
	// backupctl's entire purpose is loading a user-configured config path.
	//
	//nolint:gosec
	data, err := os.ReadFile(path)
	if err != nil {
		return Config{}, fmt.Errorf("reading config %s: %w", path, err)
	}

	var cfg Config
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		return Config{}, fmt.Errorf("parsing config %s: %w", path, err)
	}

	if err := cfg.Validate(); err != nil {
		return Config{}, fmt.Errorf("invalid config %s: %w", path, err)
	}

	return cfg, nil
}

// HasEnabledSecret reports whether c has any enabled type=secret item.
func (c Config) HasEnabledSecret() bool {
	for _, item := range c.Items {
		if !item.Disabled && item.Type == TypeSecret {
			return true
		}
	}

	return false
}

// Validate checks that BackupDir is set and every item is well-formed.
func (c Config) Validate() error {
	if c.BackupDir == "" {
		return errors.New("backup_dir must not be empty")
	}

	seen := make(map[string]bool, len(c.Items))
	for _, item := range c.Items {
		if item.Name == "" {
			return errors.New("item has empty name")
		}

		if seen[item.Name] {
			return fmt.Errorf("duplicate item name: %s", item.Name)
		}

		seen[item.Name] = true

		if err := validateItem(item); err != nil {
			return err
		}
	}

	return nil
}

// validateItem checks a single Item's type and path shape.
func validateItem(item Item) error {
	switch item.Type {
	case TypeFile, TypeDir, TypeSecret, TypeArchive:
	default:
		return fmt.Errorf("item %s: unknown type %q", item.Name, item.Type)
	}

	if item.Path == "" {
		return fmt.Errorf("item %s: path must not be empty", item.Name)
	}

	if filepath.IsAbs(item.Path) {
		return fmt.Errorf(
			"item %s: path must be relative to $HOME, got absolute path %q",
			item.Name,
			item.Path,
		)
	}

	cleaned := filepath.Clean(item.Path)
	if cleaned == "." {
		return fmt.Errorf(
			"item %s: path must not be $HOME itself: %q",
			item.Name,
			item.Path,
		)
	}

	if cleaned == ".." || strings.HasPrefix(cleaned, "../") {
		return fmt.Errorf(
			"item %s: path must not escape $HOME: %q",
			item.Name,
			item.Path,
		)
	}

	if len(item.Exclude) > 0 && item.Type != TypeDir {
		return fmt.Errorf(
			"item %s: exclude is only valid for type=dir",
			item.Name,
		)
	}

	return nil
}
