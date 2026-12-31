package app

import (
	"bytes"
	"go/ast"
	"go/format"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// TestModulesUseSafeOutboundHTTPClient 守卫所有业务模块（非测试文件）不自行构造
// http.Client / http.Transport 或直接调用 net/http 顶层出站函数，统一复用
// internal/httpx/outbound.go 的安全出站客户端，避免 SSRF 防护在多处漂移。
func TestModulesUseSafeOutboundHTTPClient(t *testing.T) {
	modulesRoot := filepath.Join("..", "modules")
	fset := token.NewFileSet()

	forbiddenSelectors := map[string]string{
		"DefaultClient":    "禁止在业务模块直接使用 http.DefaultClient，请复用 httpx.NewSafeHTTPClient",
		"DefaultTransport": "禁止在业务模块直接使用 http.DefaultTransport，请复用 httpx.NewSafeHTTPClient",
		"Get":              "禁止在业务模块直接调用 http.Get，请复用 httpx.NewSafeHTTPClient",
		"Post":             "禁止在业务模块直接调用 http.Post，请复用 httpx.NewSafeHTTPClient",
		"PostForm":         "禁止在业务模块直接调用 http.PostForm，请复用 httpx.NewSafeHTTPClient",
		"Head":             "禁止在业务模块直接调用 http.Head，请复用 httpx.NewSafeHTTPClient",
	}

	err := filepath.WalkDir(modulesRoot, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() || !strings.HasSuffix(d.Name(), ".go") || strings.HasSuffix(d.Name(), "_test.go") {
			return nil
		}

		file, err := parser.ParseFile(fset, path, nil, 0)
		if err != nil {
			t.Fatalf("解析 %s 失败: %v", path, err)
		}

		httpAliases := findImportAliases(file, "net/http")
		if len(httpAliases) == 0 {
			return nil
		}

		ast.Inspect(file, func(n ast.Node) bool {
			switch node := n.(type) {
			case *ast.CompositeLit:
				sel, ok := node.Type.(*ast.SelectorExpr)
				if !ok {
					return true
				}
				pkgIdent, ok := sel.X.(*ast.Ident)
				if !ok || !httpAliases[pkgIdent.Name] {
					return true
				}
				if sel.Sel.Name == "Client" || sel.Sel.Name == "Transport" {
					pos := fset.Position(node.Pos())
					t.Errorf("%s:%d: 禁止在业务模块直接构造 %s.%s{}，请复用 httpx.NewSafeHTTPClient", path, pos.Line, pkgIdent.Name, sel.Sel.Name)
				}
			case *ast.SelectorExpr:
				pkgIdent, ok := node.X.(*ast.Ident)
				if !ok || !httpAliases[pkgIdent.Name] {
					return true
				}
				if msg, banned := forbiddenSelectors[node.Sel.Name]; banned {
					pos := fset.Position(node.Pos())
					t.Errorf("%s:%d: %s", path, pos.Line, msg)
				}
			}
			return true
		})

		return nil
	})
	if err != nil {
		t.Fatalf("遍历 modules 目录失败: %v", err)
	}
}

