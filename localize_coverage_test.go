package main

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"slices"
	"strconv"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// localizeKeysKnown returns the keys the catalog generator reads: the localizationKeys
// list and every key in the generated table (which includes the window-action rows).
func localizeKeysKnown() map[string]bool {
	known := map[string]bool{}
	for _, key := range localizationKeys {
		known[key] = true
	}
	for key := range localizationTable {
		known[key] = true
	}
	return known
}

// TestLocalizeKeysInCodeAreInCatalogList fails when UI code asks localize for a key
// that localize_keys.go does not list, so the generator never looks it up upstream and
// the text silently stays English. Keys that are meant to stay English go in
// englishOnlyKeys, with a reason.
func TestLocalizeKeysInCodeAreInCatalogList(t *testing.T) {
	known := localizeKeysKnown()
	var missing []string
	report := func(key, where string) {
		if !known[key] {
			missing = append(missing, strconv.Quote(key)+" ("+where+")")
		}
	}

	// Literal keys: every localize("...") call in the sources.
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
			if ident, ok := call.Fun.(*ast.Ident); !ok || ident.Name != "localize" {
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
	require.Falsef(t, literals < 20, "found only %d literal localize calls; the scan is broken", literals)

	// Keys passed through variables (settings rows, option titles, notes): build the
	// settings window model in every shape and watch the keys it asks for.
	localizeObserver = func(key string) { report(key, "settings window model") }
	defer func() { localizeObserver = nil }()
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
		assert.Failf(t, "test failure", "localize key %s is not in localizationKeys (localize_keys.go); add it and run scripts/gen_localizations.py", m)
	}
}

// TestEnglishOnlyKeysHaveNoTranslation keeps the allowlist honest: a key listed as
// English-only must not have translations in the table, and every other listed key
// must have some.
func TestEnglishOnlyKeysHaveNoTranslation(t *testing.T) {
	listed := map[string]bool{}
	for _, key := range englishOnlyKeys {
		listed[key] = true
		assert.Truef(t, slices.Contains(localizationKeys, key), "englishOnlyKeys has %q, which is not in localizationKeys", key)
		assert.Falsef(t, len(localizationTable[key]) > 0, "%q is listed as English-only but upstream has translations; remove it from englishOnlyKeys", key)
	}
	for _, key := range localizationKeys {
		assert.Falsef(t, !listed[key] && len(localizationTable[key]) == 0, "localization key %q has no translations: add it to englishOnlyKeys if upstream lacks them", key)
	}
}
