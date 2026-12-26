package main

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
)

type lintPackage struct {
	fset  *token.FileSet
	files map[string]*ast.File
}

// The desktop rules all inspect the same sources. Share the read-only AST
// and its matching file set for this test binary only. Never cache a testing.T.
var desktopLintPackage = sync.OnceValues(func() (*lintPackage, error) {
	return readLintPackage(".")
})

func parseNonTestPackageFiles(t *testing.T, dir string) (*token.FileSet, map[string]*ast.File) {
	t.Helper()
	var pkg *lintPackage
	var err error
	if dir == "." {
		pkg, err = desktopLintPackage()
	} else {
		pkg, err = readLintPackage(dir)
	}
	if err != nil {
		t.Fatal(err)
	}
	return pkg.fset, pkg.files
}

func readLintPackage(dir string) (*lintPackage, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	pkg := &lintPackage{token.NewFileSet(), make(map[string]*ast.File)}
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		path := filepath.Join(dir, name)
		file, err := parser.ParseFile(pkg.fset, path, nil, parser.ParseComments|parser.SkipObjectResolution)
		if err != nil {
			return nil, fmt.Errorf("parse %s: %w", path, err)
		}
		pkg.files[name] = file
	}
	return pkg, nil
}

// TestLintNoDirectNodeKindChecks enforces sticky-notes plan B-1:
// canvas Node.Kind checks outside model.go must go through Node.isImage(),
// Node.isText(), Node.isNote(), or Node.holdsText().
func TestLintNoDirectNodeKindChecks(t *testing.T) {
	fset, files := parseNonTestPackageFiles(t, ".")
	nodeVars := collectCanvasNodeVars(files)

	var violations []string
	for name, file := range files {
		if name == "model.go" {
			continue
		}
		funcDecls := make(map[*ast.FuncDecl]bool)
		var inspectWithContext func(ast.Node, map[string]string)
		inspectWithContext = func(n ast.Node, localTypes map[string]string) {
			if n == nil {
				return
			}
			switch x := n.(type) {
			case *ast.FuncDecl:
				scope := cloneStringMap(localTypes)
				if x.Recv != nil {
					recordFieldListTypes(x.Recv, scope)
				}
				if x.Type.Params != nil {
					recordFieldListTypes(x.Type.Params, scope)
				}
				funcDecls[x] = true
				ast.Inspect(x.Body, func(sub ast.Node) bool {
					switch s := sub.(type) {
					case *ast.ValueSpec:
						if typ := typeName(s.Type); typ != "" {
							for _, id := range s.Names {
								scope[id.Name] = typ
							}
						}
					case *ast.AssignStmt:
						if s.Tok == token.DEFINE && len(s.Lhs) == len(s.Rhs) {
							for i, rhs := range s.Rhs {
								if lhs, ok := s.Lhs[i].(*ast.Ident); ok {
									if typ := inferCanvasNodeExpr(rhs, scope, nodeVars); typ != "" {
										scope[lhs.Name] = typ
									}
								}
							}
						}
					case *ast.RangeStmt:
						if typ := inferRangeValueType(s.X, scope, nodeVars); typ != "" {
							if id, ok := s.Value.(*ast.Ident); ok {
								scope[id.Name] = typ
							}
						}
					case *ast.BinaryExpr:
						if s.Op == token.EQL || s.Op == token.NEQ {
							if isCanvasNodeKindSelector(s.X, scope, nodeVars) || isCanvasNodeKindSelector(s.Y, scope, nodeVars) {
								pos := fset.Position(s.Pos())
								violations = append(violations, fmt.Sprintf("%s:%d direct Node.Kind comparison", name, pos.Line))
							}
							if name != "companion.go" && (isNodeKindConst(s.X) || isNodeKindConst(s.Y)) {
								pos := fset.Position(s.Pos())
								violations = append(violations, fmt.Sprintf("%s:%d direct nodeKind constant comparison outside model.go", name, pos.Line))
							}
						}
					case *ast.SwitchStmt:
						if s.Tag != nil && isCanvasNodeKindSelector(s.Tag, scope, nodeVars) {
							pos := fset.Position(s.Pos())
							violations = append(violations, fmt.Sprintf("%s:%d switch on Node.Kind", name, pos.Line))
						}
					}
					return true
				})
				return
			}
			ast.Inspect(n, func(child ast.Node) bool {
				if fd, ok := child.(*ast.FuncDecl); ok && !funcDecls[fd] {
					inspectWithContext(fd, localTypes)
					return false
				}
				return true
			})
		}
		inspectWithContext(file, map[string]string{})
	}
	if len(violations) > 0 {
		t.Fatalf("Node.Kind predicate violations (use isImage/isText/isNote/holdsText):\n%s", strings.Join(violations, "\n"))
	}
}