// TestCalcFilesRemainPure 守卫业务模块中 *_calc.go 纯计算文件不依赖 pgx 或 net/http，
// 确保估值、净值、健康度等计算可独立于数据库做表驱动单测。
func TestCalcFilesRemainPure(t *testing.T) {
	modulesRoot := filepath.Join("..", "modules")
	fset := token.NewFileSet()

	err := filepath.WalkDir(modulesRoot, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() || !strings.HasSuffix(d.Name(), "_calc.go") {
			return nil
		}

		file, err := parser.ParseFile(fset, path, nil, parser.ImportsOnly)
		if err != nil {
			t.Fatalf("解析 %s 失败: %v", path, err)
		}

		for _, imp := range file.Imports {
			importPath, err := strconv.Unquote(imp.Path.Value)
			if err != nil {
				continue
			}
			if importPath == "net/http" || strings.HasPrefix(importPath, "github.com/jackc/pgx") {
				pos := fset.Position(imp.Pos())
				t.Errorf("%s:%d: 纯计算文件禁止 import %q", path, pos.Line, importPath)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatalf("遍历 modules 目录失败: %v", err)
	}
}

// TestPlatformPackagesDoNotImportModules 守卫 ADR 0001 单向依赖红线：
// 顶层平台包（internal/<pkg>，除 app 与 modules 外）永不 import internal/modules/*。
func TestPlatformPackagesDoNotImportModules(t *testing.T) {
	internalRoot := filepath.Join("..")
	const modulePrefix = "github.com/joelabx/mars/services/api/internal/modules/"
	fset := token.NewFileSet()

	entries, err := filepath.Glob(filepath.Join(internalRoot, "*"))
	if err != nil {
		t.Fatalf("列出 internal 子目录失败: %v", err)
	}

	for _, entry := range entries {
		name := filepath.Base(entry)
		if name == "app" || name == "modules" {
			continue
		}
		err := filepath.WalkDir(entry, func(path string, d fs.DirEntry, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			if d.IsDir() || !strings.HasSuffix(d.Name(), ".go") || strings.HasSuffix(d.Name(), "_test.go") {
				return nil
			}
			file, err := parser.ParseFile(fset, path, nil, parser.ImportsOnly)
			if err != nil {
				t.Fatalf("解析 %s 失败: %v", path, err)
			}
			for _, imp := range file.Imports {
				importPath, err := strconv.Unquote(imp.Path.Value)
				if err != nil {
					continue
				}
				if strings.HasPrefix(importPath, modulePrefix) {
					pos := fset.Position(imp.Pos())
					t.Errorf("%s:%d: 平台包禁止 import 业务模块 %q", path, pos.Line, importPath)
				}
			}
			return nil
		})
		if err != nil {
			t.Fatalf("遍历平台包 %s 失败: %v", entry, err)
		}
	}
}

func findImportAliases(file *ast.File, target string) map[string]bool {
	aliases := map[string]bool{}
	for _, imp := range file.Imports {
		importPath, err := strconv.Unquote(imp.Path.Value)
		if err != nil || importPath != target {
			continue
		}
		if imp.Name != nil {
			if imp.Name.Name != "_" && imp.Name.Name != "." {
				aliases[imp.Name.Name] = true
			}
			continue
		}
		parts := strings.Split(importPath, "/")
		aliases[parts[len(parts)-1]] = true
	}
	return aliases
}

// TestHandlersUseHttpxDualExit 守卫所有业务模块 handler 出口仅为 httpx.WriteJSON /
// httpx.WriteError，禁止直接调用 ResponseWriter.WriteHeader 或 Write（会绕过 nosniff 等统一头）。
func TestHandlersUseHttpxDualExit(t *testing.T) {
	modulesRoot := filepath.Join("..", "modules")
	fset := token.NewFileSet()

	err := filepath.WalkDir(modulesRoot, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() || strings.HasSuffix(d.Name(), "_test.go") {
			return nil
		}
		if d.Name() != "handler.go" && !strings.HasSuffix(d.Name(), "_handler.go") {
			return nil
		}

		file, err := parser.ParseFile(fset, path, nil, 0)
		if err != nil {
			t.Fatalf("解析 %s 失败: %v", path, err)
		}

		ast.Inspect(file, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			sel, ok := call.Fun.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			if sel.Sel.Name == "WriteHeader" || sel.Sel.Name == "Write" {
				pos := fset.Position(call.Pos())
				t.Errorf("%s:%d: handler 禁止直接调用 %s()，请统一使用 httpx.WriteJSON / httpx.WriteError", path, pos.Line, sel.Sel.Name)
			}
			return true
		})
		return nil
	})
	if err != nil {
		t.Fatalf("遍历 modules 目录失败: %v", err)
	}
}

