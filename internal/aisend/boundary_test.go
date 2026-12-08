package aisend

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

const module = "github.com/forgen-team/chiron/"

// modelPackages hold or build generation clients. Only the packages below may
// import them, so every model call has to go through Send (단일 진입점).
var modelPackages = []string{"internal/llm", "internal/claudecli", "internal/clicore"}

var mayImportClients = map[string]bool{
	"internal/aisend":    true, // the entry point itself
	"internal/llm":       true,
	"internal/claudecli": true,
	"internal/clicore":   true,
	"internal/witems":    true, // gateway health for the status banner (no generation)
	"cmd/chiron":         true, // wiring: builds the client and hands it to aisend.New
}

// statusOnly may use claudecli's status type and codes, nothing that calls the model.
var statusOnly = map[string]bool{"internal/http/handlers": true}

// 슬랙: 맥 수집기(internal/collector)가 Slack 읽기 API 로 읽어 올리고,
// slackpull 은 받은 원문을 다른 기록처럼 Send(가명 처리)로만 보낸다. 예전 'AI 도구로 슬랙 읽기'
// 예외(slackpull 의 claudecli.Slack* 허용)는 없어졌다 — slackpull·collector 도 모델 패키지를 import 할 수 없다.

func TestOnlyAisendReachesTheModel(t *testing.T) {
	root := repoRoot(t)
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() && (d.Name() == "node_modules" || d.Name() == "web" || strings.HasPrefix(d.Name(), ".")) {
			return filepath.SkipDir
		}
		if d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		rel, _ := filepath.Rel(root, filepath.Dir(path))
		for _, v := range violations(t, path, filepath.ToSlash(rel)) {
			t.Error(v)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func violations(t *testing.T, path, pkg string) []string {
	t.Helper()
	f, err := parser.ParseFile(token.NewFileSet(), path, nil, 0)
	if err != nil {
		t.Fatalf("parse %s: %v", path, err)
	}
	var out []string
	for _, imp := range f.Imports {
		target, _ := strconv.Unquote(imp.Path.Value)
		target = strings.TrimPrefix(target, module)
		if !isModelPackage(target) || mayImportClients[pkg] {
			continue
		}
		if statusOnly[pkg] && target == "internal/claudecli" {
			out = append(out, selectorViolations(path, f, localName(imp, target), statusName)...)
			continue
		}
		out = append(out, path+" imports "+target+": model calls must go through aisend.Send")
	}
	return out
}

func isModelPackage(p string) bool {
	for _, m := range modelPackages {
		if p == m {
			return true
		}
	}
	return false
}

func localName(imp *ast.ImportSpec, target string) string {
	if imp.Name != nil {
		return imp.Name.Name
	}
	return filepath.Base(target)
}

// statusName allows claudecli.Status and claudecli.Code* only.
func statusName(sel string) bool { return sel == "Status" || strings.HasPrefix(sel, "Code") }

// selectorViolations reports every claudecli.X the package uses that allowed rejects.
func selectorViolations(path string, f *ast.File, name string, allowed func(string) bool) []string {
	var out []string
	ast.Inspect(f, func(n ast.Node) bool {
		sel, ok := n.(*ast.SelectorExpr)
		if !ok {
			return true
		}
		if id, ok := sel.X.(*ast.Ident); ok && id.Name == name && !allowed(sel.Sel.Name) {
			out = append(out, path+" uses "+name+"."+sel.Sel.Name+": not allowed in this package")
		}
		return true
	})
	return out
}

func repoRoot(t *testing.T) string {
	t.Helper()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatal("go.mod not found")
		}
		dir = parent
	}
}

// TestBoundaryCheckCatchesDirectUse guards the guard: a passing walk proves
// nothing unless the check reports a real violation.
func TestBoundaryCheckCatchesDirectUse(t *testing.T) {
	dir := t.TempDir()
	write := func(name, src string) string {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte(src), 0o600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	direct := write("a.go", "package x\nimport \"github.com/forgen-team/chiron/internal/llm\"\nvar _ llm.MessagesRequest\n")
	if len(violations(t, direct, "internal/meetings")) == 0 {
		t.Fatal("a direct llm import outside aisend was not reported")
	}
	client := write("b.go", "package x\nimport \"github.com/forgen-team/chiron/internal/claudecli\"\nvar _ = claudecli.New\n")
	if len(violations(t, client, "internal/http/handlers")) == 0 {
		t.Fatal("claudecli.New in a status-only package was not reported")
	}
	for _, pkg := range []string{"internal/slackpull", "internal/collector"} {
		for _, src := range []string{client, write("q.go", "package x\nimport \"github.com/forgen-team/chiron/internal/claudecli\"\nvar _ claudecli.Status\n")} {
			if len(violations(t, src, pkg)) == 0 {
				t.Fatalf("%s importing claudecli was not reported", pkg)
			}
		}
		gen := write("c.go", "package x\nimport \"github.com/forgen-team/chiron/internal/llm\"\nvar _ llm.MessagesRequest\n")
		if len(violations(t, gen, pkg)) == 0 {
			t.Fatalf("a direct llm import in %s was not reported", pkg)
		}
	}
}
