package detect

import (
	"slices"
	"testing"

	"github.com/gascoigne-ai/gascoigne-cli/payload"
)

func TestFromCmd(t *testing.T) {
	tests := []struct{ cmd, want string }{
		{"go test ./...", GoTest},
		{"find . -ls", LS}, // inode and blocks before the mode
		{"find . -name x", Paths},
		{"cat web/index.html", Code}, // a page when fetched, source when read from disk
		{"sed -n 1,40p templates/base.html", Code},
		// a pipe's later stages only filter the output: the first one says what it is
		{"sed -n 1,243p cmd/x/dashboard.html | cut -c1-220", Code},
		{"cat web/index.html | head -40", Code},
		{"cd web && cat index.html | head", Code},
		{"cat a.html; cat b.go", Code},
		// Regression: the last file's type was given to the whole output, so source followed by
		// package.json went to the json optimizer, which failed on the source.
		{"cat src/index.ts package.json", ""},
		{"cat package.json src/index.ts", ""},
		{"cat a.go b.go", Code},
		{"cat a.json b.json", JSON},
		{"sed -n 10,20p main.go | head -5", Code},
		{"go test ./... | tail -5", GoTest},
		{"coverage report -m", Coverage},
		{"npx nyc report", Coverage},
		{"pytest --cov=shop", Pytest},                // failures matter more than the table
		{`grep -n "a|b" x.go | head`, "search/grep"}, // a pipe inside quotes is not a stage
		{"sed -n 10,20p main.go", Code},
		{"go test -json ./...", GoTestJSON},
		{"go list -m all", "pkg/list"},
		{"go list -m -u all", "pkg/list"},
		{"go list -m -json all", ""}, // JSON stream: sniffed as data/json, not a name-version list
		{"pacman -Qe", "pkg/list"},
		{"pip3 freeze", "pkg/list"},
		{"CGO_ENABLED=0 go build ./cmd/x", GoBuild},
		{"/usr/bin/git -C repo status", GitStatus},
		{"git log --oneline", GitLog},
		{"git show HEAD", Diff},
		{"git push origin main", GitRemote},
		{"git merge --ff-only origin/main", GitStat},
		{"git rebase --stat main", GitStat},
		{"git cherry-pick abc1234", GitStat},
		{"git commit -m wip", GitStat},
		{"git checkout feature", GitStat},
		{"git stash pop", GitStat},
		{"git stash list", GitRefs}, // guards: neighbours keep their dialect
		{"git stash show -p", Diff},
		{"git pull --rebase", GitRemote},
		{"git reflog -n 30", GitRefs},
		{"terraform init -upgrade", TerraformInit},
		{"tofu validate", TerraformValidate},
		{"terragrunt state list", TerraformState},
		{"terraform output -json", TerraformOutput},
		{"terraform state show aws_s3_bucket.a", ""},
		{"terraform plan -out=tf.plan", Terraform},
		{"git stash list", GitRefs},
		{"git stash show -p", Diff}, // longer pattern wins over "git stash list"
		{"git tag -n", GitRefs},
		{"git worktree list", GitRefs},
		{"git remote -v", GitRefs},
		{"git remote add origin x", ""},
		{"git shortlog -sn HEAD", GitRefs},
		{"git for-each-ref refs/heads", GitRefs},
		{"git submodule status", GitRefs},
		{"git diff --stat main~2 main", Diff},
		{"git grep -n foo", GitGrep},
		{"npm install", NPM},
		{"pnpm test", ""},
		{"pnpm install", PNPM},
		{"pip install -r requirements.txt", Pip},
		{"sudo apt-get install -y jq", OSPkg},
		{"go get example.com/x", GoMod},
		{"go mod tidy", GoMod},
		{"go mod graph", "pkg/gomodgraph"}, // more specific than "go mod"
		{"npm ls --all", "pkg/tree"},
		{"npm list --depth=2", "pkg/tree"},
		{"pnpm why debug", "pkg/tree"},
		{"pnpm list --depth Infinity", "pkg/tree"},
		{"pipdeptree -p requests", "pkg/tree"},
		{"uv tree --depth 2", "pkg/tree"},
		{"poetry show --tree", "pkg/tree"},
		{"poetry show requests", ""},
		{"cd web && npm ls", "pkg/tree"},
		{"bun test", BunTest},
		{"bun install", BunInstall},
		{"yarn", Yarn},
		{"yarn --frozen-lockfile", Yarn},
		{"yarn add left-pad", Yarn},
		{"yarn tsc --noEmit", ""},
		{"yarn test", ""},
		{"bun", BunInstall},
		{"bun run test", ""},
		{"kubectl -n prod get pods", K8sGet},
		{"kubectl get pods -o yaml", K8sManifest},
		{"kubectl get deploy -oyaml", K8sManifest},
		{"kubectl get events -A", K8sEvents},
		{"kubectl describe pod web-1", K8sDescribe},
		{"helm status shop", Helm},
		{"npx --yes nx run-many -t build", NX},
		{"npx nx run-many -t build", NX},
		{"npx tsc --noEmit", TSC},
		{"npx vitest run", Vitest},
		{"uv run pytest -x", Pytest},
		{"python3 -m pytest", Pytest},
		{"bundle exec rspec", RSpec},
		{"cargo test", CargoTest},
		{"rg -n TODO", RG},
		{"sudo ls -la /usr/lib", LS},
		{"cat main.go", Code},
		{"cat data.json", JSON},
		{"head -50 app.log", Log},
		{"go run .", ""},
		{"make", Make},
		{"", ""},
	}
	for _, tt := range tests {
		if got := FromCmd(tt.cmd); got != tt.want {
			t.Errorf("FromCmd(%q) = %q, want %q", tt.cmd, got, tt.want)
		}
	}
}

