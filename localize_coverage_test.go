package main

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"slices"
	"strconv"
	"testing"

	"github.com/amammay/gowindowmanager/internal/localize"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestLocalizeKeysInCodeAreInCatalogList fails when UI code asks localize for a key
// that internal/localize/keys.go does not list, so the generator never looks it up upstream and
// the text silently stays English. Keys that are meant to stay English go in
// englishOnlyKeys, with a reason.
func TestLocalizeKeysInCodeAreInCatalogList(t *testing.T) {
	var missing []string
	report := func(key, where string) {
		if !localize.KnownKey(key) {
			missing = append(missing, strconv.Quote(key)+" ("+where+")")
		}
	}

	// Literal keys: every localize.Text("...") call in the sources.
	files, err := filepath.Glob("*.go")
	require.NoError(t, err)
	fset := token.NewFileSet()
	literals := 0
	for _, file := range files {
		if filepath.Ext(file) != ".go" || len(file) > 8 && file[len(file)-8:] == "_test.go" {
			continue
		}
		parsed, err := parser.ParseFile(fset, file, nil, 0)
		require.NoError(t, err)
		ast.Inspect(parsed, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok || len(call.Args) != 1 {
				return true
			}
			if sel, ok := call.Fun.(*ast.SelectorExpr); !ok || sel.Sel.Name != "Text" || !isIdent(sel.X, "localize") {
				return true
			}
			if lit, ok := call.Args[0].(*ast.BasicLit); ok && lit.Kind == token.STRING {
				key, _ := strconv.Unquote(lit.Value)
				literals++
				report(key, fset.Position(lit.Pos()).String())
			}
			return true
		})
	}
	require.GreaterOrEqualf(t, literals, 20, "found only %d literal localize calls; the scan is broken", literals)

	// Keys passed through variables (settings rows, option titles, notes): build the
	// settings window model in every shape and watch the keys it asks for.
	localize.SetObserver(func(key string) { report(key, "settings window model") })
	defer localize.SetObserver(nil)
	settings := DefaultSettings()
	settings.Todo = true
	settings.FootprintBlur = true
	settings.UseCursorScreenDetection = true
	for _, env := range []settingsWindowEnv{
		{HasConfig: true, LoginItemAvailable: true, SeparateSpaces: false},
		{HasConfig: false},
		{HasConfig: true, LoginItemAvailable: false},
	} {
		settingsWindowModelFor(settings, env)
	}

	slices.Sort(missing)
	missing = slices.Compact(missing)
	for _, m := range missing {
		assert.Failf(t, "test failure", "localize key %s is not in localizationKeys (internal/localize/keys.go); add it and run scripts/gen_localizations.py", m)
	}
}

// isIdent reports whether e is the identifier name.
func isIdent(e ast.Expr, name string) bool {
	ident, ok := e.(*ast.Ident)
	return ok && ident.Name == name
}
