package main

import (
	"bytes"
	"cmp"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/gascoigne-ai/gascoigne-cli/component"
	"github.com/gascoigne-ai/gascoigne-cli/configs"
	"github.com/gascoigne-ai/gascoigne-cli/internal/config"
	"github.com/gascoigne-ai/gascoigne-cli/internal/prose"
)

// configData is the config to run: the built-in defaults with a config file
// laid over them (-config, $GASCOIGNE_CONFIG, else the user's). On first run
// the user's file is created from the commented template, so every setting
// is there to read and change while the defaults still apply.
//
// The experimental prose setting also switches its optimizer on, and setup's
// model choice wins over the file, so the config that is sent to the
// background server carries both.
func configData(path string) ([]byte, error) {
	data, err := configFile(path)
	if err != nil {
		return nil, err
	}
	var over string
	if experimentalOn("prose") {
		over += "    enabled: true\n"
	}
	if m := readPrefs().ProseModel; m != "" {
		over += "    model: " + m + "\n"
	}
	if over == "" {
		return data, nil
	}
	return overlay(data, []byte("optimizers:\n  prose:\n"+over))
}

// configFile is configData as the files say it.
func configFile(path string) ([]byte, error) {
	path, own := configPath(path)
	if path == "" {
		return configs.Default, nil
	}
	if own {
		if err := writeUserConfig(path); err != nil {
			fmt.Fprintln(os.Stderr, "gascoigne: could not write a config template:", err)
			return configs.Default, nil
		}
	}
	over, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	if _, err := config.CheckVersion(over); err != nil {
		return nil, fmt.Errorf("config %s: %w", path, err)
	}
	if own && !bytes.Equal(over, configs.User) {
		over = refreshTemplate(path, over)
		migrateUserConfig(path, over)
		if bad := unknownSettings(over); len(bad) > 0 {
			return nil, fmt.Errorf("config %s: not settings in this version: %s; gascoigne config -upgrade drops them (old file kept as .bak)", path, strings.Join(bad, ", "))
		}
	}
	data, err := overlay(configs.Default, over)
	if err != nil {
		return nil, fmt.Errorf("config %s: %w", path, err)
	}
	return data, nil
}

// configProseModel is the prose model the config chooses (optimizers.prose.model).
func configProseModel() string {
	data, err := configData("")
	if err != nil {
		return prose.Kompress
	}
	var c struct {
		Optimizers struct {
			Prose struct {
				Model string `yaml:"model"`
			} `yaml:"prose"`
		} `yaml:"optimizers"`
	}
	if yaml.Unmarshal(data, &c) != nil {
		return prose.Kompress
	}
	return cmp.Or(c.Optimizers.Prose.Model, prose.Kompress)
}

// configExperimental is the config's experimental list. A config that
// does not load enables nothing; the commands that run it say why.
func configExperimental() []string {
	data, err := configFile("")
	if err != nil {
		return nil
	}
	var c struct {
		Experimental []string `yaml:"experimental"`
	}
	if yaml.Unmarshal(data, &c) != nil {
		return nil
	}
	return c.Experimental
}

// projectConfigName is the per-repo settings file, laid over the user's.
const projectConfigName = ".gascoigne.yaml"

// projectConfigPath finds projectConfigName from dir up to the git root (the
// first directory holding .git); without a git root only dir is searched, so
// a stray file in a parent of a plain directory never applies. "" if none.
func projectConfigPath(dir string) string {
	inRepo := gitRootAbove(dir)
	for {
		p := filepath.Join(dir, projectConfigName)
		if fileExists(p) {
			return p
		}
		up := filepath.Dir(dir)
		if !inRepo || fileExists(filepath.Join(dir, ".git")) || up == dir {
			return ""
		}
		dir = up
	}
}

// gitRootAbove reports whether dir or a parent holds .git.
func gitRootAbove(dir string) bool {
	for {
		if fileExists(filepath.Join(dir, ".git")) {
			return true
		}
		up := filepath.Dir(dir)
		if up == dir {
			return false
		}
		dir = up
	}
}