func cloneStringMap(m map[string]string) map[string]string {
	out := make(map[string]string, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}

func typeName(e ast.Expr) string {
	switch t := e.(type) {
	case *ast.Ident:
		return t.Name
	case *ast.StarExpr:
		return typeName(t.X)
	case *ast.SelectorExpr:
		if pkg, ok := t.X.(*ast.Ident); ok {
			return pkg.Name + "." + t.Sel.Name
		}
	}
	return ""
}

func recordFieldListTypes(fl *ast.FieldList, scope map[string]string) {
	for _, f := range fl.List {
		if typ := typeName(f.Type); typ != "" {
			for _, id := range f.Names {
				scope[id.Name] = typ
			}
		}
	}
}

func collectCanvasNodeVars(files map[string]*ast.File) map[string]bool {
	// Fields and functions in package main returning Node / *Node / []Node.
	return map[string]bool{
		"Node":            true,
		"Selected":        true,
		"selectedImages":  true,
		"newNode":         true,
		"newNoteNode":     true,
		"resolvedNote":    true,
		"nodeWindowCard":  true,
		"Nodes":           true,
	}
}

func inferCanvasNodeExpr(e ast.Expr, scope map[string]string, nodeFuncs map[string]bool) string {
	switch x := e.(type) {
	case *ast.Ident:
		return scope[x.Name]
	case *ast.UnaryExpr:
		if x.Op == token.AND || x.Op == token.MUL {
			return inferCanvasNodeExpr(x.X, scope, nodeFuncs)
		}
	case *ast.StarExpr:
		return inferCanvasNodeExpr(x.X, scope, nodeFuncs)
	case *ast.IndexExpr:
		if s, ok := x.X.(*ast.SelectorExpr); ok && s.Sel.Name == "Nodes" {
			// Graph.Nodes is main.Node unless companion.Board.Nodes
			if root := typeName(s.X); strings.HasPrefix(root, "companion.") || scope[rootIdentName(s.X)] == "companion.Board" {
				return "companion.Node"
			}
			return "Node"
		}
	case *ast.CompositeLit:
		return typeName(x.Type)
	case *ast.CallExpr:
		switch fn := x.Fun.(type) {
		case *ast.Ident:
			if nodeFuncs[fn.Name] {
				return "Node"
			}
		case *ast.SelectorExpr:
			if fn.Sel.Name == "companionBoard" {
				return "companion.Board"
			}
			if nodeFuncs[fn.Sel.Name] {
				return "Node"
			}
		}
	case *ast.SelectorExpr:
		if x.Sel.Name == "Node" && typeName(x.X) != "companion" {
			return "Node"
		}
		if x.Sel.Name == "node" {
			return "Node"
		}
	}
	return ""
}

func rootIdentName(e ast.Expr) string {
	switch x := e.(type) {
	case *ast.Ident:
		return x.Name
	case *ast.SelectorExpr:
		return rootIdentName(x.X)
	}
	return ""
}

func inferRangeValueType(e ast.Expr, scope map[string]string, nodeFuncs map[string]bool) string {
	if s, ok := e.(*ast.SelectorExpr); ok && s.Sel.Name == "Nodes" {
		if scope[rootIdentName(s.X)] == "companion.Board" {
			return "companion.Node"
		}
		return "Node"
	}
	return inferCanvasNodeExpr(e, scope, nodeFuncs)
}

func isCanvasNodeKindSelector(e ast.Expr, scope map[string]string, nodeFuncs map[string]bool) bool {
	s, ok := e.(*ast.SelectorExpr)
	if !ok || s.Sel.Name != "Kind" {
		return false
	}
	return inferCanvasNodeExpr(s.X, scope, nodeFuncs) == "Node"
}

func isNodeKindConst(e ast.Expr) bool {
	id, ok := e.(*ast.Ident)
	if !ok {
		return false
	}
	return id.Name == "imageNodeKind" || id.Name == "textNodeKind" || id.Name == "noteNodeKind"
}

// TestLintFlatUINoDecorativeEffects mechanically enforces Canvepp's flat UI rules:
// no shadows, gradients, decorative glows, uncontrolled backdrop blurs, press-state
// translation/scaling, or shader skins outside background surfaces.
func TestLintFlatUINoDecorativeEffects(t *testing.T) {
	_, files := parseNonTestPackageFiles(t, ".")

	coreAllowlist := map[string]bool{
		"canvas_note_edit.go":         true,
		"canvas_note_skin.go":         true,
		"companion_settings.go":       true,
		"main.go":                     true,
		"note_attachments_edit.go":    true,
		"note_file_links.go":          true,
		"note_hotkey.go":              true,
		"note_hotkey_register.go":     true,
		"note_hotkey_register_darwin.go": true,
		"note_hotkey_settings.go":     true,
		"note_image_preview.go":       true,
		"note_toolbar.go":             true,
		"note_window.go":              true,
		"note_window_view.go":         true,
		"pinterest_native_darwin.go":  true,
		"pinterest_web.go":            true,
	}
	shaderAllowlist := map[string]bool{
		"canvas_note_skin.go": true,
		"note_appearance.go":  true,
		"note_skin.go":        true,
		"skin_settings.go":    true,
	}
	vibrancyAllowlist := map[string]bool{
		"main.go":            true,
		"settings.go":        true,
		"settings_window.go": true,
	}

	var violations []string
	for name, file := range files {
		for _, imp := range file.Imports {
			path, _ := strconv.Unquote(imp.Path.Value)
			if path == "github.com/nsgo-dev/nsgo/core" && !coreAllowlist[name] {
				violations = append(violations, fmt.Sprintf("%s imports nsgo/core directly (must use internal/nsview flat wrappers)", name))
			}
		}

		ast.Inspect(file, func(n ast.Node) bool {
			switch x := n.(type) {
			case *ast.SelectorExpr:
				sel := x.Sel.Name
				if sel == "BoxShadow" || sel == "DropShadow" || sel == "LinearGradient" || sel == "RadialGradient" || sel == "BackdropFilters" {
					violations = append(violations, fmt.Sprintf("%s references forbidden decorative style %q", name, sel))
				}
				if strings.Contains(sel, "Vibrancy") && !vibrancyAllowlist[name] {
					violations = append(violations, fmt.Sprintf("%s references %q outside window/appearance settings", name, sel))
				}
				if (sel == "Shader" || sel == "ShaderBackground" || sel == "DrawShader") && !shaderAllowlist[name] {
					violations = append(violations, fmt.Sprintf("%s calls %s outside opt-in surface skin files", name, sel))
				}
			case *ast.CompositeLit:
				if sel, ok := x.Type.(*ast.SelectorExpr); ok && sel.Sel.Name == "WindowOptions" {
					var frameless, noShadow, panel bool
					for _, elt := range x.Elts {
						kv, ok := elt.(*ast.KeyValueExpr)
						if !ok {
							continue
						}
						k, ok := kv.Key.(*ast.Ident)
						if !ok {
							continue
						}
						switch k.Name {
						case "Frameless":
							frameless = isTrueIdent(kv.Value)
						case "NoShadow":
							noShadow = isTrueIdent(kv.Value)
						case "Panel":
							panel = true
						}
					}
					if frameless && !noShadow && name != "assistant.go" && !panel {
						violations = append(violations, fmt.Sprintf("%s constructs Frameless WindowOptions without NoShadow: true", name))
					}
				}
			case *ast.IfStmt:
				if exprCallsMethod(x.Cond, "Pressed") {
					if hasTransformCall(x.Body) {
						violations = append(violations, fmt.Sprintf("%s applies Translate/Scale in a Pressed() branch (press displacement forbidden)", name))
					}
				}
			}
			return true
		})
	}

	// Also ensure internal/nsview itself has no decorative shadow/gradient builders.
	nsviewFset, nsviewFiles := parseNonTestPackageFiles(t, "internal/nsview")
	for name, file := range nsviewFiles {
		ast.Inspect(file, func(n ast.Node) bool {
			if sel, ok := n.(*ast.SelectorExpr); ok {
				if sel.Sel.Name == "BoxShadow" || sel.Sel.Name == "DropShadow" || sel.Sel.Name == "LinearGradient" || sel.Sel.Name == "RadialGradient" {
					pos := nsviewFset.Position(sel.Pos())
					violations = append(violations, fmt.Sprintf("internal/nsview/%s:%d uses forbidden %s", name, pos.Line, sel.Sel.Name))
				}
				if sel.Sel.Name == "BackdropFilters" && name != "collections.go" {
					violations = append(violations, fmt.Sprintf("internal/nsview/%s uses BackdropFilters outside Material", name))
				}
			}
			return true
		})
	}

	if len(violations) > 0 {
		t.Fatalf("Flat UI lint violations:\n%s", strings.Join(violations, "\n"))
	}
}

func isTrueIdent(e ast.Expr) bool {
	id, ok := e.(*ast.Ident)
	return ok && id.Name == "true"
}

func exprCallsMethod(e ast.Expr, method string) bool {
	found := false
	ast.Inspect(e, func(n ast.Node) bool {
		if call, ok := n.(*ast.CallExpr); ok {
			if sel, ok := call.Fun.(*ast.SelectorExpr); ok && sel.Sel.Name == method {
				found = true
				return false
			}
		}
		return true
	})
	return found
}

func hasTransformCall(n ast.Node) bool {
	found := false
	ast.Inspect(n, func(sub ast.Node) bool {
		if call, ok := sub.(*ast.CallExpr); ok {
			if sel, ok := call.Fun.(*ast.SelectorExpr); ok && (sel.Sel.Name == "Translate" || sel.Sel.Name == "Scale") {
				found = true
				return false
			}
		}
		return true
	})
	return found
}

// TestLintLucideIconCatalogAndUsage verifies all icons adhere to the 24x24
// stroke-2 Lucide grid, all registered SVGs parse, and icon controls pass
// valid icon names and non-empty accessible labels.
func TestLintLucideIconCatalogAndUsage(t *testing.T) {
	rawIcons, err := os.ReadFile("icons.go")
	if err != nil {
		t.Fatal(err)
	}
	src := string(rawIcons)
	for _, required := range []string{
		`width="24"`, `height="24"`, `viewBox="0 0 24 24"`,
		`stroke-width="2"`, `stroke-linecap="round"`, `stroke-linejoin="round"`,
	} {
		if !strings.Contains(src, required) {
			t.Errorf("icons.go glyph template missing %s", required)
		}
	}
	if len(icons) == 0 {
		t.Fatal("icons catalog is empty")
	}
	for name, svg := range icons {
		if svg == nil {
			t.Errorf("icon %q is nil", name)
		}
	}

	fset, files := parseNonTestPackageFiles(t, ".")
	// Parameter indices (iconIdx, labelIdx) for shared icon helpers.
	type sig struct{ iconIdx, labelIdx int }
	helpers := map[string]sig{
		"uiIcon":       {1, -1},
		"iconControl":  {1, 2},
		"iconButton":   {1, 2},
		"primaryIcon":  {1, 2},
		"choiceIcon":   {1, 2},
		"activityIcon": {1, 2},
	}

	var violations []string
	for name, file := range files {
		ast.Inspect(file, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			fnIdent, ok := call.Fun.(*ast.Ident)
			if !ok {
				return true
			}
			spec, ok := helpers[fnIdent.Name]
			if !ok {
				return true
			}
			pos := fset.Position(call.Pos())
			if spec.iconIdx >= 0 && spec.iconIdx < len(call.Args) {
				if lit, ok := call.Args[spec.iconIdx].(*ast.BasicLit); ok && lit.Kind == token.STRING {
					iconName, _ := strconv.Unquote(lit.Value)
					if icons[iconName] == nil {
						violations = append(violations, fmt.Sprintf("%s:%d %s references unknown icon %q", name, pos.Line, fnIdent.Name, iconName))
					}
				}
			}
			if spec.labelIdx >= 0 && spec.labelIdx < len(call.Args) {
				if lit, ok := call.Args[spec.labelIdx].(*ast.BasicLit); ok && lit.Kind == token.STRING {
					label, _ := strconv.Unquote(lit.Value)
					if strings.TrimSpace(label) == "" {
						violations = append(violations, fmt.Sprintf("%s:%d %s has empty accessible label", name, pos.Line, fnIdent.Name))
					}
				}
			}
			return true
		})
	}
	if len(violations) > 0 {
		t.Fatalf("Icon catalog/accessibility violations:\n%s", strings.Join(violations, "\n"))
	}
}

