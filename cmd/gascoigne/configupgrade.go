package main

import (
	"bytes"
	"fmt"
	"os"
	"slices"

	"go.yaml.in/yaml/v3"

	"github.com/gascoigne-ai/gascoigne-cli/configs"
	"github.com/gascoigne-ai/gascoigne-cli/internal/config"
)

// keptHeader starts the settings an upgrade carried over from the old file.
const keptHeader = "## Your settings, kept by gascoigne config -upgrade (the previous file is next to this one, .bak)."

// upgradeConfig rebuilds a user config on the current template: the user's
// active settings are kept below it, settings this version no longer knows
// are left out and returned as dotted paths.
func upgradeConfig(old []byte) (out []byte, renamed, dropped []string, err error) {
	if _, err := config.CheckVersion(old); err != nil {
		return nil, nil, nil, err
	}
	var user, defaults yaml.Node
	if err := yaml.Unmarshal(old, &user); err != nil {
		return nil, nil, nil, fmt.Errorf("parse: %w", err)
	}
	if err := yaml.Unmarshal(configs.Default, &defaults); err != nil {
		return nil, nil, nil, err
	}
	if !hasSettings(&user) {
		return configs.User, nil, nil, nil
	}
	root := user.Content[0]
	// the template states the version once; the user's own would repeat the key
	if i := configs.KeyIndex(root, configs.VersionKey); i >= 0 {
		root.Content = slices.Delete(root.Content, i, i+2)
	}
	plain(root) // the old template's comments would come back above the settings
	if renamed, err = configs.Migrate(root); err != nil {
		return nil, nil, nil, err
	}
	dropped = prune(root, defaults.Content[0], "")
	if len(root.Content) == 0 {
		return configs.User, renamed, dropped, nil
	}
	kept, err := yaml.Marshal(root)
	if err != nil {
		return nil, nil, nil, err
	}
	merged, err := overlay(configs.Default, kept)
	if err != nil {
		return nil, nil, nil, err
	}
	if _, err := config.Parse(merged); err != nil {
		return nil, nil, nil, fmt.Errorf("kept settings do not load, fix them by hand: %w", err)
	}
	var b bytes.Buffer
	b.Write(configs.User)
	fmt.Fprintf(&b, "\n%s\n", keptHeader)
	b.Write(kept)
	return b.Bytes(), renamed, dropped, nil
}

// The settings checks live in configs so the embedded library applies the same ones.
var (
	hasSettings     = configs.HasSettings
	prune           = configs.Prune
	unknownSettings = configs.Unknown
)

// writeUpgrade replaces path with the upgraded config, the old one kept as
// path.bak.
func writeUpgrade(path string) (renamed, dropped []string, changed bool, err error) {
	old, err := os.ReadFile(path)
	if err != nil {
		return nil, nil, false, err
	}
	out, renamed, dropped, err := upgradeConfig(old)
	if err != nil {
		return nil, nil, false, fmt.Errorf("upgrade %s: %w", path, err)
	}
	if bytes.Equal(out, old) {
		return nil, nil, false, nil
	}
	_, err = writeWithBackup(path, ".bak", old, out, 0o644)
	return renamed, dropped, err == nil, err
}

// upgradeCmd runs gascoigne config -upgrade on the config file in use.
func upgradeCmd(flag string) error {
	path, _ := configPath(flag)
	if path == "" {
		return fmt.Errorf("config -upgrade: no config file (no user config dir)")
	}
	if !fileExists(path) {
		return fmt.Errorf("config -upgrade: %s does not exist", path)
	}
	renamed, dropped, changed, err := writeUpgrade(path)
	if err != nil {
		return err
	}
	if !changed {
		fmt.Printf("gascoigne: %s is current\n", path)
		return nil
	}
	fmt.Printf("gascoigne: upgraded %s (previous file: %s.bak)\n", path, path)
	for _, change := range renamed {
		fmt.Printf("  renamed %s\n", change)
	}
	for _, p := range dropped {
		fmt.Printf("  dropped %s: not a setting in this version\n", p)
	}
	return nil
}
