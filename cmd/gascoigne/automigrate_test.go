package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"testing"

	"go.yaml.in/yaml/v3"

	"github.com/gascoigne-ai/gascoigne-cli/internal/config"
)

const preWebConfig = "# mine\noptimizers:\n  html: { links: false }\nrouter:\n  default: [html]\n"

// userConfigWith writes the sandboxed user config and returns its path.
func userConfigWith(t *testing.T, text string) string {
	t.Helper()
	sandbox(t)
	t.Setenv("GASCOIGNE_CONFIG", "")
	dir, err := os.UserConfigDir()
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "gascoigne", "config.yaml")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func bytesOf(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestFirstLoadMigratesUserConfig(t *testing.T) {
	path := userConfigWith(t, preWebConfig)

	data, err := configData("")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := config.Parse(data); err != nil {
		t.Fatalf("migrated config does not load: %v", err)
	}
	got := bytesOf(t, path)
	var file struct {
		Optimizers map[string]map[string]any `yaml:"optimizers"`
		Router     struct{ Default []string }
	}
	if err := yaml.Unmarshal(got, &file); err != nil {
		t.Fatal(err)
	}
	if file.Optimizers["web"]["html"] == nil || !slices.Equal(file.Router.Default, []string{"web"}) {
		t.Fatalf("config not rewritten:\n%s", got)
	}
	if bak := bytesOf(t, path+".bak"); string(bak) != preWebConfig {
		t.Fatalf("backup is not the original:\n%s", bak)
	}
	if info, err := os.Stat(path); err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("mode not kept: %v %v", info.Mode(), err)
	}

	if _, err := configData(""); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(bytesOf(t, path), got) || string(bytesOf(t, path+".bak")) != preWebConfig {
		t.Fatal("a second load wrote again")
	}
}

func TestAutoMigrationLeavesTheFileAlone(t *testing.T) {
	tests := []struct {
		name  string
		text  string
		load  func(t *testing.T, path string) error
		fails bool
	}{
		{
			name: "named by GASCOIGNE_CONFIG",
			text: preWebConfig,
			load: func(t *testing.T, path string) error {
				t.Setenv("GASCOIGNE_CONFIG", path)
				_, err := configData("")
				return err
			},
		},
		{
			name:  "has a setting this version would drop",
			text:  preWebConfig + "no_such_setting: 1\n",
			load:  func(*testing.T, string) error { _, err := configData(""); return err },
			fails: true,
		},
		{
			name: "upgrade -n",
			text: preWebConfig,
			load: func(*testing.T, string) error { return cmdUpgrade(context.Background(), []string{"-n"}) },
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			path := userConfigWith(t, tt.text)
			if err := tt.load(t, path); (err != nil) != tt.fails {
				t.Fatalf("err = %v, want failure %v", err, tt.fails)
			}
			if string(bytesOf(t, path)) != tt.text || fileExists(path+".bak") {
				t.Fatalf("file touched:\n%s", bytesOf(t, path))
			}
		})
	}
}

func TestAutoMigrationKeepsSymlinks(t *testing.T) {
	path := userConfigWith(t, preWebConfig)
	target := filepath.Join(t.TempDir(), "dotfiles.yaml")
	if err := os.Rename(path, target); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, path); err != nil {
		t.Skip("no symlinks:", err)
	}
	if _, err := configData(""); err != nil {
		t.Fatal(err)
	}
	if string(bytesOf(t, target)) != preWebConfig {
		t.Fatal("rewrote through a symlink")
	}
}

// Hooks of parallel tool calls load the config at once: none may see half a
// file, and the backup must stay the original.
func TestAutoMigrationUnderParallelLoads(t *testing.T) {
	for range 20 {
		path := userConfigWith(t, preWebConfig)
		var wg sync.WaitGroup
		for range 8 {
			wg.Go(func() {
				data, err := configFile("")
				if err == nil {
					_, err = config.Parse(data)
				}
				if err != nil {
					t.Error(err)
				}
			})
		}
		wg.Wait()
		if bak := bytesOf(t, path+".bak"); string(bak) != preWebConfig {
			t.Fatalf("backup is not the original:\n%s", bak)
		}
	}
}