// TestLintNoRawSecretsInLogs prevents companion and desktop logging calls from
// logging unredacted invite codes, pairing URLs, tokens, or API keys.
func TestLintNoRawSecretsInLogs(t *testing.T) {
	sensitiveRe := regexp.MustCompile(`(?i)(invite|token|secret|apikey|api_key|pairingurl|privatekey|keydraft|clientsecret)`)
	safeWrappers := map[string]bool{
		"DiagnosticID": true,
		"ErrorReason":  true,
		"len":          true,
	}

	var violations []string
	for _, dir := range []string{".", "internal/companion"} {
		fset, files := parseNonTestPackageFiles(t, dir)
		for name, file := range files {
			ast.Inspect(file, func(n ast.Node) bool {
				call, ok := n.(*ast.CallExpr)
				if !ok {
					return true
				}
				fnName := callName(call.Fun)
				if fnName != "companionLog" && fnName != "log.Printf" && fnName != "log.Println" && fnName != "log.Print" && fnName != "b.logf" {
					return true
				}
				for _, arg := range call.Args {
					if _, isLit := arg.(*ast.BasicLit); isLit {
						continue
					}
					if argCall, ok := arg.(*ast.CallExpr); ok {
						if safeWrappers[baseCallName(argCall.Fun)] {
							continue
						}
					}
					ast.Inspect(arg, func(sub ast.Node) bool {
						switch s := sub.(type) {
						case *ast.Ident:
							if sensitiveRe.MatchString(s.Name) {
								pos := fset.Position(s.Pos())
								violations = append(violations, fmt.Sprintf("%s/%s:%d logs sensitive identifier %q in %s", dir, name, pos.Line, s.Name, fnName))
							}
						case *ast.SelectorExpr:
							if sensitiveRe.MatchString(s.Sel.Name) {
								pos := fset.Position(s.Sel.Pos())
								violations = append(violations, fmt.Sprintf("%s/%s:%d logs sensitive field %q in %s", dir, name, pos.Line, s.Sel.Name, fnName))
							}
						}
						return true
					})
				}
				return true
			})
		}
	}
	if len(violations) > 0 {
		t.Fatalf("Sensitive log lint violations:\n%s", strings.Join(violations, "\n"))
	}
}