// TestModuleTableOwnership 守卫 ADR 0001 模块表隔离红线：
// 任何业务模块的非测试 SQL 不得直接读写其他模块拥有的表（如 auth.users / auth.sessions / todo_* / rss_* / ledger_*）。
func TestModuleTableOwnership(t *testing.T) {
	modulesRoot := filepath.Join("..", "modules")
	fset := token.NewFileSet()

	// 表名或前缀 -> 唯一归属模块
	exactOwner := map[string]string{
		"users":           "auth",
		"sessions":        "auth",
		"user_time_zones": "worldclock",
	}
	prefixOwner := []struct {
		prefix string
		owner  string
	}{
		{"rss_", "rss"},
		{"todo_", "todo"},
		{"ledger_", "ledger"},
	}

	sqlTableRe := regexp.MustCompile(`(?i)\b(?:FROM|JOIN|INTO|UPDATE|TABLE)\s+(?:ONLY\s+)?(?:"?public"?\.)?"?([a-z][a-z0-9_]*)"?`)

	ownerOf := func(table string) string {
		tLower := strings.ToLower(table)
		if owner, ok := exactOwner[tLower]; ok {
			return owner
		}
		for _, p := range prefixOwner {
			if strings.HasPrefix(tLower, p.prefix) {
				return p.owner
			}
		}
		return ""
	}

	err := filepath.WalkDir(modulesRoot, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() || !strings.HasSuffix(d.Name(), ".go") || strings.HasSuffix(d.Name(), "_test.go") {
			return nil
		}
		rel, err := filepath.Rel(modulesRoot, path)
		if err != nil {
			return err
		}
		mod := strings.Split(filepath.ToSlash(rel), "/")[0]

		file, err := parser.ParseFile(fset, path, nil, 0)
		if err != nil {
			t.Fatalf("解析 %s 失败: %v", path, err)
		}

		ast.Inspect(file, func(n ast.Node) bool {
			lit, ok := n.(*ast.BasicLit)
			if !ok || lit.Kind != token.STRING {
				return true
			}
			raw, err := strconv.Unquote(lit.Value)
			if err != nil {
				return true
			}
			for _, m := range sqlTableRe.FindAllStringSubmatch(raw, -1) {
				table := m[1]
				owner := ownerOf(table)
				if owner != "" && owner != mod {
					pos := fset.Position(lit.Pos())
					t.Errorf("%s:%d: 模块 %q 禁止跨模块 SQL 访问 %q（归属模块 %q）", path, pos.Line, mod, table, owner)
				}
			}
			return true
		})
		return nil
	})
	if err != nil {
		t.Fatalf("遍历 modules 目录失败: %v", err)
	}
}