// withProject lays the project file found from the working directory over
// data. The result is what the server hashes, so repos with different files
// get different warm pipelines. The file is decoded strictly on its own
// first, so an error names it instead of the merged document.
func withProject(data []byte) ([]byte, error) {
	dir, err := os.Getwd()
	if err != nil {
		return data, nil
	}
	path := projectConfigPath(dir)
	if path == "" {
		return data, nil
	}
	over, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("project config %s: %w", path, err)
	}
	if _, err := config.CheckVersion(over); err != nil {
		return nil, fmt.Errorf("project config %s: %w", path, err)
	}
	alone, err := overlay(configs.Default, over)
	var cfg *config.Config
	if err == nil {
		cfg, err = config.Parse(alone)
	}
	if err == nil {
		err = denyExternal(cfg)
	}
	if err != nil {
		return nil, fmt.Errorf("project config %s: %w", path, err)
	}
	return overlay(data, over)
}

// denyExternal refuses external optimizers in a project file: they run
// commands, and a repository must not choose which commands run on a
// machine. They belong in the user's config, -config or -set.
func denyExternal(cfg *config.Config) error {
	for id := range cfg.Optimizers {
		if cid, _ := component.ParseID(id); cid.Type == "external" {
			return fmt.Errorf("optimizer %s runs a command, so it is only allowed in your own config (-config, $GASCOIGNE_CONFIG, the user config) or -set", id)
		}
	}
	return nil
}

// configPath is the config file to read (-config, $GASCOIGNE_CONFIG, else
// the user's) and whether it is the user's own, which gascoigne writes and
// upgrades. "" when there is no user config dir.
func configPath(flag string) (path string, own bool) {
	if p := cmp.Or(flag, os.Getenv("GASCOIGNE_CONFIG")); p != "" {
		return p, false
	}
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", false
	}
	return filepath.Join(dir, "gascoigne", "config.yaml"), true
}

// refreshTemplate brings a user config that sets nothing up to this
// version's template, so new settings show up in it. A file with settings is
// left alone: gascoigne config -upgrade moves those over.
func refreshTemplate(path string, data []byte) []byte {
	var doc yaml.Node
	if yaml.Unmarshal(data, &doc) != nil || hasSettings(&doc) {
		return data
	}
	if _, _, changed, err := writeUpgrade(path); err != nil || !changed {
		return data
	}
	fmt.Fprintf(os.Stderr, "gascoigne: updated %s to this version's settings (none of yours were set)\n", path)
	return configs.User
}

// migrateUserConfig rewrites the user's config when it still names a setting
// that has been renamed, so nobody has to run config -upgrade. It leaves the
// file alone when the rewrite would drop a setting or replace a symlink. Loading
// migrates in memory either way, so a failure here is not reported.
func migrateUserConfig(path string, data []byte) {
	var doc yaml.Node
	if yaml.Unmarshal(data, &doc) != nil || !hasSettings(&doc) {
		return
	}
	if renamed, err := configs.Migrate(doc.Content[0]); err != nil || len(renamed) == 0 {
		return
	}
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() {
		return
	}
	out, renamed, dropped, err := upgradeConfig(data)
	if err != nil || len(dropped) > 0 {
		return
	}
	backup, err := writeWithBackup(path, ".bak", data, out, info.Mode().Perm())
	if err != nil {
		return
	}
	fmt.Fprintf(os.Stderr, "gascoigne: rewrote %s on the new setting names%s; to go back to an older gascoigne, restore %s\n", path, renamedNote(renamed), backup)
}

// writeUserConfig creates path from the template unless it exists.
func writeUserConfig(path string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if errors.Is(err, fs.ErrExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if _, err := f.Write(configs.User); err != nil {
		f.Close()
		return err
	}
	fmt.Fprintf(os.Stderr, "gascoigne: wrote %s (every setting commented out: defaults apply)\n", path)
	return f.Close()
}

// overlay and plain live in configs so the embedded library merges the same way.
var (
	overlay = configs.Overlay
	plain   = configs.Plain
)