func callName(e ast.Expr) string {
	switch x := e.(type) {
	case *ast.Ident:
		return x.Name
	case *ast.SelectorExpr:
		if pkg, ok := x.X.(*ast.Ident); ok {
			return pkg.Name + "." + x.Sel.Name
		}
		return x.Sel.Name
	}
	return ""
}

func baseCallName(e ast.Expr) string {
	switch x := e.(type) {
	case *ast.Ident:
		return x.Name
	case *ast.SelectorExpr:
		return x.Sel.Name
	}
	return ""
}

// TestLintMarkdownLocalLinks ensures root instructions, READMEs, skills, and
// active specs never carry broken relative links after documentation pruning.
func TestLintMarkdownLocalLinks(t *testing.T) {
	root := ".."
	linkRe := regexp.MustCompile(`\[[^\]]*\]\(([^)]+)\)`)
	detailsRe := regexp.MustCompile(`(?s)<details>.*?</details>`)

	var candidates []string
	for _, rel := range []string{"AGENTS.md", "README.md", "native/README.md"} {
		if _, err := os.Stat(filepath.Join(root, rel)); err == nil {
			candidates = append(candidates, rel)
		}
	}
	if skillMatches, err := filepath.Glob(filepath.Join(root, "skills/*/*.md")); err == nil {
		for _, m := range skillMatches {
			rel, _ := filepath.Rel(root, m)
			candidates = append(candidates, rel)
		}
	}
	if docMatches, err := filepath.Glob(filepath.Join(root, "docs/*.md")); err == nil {
		for _, m := range docMatches {
			rel, _ := filepath.Rel(root, m)
			base := filepath.Base(rel)
			if strings.HasSuffix(base, "-verification.md") || strings.HasSuffix(base, "-acceptance.md") || strings.HasSuffix(base, "-plan.md") || base == "CODEX-REPRO.md" {
				continue
			}
			candidates = append(candidates, rel)
		}
	}
	slices.Sort(candidates)

	var broken []string
	for _, rel := range candidates {
		raw, err := os.ReadFile(filepath.Join(root, rel))
		if err != nil {
			t.Fatal(err)
		}
		text := detailsRe.ReplaceAllString(string(raw), "")
		for _, m := range linkRe.FindAllStringSubmatch(text, -1) {
			target := strings.TrimSpace(m[1])
			if target == "" || strings.HasPrefix(target, "http://") || strings.HasPrefix(target, "https://") ||
				strings.HasPrefix(target, "mailto:") || strings.HasPrefix(target, "#") {
				continue
			}
			pathPart := strings.SplitN(target, "#", 2)[0]
			if pathPart == "" {
				continue
			}
			resolved := filepath.Clean(filepath.Join(root, filepath.Dir(rel), pathPart))
			relToRoot, _ := filepath.Rel(root, resolved)
			// Untracked gitignored screenshots under artifacts/ are not required on clean checkouts.
			if strings.HasPrefix(relToRoot, "artifacts"+string(filepath.Separator)) {
				continue
			}
			if _, err := os.Stat(resolved); err != nil {
				broken = append(broken, fmt.Sprintf("%s -> %s", rel, target))
			}
		}
	}
	if len(broken) > 0 {
		t.Fatalf("Broken local markdown links:\n%s", strings.Join(broken, "\n"))
	}
}