// TestModuleFunctionsParamCount 守卫业务模块非测试函数位置参数不超过 6 个，
// 避免长参数列表在调用处错位，超出时应收敛为具名请求/规格 struct。
// 存量超限函数登记在只减不增的 legacyAllowlist 中，待后续触及时逐步收敛。
func TestModuleFunctionsParamCount(t *testing.T) {
	const maxPositionalParams = 6
	modulesRoot := filepath.Join("..", "modules")
	fset := token.NewFileSet()

	legacyAllowlist := map[string]int{
		"auth/repo.go:CreateSession":                        8,
		"ledger/assets_repo.go:upsertAutoFXRate":            8,
		"ledger/assets_repo.go:upsertManualFXRate":          7,
		"ledger/assets_repo.go:upsertManualInvestmentQuote": 7,
		"ledger/assets_repo.go:updatePhysicalDisposal":      10,
		"ledger/budget_repo.go:insertBudgetMovement":        7,
		"ledger/statement_engine.go:checkImportRefundRoom":  7,
		"ledger/statement_engine.go:reviewStatementRow":     7,
	}
	seenLegacy := map[string]bool{}

	err := filepath.WalkDir(modulesRoot, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() || !strings.HasSuffix(d.Name(), ".go") || strings.HasSuffix(d.Name(), "_test.go") {
			return nil
		}

		rel, err := filepath.Rel(modulesRoot, path)
		if err != nil {
			return err
		}
		relSlash := filepath.ToSlash(rel)

		file, err := parser.ParseFile(fset, path, nil, 0)
		if err != nil {
			t.Fatalf("解析 %s 失败: %v", path, err)
		}

		for _, decl := range file.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Type == nil || fn.Type.Params == nil {
				continue
			}
			count := 0
			for _, field := range fn.Type.Params.List {
				if len(field.Names) == 0 {
					count++
				} else {
					count += len(field.Names)
				}
			}
			if count <= maxPositionalParams {
				continue
			}
			key := relSlash + ":" + fn.Name.Name
			if allowed, ok := legacyAllowlist[key]; ok {
				seenLegacy[key] = true
				if count > allowed {
					pos := fset.Position(fn.Pos())
					t.Errorf("%s:%d: 存量豁免函数 %s 参数增至 %d 个（原豁免 %d），禁止继续加参，请收敛为具名 struct", path, pos.Line, fn.Name.Name, count, allowed)
				}
				continue
			}
			pos := fset.Position(fn.Pos())
			t.Errorf("%s:%d: 函数 %s 有 %d 个位置参数（上限 %d），请收敛为具名 struct", path, pos.Line, fn.Name.Name, count, maxPositionalParams)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("遍历 modules 目录失败: %v", err)
	}

	for key := range legacyAllowlist {
		if !seenLegacy[key] {
			t.Errorf("legacyAllowlist 中的 %q 已收敛或移除，请从白名单删除以保持只减不增", key)
		}
	}
}

// TestGoFmtClean 守卫 services/ 下所有 Go 源码均已通过 gofmt 格式化，
// 在本地运行 go test ./... 时即可拦截格式偏差，无需等到 CI 失败。
func TestGoFmtClean(t *testing.T) {
	servicesRoot := filepath.Join("..", "..", "..")

	err := filepath.WalkDir(servicesRoot, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() {
			name := d.Name()
			if strings.HasPrefix(name, ".") || name == "vendor" || name == "node_modules" {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(d.Name(), ".go") {
			return nil
		}

		src, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("读取 %s 失败: %v", path, err)
		}
		normalized := bytes.ReplaceAll(src, []byte("\r\n"), []byte("\n"))
		formatted, err := format.Source(normalized)
		if err != nil {
			t.Fatalf("格式化检查 %s 失败: %v", path, err)
		}
		if !bytes.Equal(normalized, formatted) {
			t.Errorf("%s 未经过 gofmt 格式化，请运行 gofmt -w %s", path, path)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("遍历 services 目录失败: %v", err)
	}
}

// TestPowerShellScriptsUTF8BOMAndLF 守卫 scripts/*.ps1 均使用 UTF-8 BOM + LF 编码，
// 确保 Windows PowerShell 5.1 与 pwsh 7 均可正确读取中文且不产生 CRLF 噪音。
func TestPowerShellScriptsUTF8BOMAndLF(t *testing.T) {
	scriptsDir := filepath.Join("..", "..", "..", "..", "scripts")
	entries, err := os.ReadDir(scriptsDir)
	if err != nil {
		t.Fatalf("读取 scripts 目录失败: %v", err)
	}

	ps1Count := 0
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(strings.ToLower(entry.Name()), ".ps1") {
			continue
		}
		ps1Count++
		path := filepath.Join(scriptsDir, entry.Name())
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("读取 %s 失败: %v", path, err)
		}
		if len(data) < 3 || data[0] != 0xEF || data[1] != 0xBB || data[2] != 0xBF {
			t.Errorf("scripts/%s 缺少 UTF-8 BOM（Windows PowerShell 5.1 读取中文必需）", entry.Name())
		}
		if bytes.ContainsRune(data, '\r') {
			t.Errorf("scripts/%s 包含 CR/CRLF 换行，请统一改为 LF", entry.Name())
		}
	}
	if ps1Count == 0 {
		t.Fatalf("未在 %s 找到任何 .ps1 脚本", scriptsDir)
	}
}