func TestCommand(t *testing.T) {
	tests := map[string]string{
		"go test -v ./...":         "go test",
		"/usr/bin/git -C x log -3": "git log",
		"npx nx run-many -t build": "nx run-many",
		"ls -la /usr/lib":          "ls",
		"cat a/b.go":               "cat",
		"FOO=1 sudo npm ci":        "npm ci",
		"cd api && go test ./...":  "go test",
		"cd a; export X=1; make":   "make",
		// Chains the dashboard's command breakdown once labelled "cd" or "for":
		"S=/tmp/x; cd api && go test ./...":           "go test",
		"A=1 B=2; cd api; make eval":                  "make eval",
		"for f in a b; do go vet $f; done":            "go vet",
		"cd x && for f in *.go; do gofmt -l $f; done": "gofmt",
		`git commit -m "fix a && b"`:                  "git commit",
		"cd a 2>&1 && ls -la":                         "ls",
		"cd a || exit 1; go build ./...":              "go build",
		"cd a\ngo test ./...":                         "go test",
		"":                                            "",
	}
	for in, want := range tests {
		if got := Command(in); got != want {
			t.Errorf("Command(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestFromFileAndMIME(t *testing.T) {
	if got := fromFile("/a/b.TSX"); got != Code {
		t.Errorf("fromFile tsx = %q", got)
	}
	if got := fromFile("x.unknown"); got != "" {
		t.Errorf("fromFile unknown = %q", got)
	}
	if got := fromMIME("text/html; charset=utf-8"); got != HTML {
		t.Errorf("fromMIME html = %q", got)
	}
}

func TestSniff(t *testing.T) {
	tests := []struct{ name, text, want string }{
		{"empty", " \n", Text},
		{"json", `{"a": [1, 2]}`, JSON},
		{"json array", "[\n {\"a\":1}\n]\n", JSON},
		{"ndjson", "{\"a\":1}\n{\"a\":2}\n", NDJSON},
		{"json stream", "{\n \"a\": 1\n}\n{\n \"a\": 2\n}\n", JSON},
		{"log not grep", "2026-10-01T12:00:00.1Z INFO a\n2026-10-01T12:00:01.2Z INFO b\n", Log},
		{"go test json", `{"Time":"x","Action":"run","Package":"p","Test":"T"}` + "\n", GoTestJSON},
		{"html", "<!DOCTYPE html>\n<html><body>x</body></html>", HTML},
		{"diff", "diff --git a/x b/x\nindex 1..2\n--- a/x\n+++ b/x\n@@ -1 +1 @@\n-a\n+b\n", Diff},
		{"git log", "commit 0123456789abcdef0123456789abcdef01234567\nAuthor: A <a@b>\n", GitLog},
		{"git status", "On branch main\nnothing to commit, working tree clean\n", GitStatus},
		{"go test", "=== RUN   TestX\n--- PASS: TestX (0.00s)\nPASS\nok  \tpkg\t0.1s\n", GoTest},
		{"go build", "# example.com/x\n./main.go:3:2: undefined: foo\n", GoBuild},
		{"tsc", "src/a.ts(3,5): error TS2322: Type 'string' is not assignable\n", TSC},
		{"bun", "bun test v1.2.0 (abc)\n", BunTest},
		{"nx", "\n > nx run app:build\n\n NX   Successfully ran target build for 3 projects\n", NX},
		{"jest", "PASS src/a.test.ts\nFAIL src/b.test.ts\nTests:       1 failed, 3 passed, 4 total\n", JSTest},
		{"npm", "npm warn deprecated inflight@1.0.6: leaks\nadded 120 packages in 3s\n", NPM},
		{"npm verbose", "npm http fetch GET 200 https://registry.npmjs.org/ms 12ms (cache hit)\n", NPM},
		{"grep", "a.go:12:func x()\nb.go:3:var y\nc.go:9:  z\n", Grep},
		{"ls", "total 8\ndrwxr-xr-x 2 u g 4096 Oct 1 12:00 .\n-rw-r--r-- 1 u g 12 Oct 1 12:00 a.txt\n", LS},
		{"log", "2026-10-01 12:00:00 INFO start\n2026-10-01 12:00:01 ERROR boom\n", Log},
		{"go code", "package main\n\nfunc main() {}\n", Code},
		{"python", "import os\n\ndef main():\n    pass\n", Code},
		{"ansi go test", "\x1b[32m=== RUN   TestX\x1b[0m\n", GoTest},
		{"prose", "Hello there.\nJust some words.\n", Text},
		{"coverage.py table", "Name        Stmts   Miss  Cover\n-------------------------------\nshop/a.py      10      2    80%\nTOTAL          10      2    80%\n", Coverage},
		{"istanbul table", "-----|---------|---------\nFile | % Stmts | % Lines\n-----|---------|---------\nAll files | 80 | 80\n", Coverage},
		// the runner's dialect keeps failures that sit next to the table
		{"pytest with coverage", "=== test session starts ===\ncollected 1 item\nName        Stmts   Miss  Cover\nTOTAL          10      2    80%\n=== 1 passed in 0.1s ===\n", Pytest},
		{"jest with coverage", "PASS src/a.test.ts\nFile | % Stmts | % Lines\nTests:       1 passed, 1 total\n", JSTest},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := Sniff(tt.text); got != tt.want {
				t.Fatalf("Sniff = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestDetectPrecedence(t *testing.T) {
	// cmd wins over content; content wins when cmd unknown.
	if got := Detect(`{"a":1}`, Hints{Cmd: "git log"}); got != GitLog {
		t.Errorf("cmd precedence = %q", got)
	}
	if got := Detect(`{"a":1}`, Hints{Cmd: "curl https://x"}); got != JSON {
		t.Errorf("sniff fallback = %q", got)
	}
	if got := Detect("<p>x</p>", Hints{MIME: "text/html"}); got != HTML {
		t.Errorf("mime = %q", got)
	}
}

// HTML read from disk, or printed by anything but a fetcher, is source: only a
// fetched page is converted to markdown.
func TestHTMLSourceIsNotAPage(t *testing.T) {
	page := "<!doctype html>\n<html><head><title>T</title></head><body><p>x</p></body></html>"
	tests := []struct {
		name string
		h    Hints
		want string
	}{
		{"no command: stdin or a fetch tool", Hints{}, HTML},
		{"a mime type says page", Hints{MIME: "text/html"}, HTML},
		{"curl", Hints{Cmd: "curl -s https://x"}, HTML},
		{"curl into head", Hints{Cmd: "curl -s https://x | head -c 4000"}, HTML},
		{"wget to stdout", Hints{Cmd: "wget -qO- https://x"}, HTML},
		{"file read through a pipe", Hints{Cmd: "sed -n 1,243p index.html | cut -c1-220"}, Code},
		{"a script printing markup", Hints{Cmd: "python3 gen.py | cut -c1-220"}, Code},
		{"an unknown program", Hints{Cmd: "./render --html"}, Code},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := Detect(page, tt.h); got != tt.want {
				t.Fatalf("got %q, want %q", got, tt.want)
			}
		})
	}
	if !ReadsFile("sed -n 1,243p index.html | cut -c1-220") || ReadsFile("go test ./... | tail -5") {
		t.Error("ReadsFile must look at the first stage")
	}
}

func TestLang(t *testing.T) {
	tests := []struct {
		text string
		h    Hints
		want string
	}{
		{"", Hints{File: "x.ts"}, LangCLike},
		{"", Hints{File: "x.d"}, LangCLike},
		{"", Hints{File: "x.cxx"}, LangCLike},
		{"", Hints{File: "build.sc"}, LangCLike},
		{"pub fn run(x: u8) -> u8 {\n    x\n}\n", Hints{}, LangCLike},
		{"", Hints{Cmd: "cat src/main.go"}, LangGo},
		{"package foo\n", Hints{}, LangGo},
		{"#!/bin/bash\necho\n", Hints{}, LangShell},
		{"import x from 'y'\n", Hints{}, LangCLike},
		{"plain words\n", Hints{}, ""},
	}
	for _, tt := range tests {
		if got := Lang(tt.text, tt.h); got != tt.want {
			t.Errorf("Lang(%q, %+v) = %q, want %q", tt.text, tt.h, got, tt.want)
		}
	}
}

func TestRefine(t *testing.T) {
	manifest := "apiVersion: v1\nkind: Pod\nmetadata:\n  name: x\n"
	for _, c := range []struct{ text, cmd, file, want string }{
		{manifest, "cat pod.yaml", "", K8sManifest},
		{manifest, "", "pod.yml", K8sManifest},
		{"name: x\nitems: [1, 2]\n", "", "values.yaml", YAML},
		{`{"Reservations": [], "OwnerId": "1"}`, "", "out.json", AWS},
		{`{"a": 1}`, "", "out.json", JSON},
	} {
		if got := Detect(c.text, Hints{Cmd: c.cmd, File: c.file}); got != c.want {
			t.Errorf("%q %q: got %s, want %s", c.cmd, c.file, got, c.want)
		}
	}
}

func TestOutputFamilies(t *testing.T) {
	tests := []struct {
		cmd  string
		want []string
	}{
		{"go test ./...", []string{"test"}},
		{"cd api && go test ./...", []string{"test"}},
		{"go test ./...; git status", []string{"test", "vcs"}},
		{"go test; echo ---; go test -v", []string{"test"}},
		{"go test; pytest", []string{"test"}}, // same family, other dialect
		{"for d in a b; do go test ./$d; git status; done", []string{"test", "vcs"}},
		{"for d in a b; do go test ./$d; done", []string{"test"}},
		{"(go test; git status)", []string{"test", "vcs"}},
		{"go test | tail -5; git log | head", []string{"test", "vcs"}},
		{`echo "a; git status"`, nil},
		{"./script.sh; ./other.sh", nil},
		{"", nil},
	}
	for _, tt := range tests {
		got := OutputFamilies(tt.cmd)
		if len(got) != len(tt.want) || (len(got) > 0 && !slices.Equal(got, tt.want)) {
			t.Errorf("OutputFamilies(%q) = %v, want %v", tt.cmd, got, tt.want)
		}
	}
}

func TestFamilyMatchesPayload(t *testing.T) {
	for _, typ := range []string{"test/jest", "pkg", "", "a/b/c"} {
		if got, want := Family(typ), payload.Family(typ); got != want {
			t.Errorf("Family(%q) = %q, payload.Family = %q", typ, got, want)
		}
	}
}