// TestLintEditorCommandLabelsRegistered enforces that every canvas Editor
// command label (AddNamed/addNamed/addNoteCards/command{Label}) is explicitly
// registered in operations.go:recordCommand or listed in the quiet/fallback allowlist.
// Hardens against the 9/9 ablation defect where new commands silently skipped history.
func TestLintEditorCommandLabelsRegistered(t *testing.T) {
	fset, files := parseNonTestPackageFiles(t, ".")
	opsFile, ok := files["operations.go"]
	if !ok {
		t.Fatal("operations.go missing")
	}
	registered := map[string]bool{
		// Intentionally quiet or handled in recordCommand's default/delta branches:
		"移动":      true,
		"画布布局锁":   true,
		"断开连线":    true,
		"修改图片":    true,
		"助手回复存为便签": true,
	}
	ast.Inspect(opsFile, func(n ast.Node) bool {
		fd, ok := n.(*ast.FuncDecl)
		if !ok || fd.Name.Name != "recordCommand" {
			return true
		}
		ast.Inspect(fd.Body, func(sub ast.Node) bool {
			cc, ok := sub.(*ast.CaseClause)
			if !ok {
				return true
			}
			for _, expr := range cc.List {
				if lit, ok := expr.(*ast.BasicLit); ok && lit.Kind == token.STRING {
					v, _ := strconv.Unquote(lit.Value)
					registered[v] = true
				}
			}
			return true
		})
		return false
	})

	var violations []string
	checkLabelExpr := func(file string, pos token.Pos, expr ast.Expr) {
		lit, ok := expr.(*ast.BasicLit)
		if !ok || lit.Kind != token.STRING {
			return
		}
		label, _ := strconv.Unquote(lit.Value)
		if !registered[label] {
			line := fset.Position(pos).Line
			violations = append(violations, fmt.Sprintf("%s:%d unregistered command label %q (register in operations.go:recordCommand)", file, line, label))
		}
	}

	labelArgIdx := map[string]int{
		"AddNamed":     2,
		"addNamed":     2,
		"addNoteCards": 2,
	}
	for name, file := range files {
		ast.Inspect(file, func(n ast.Node) bool {
			switch x := n.(type) {
			case *ast.CompositeLit:
				if id, ok := x.Type.(*ast.Ident); ok && id.Name == "command" {
					for _, elt := range x.Elts {
						if kv, ok := elt.(*ast.KeyValueExpr); ok {
							if k, ok := kv.Key.(*ast.Ident); ok && k.Name == "Label" {
								checkLabelExpr(name, kv.Pos(), kv.Value)
							}
						}
					}
				}
			case *ast.CallExpr:
				fn := baseCallName(x.Fun)
				if idx, ok := labelArgIdx[fn]; ok && idx < len(x.Args) {
					checkLabelExpr(name, x.Pos(), x.Args[idx])
				}
			}
			return true
		})
	}
	if len(violations) > 0 {
		t.Fatalf("Unregistered Editor command labels:\n%s", strings.Join(violations, "\n"))
	}
}

// TestLintTypedUIKeyConstants enforces typed ui.Key* constants instead of raw
// string literals for ui.InputEvent key comparisons, ui.Key conversions, and shortcut bindings.
// Hardens against the 3/9 ablation defect where ad-hoc string keys bypassed nsview constants.
func TestLintTypedUIKeyConstants(t *testing.T) {
	fset, files := parseNonTestPackageFiles(t, ".")
	var violations []string
	isStringLit := func(e ast.Expr) (string, bool) {
		lit, ok := e.(*ast.BasicLit)
		if !ok || lit.Kind != token.STRING {
			return "", false
		}
		v, _ := strconv.Unquote(lit.Value)
		return v, true
	}
	isInputEventKeySelector := func(e ast.Expr, inputEventVars map[string]bool) bool {
		sel, ok := e.(*ast.SelectorExpr)
		if !ok || sel.Sel.Name != "Key" {
			return false
		}
		id, ok := sel.X.(*ast.Ident)
		return ok && inputEventVars[id.Name]
	}
	collectInputEventParams := func(fl *ast.FieldList, out map[string]bool) {
		if fl == nil {
			return
		}
		for _, f := range fl.List {
			if typeName(f.Type) == "ui.InputEvent" {
				for _, id := range f.Names {
					out[id.Name] = true
				}
			}
		}
	}

	for name, file := range files {
		ast.Inspect(file, func(n ast.Node) bool {
			// Check global shortcut/ui.Key calls anywhere in the file.
			if call, ok := n.(*ast.CallExpr); ok {
				if sel, ok := call.Fun.(*ast.SelectorExpr); ok {
					switch sel.Sel.Name {
					case "Key":
						if pkg, ok := sel.X.(*ast.Ident); ok && pkg.Name == "ui" && len(call.Args) == 1 {
							if v, ok := isStringLit(call.Args[0]); ok {
								violations = append(violations, fmt.Sprintf("%s:%d raw ui.Key(%q) conversion (use typed ui.Key* constant)", name, fset.Position(call.Pos()).Line, v))
							}
						}
					case "Shortcut", "OnShortcut":
						if len(call.Args) >= 2 {
							if v, ok := isStringLit(call.Args[1]); ok {
								violations = append(violations, fmt.Sprintf("%s:%d raw key literal %q in %s (use typed ui.Key* constant)", name, fset.Position(call.Pos()).Line, v, sel.Sel.Name))
							}
						}
					}
				}
			}
			// Check .Key comparisons only on ui.InputEvent parameters inside functions/closures.
			var params *ast.FieldList
			var body *ast.BlockStmt
			switch fn := n.(type) {
			case *ast.FuncDecl:
				params, body = fn.Type.Params, fn.Body
			case *ast.FuncLit:
				params, body = fn.Type.Params, fn.Body
			}
			if body == nil {
				return true
			}
			evVars := map[string]bool{}
			collectInputEventParams(params, evVars)
			if len(evVars) == 0 {
				return true
			}
			ast.Inspect(body, func(sub ast.Node) bool {
				switch x := sub.(type) {
				case *ast.BinaryExpr:
					if x.Op == token.EQL || x.Op == token.NEQ {
						if isInputEventKeySelector(x.X, evVars) {
							if v, ok := isStringLit(x.Y); ok {
								violations = append(violations, fmt.Sprintf("%s:%d raw string %q compared to ui.InputEvent.Key", name, fset.Position(x.Pos()).Line, v))
							}
						} else if isInputEventKeySelector(x.Y, evVars) {
							if v, ok := isStringLit(x.X); ok {
								violations = append(violations, fmt.Sprintf("%s:%d raw string %q compared to ui.InputEvent.Key", name, fset.Position(x.Pos()).Line, v))
							}
						}
					}
				case *ast.SwitchStmt:
					if x.Tag != nil && isInputEventKeySelector(x.Tag, evVars) {
						for _, stmt := range x.Body.List {
							if cc, ok := stmt.(*ast.CaseClause); ok {
								for _, expr := range cc.List {
									if v, ok := isStringLit(expr); ok {
										violations = append(violations, fmt.Sprintf("%s:%d switch ui.InputEvent.Key case %q uses raw string", name, fset.Position(cc.Pos()).Line, v))
									}
								}
							}
						}
					}
				}
				return true
			})
			return true
		})
	}
	if len(violations) > 0 {
		t.Fatalf("Untyped UI key violations:\n%s", strings.Join(violations, "\n"))
	}
}

// TestLintShortcutModifierConsistency enforces cross-platform ui.Cmd usage and
// forbids mixing hardcoded "⌘" and "Ctrl" in shortcutSettings labels.
// Hardens against undocumented macOS Ctrl bindings (2/9) and broken Windows labels.
func TestLintShortcutModifierConsistency(t *testing.T) {
	fset, files := parseNonTestPackageFiles(t, ".")
	var violations []string
	usesCtrlIdent := func(e ast.Expr) bool {
		found := false
		ast.Inspect(e, func(sub ast.Node) bool {
			if sel, ok := sub.(*ast.SelectorExpr); ok {
				if pkg, ok := sel.X.(*ast.Ident); ok && pkg.Name == "ui" && sel.Sel.Name == "Ctrl" {
					found = true
					return false
				}
			}
			return true
		})
		return found
	}

	for name, file := range files {
		ast.Inspect(file, func(n ast.Node) bool {
			switch x := n.(type) {
			case *ast.CallExpr:
				if sel, ok := x.Fun.(*ast.SelectorExpr); ok && (sel.Sel.Name == "Shortcut" || sel.Sel.Name == "OnShortcut") && len(x.Args) >= 1 {
					if usesCtrlIdent(x.Args[0]) {
						violations = append(violations, fmt.Sprintf("%s:%d %s uses ui.Ctrl instead of ui.Cmd", name, fset.Position(x.Pos()).Line, sel.Sel.Name))
					}
				}
			case *ast.BinaryExpr:
				if x.Op == token.EQL || x.Op == token.NEQ {
					if sel, ok := x.X.(*ast.SelectorExpr); ok && sel.Sel.Name == "Mods" && usesCtrlIdent(x.Y) {
						violations = append(violations, fmt.Sprintf("%s:%d compares Mods directly to ui.Ctrl (use ui.Cmd)", name, fset.Position(x.Pos()).Line))
					}
				}
			}
			return true
		})
	}

	if sf, ok := files["settings.go"]; ok {
		ast.Inspect(sf, func(n ast.Node) bool {
			fd, ok := n.(*ast.FuncDecl)
			if !ok || fd.Name.Name != "shortcutSettings" {
				return true
			}
			ast.Inspect(fd.Body, func(sub ast.Node) bool {
				if lit, ok := sub.(*ast.BasicLit); ok && lit.Kind == token.STRING {
					v, _ := strconv.Unquote(lit.Value)
					if strings.Contains(v, "⌘") && strings.Contains(v, "Ctrl") {
						violations = append(violations, fmt.Sprintf("settings.go:%d shortcut label %q mixes ⌘ and Ctrl (breaks Windows replacement)", fset.Position(lit.Pos()).Line, v))
					}
				}
				return true
			})
			return false
		})
	}
	if len(violations) > 0 {
		t.Fatalf("Shortcut modifier consistency violations:\n%s", strings.Join(violations, "\n"))
	}
}
