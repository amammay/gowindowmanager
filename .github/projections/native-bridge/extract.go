// Extractor for the "native-bridge" projection: every rg_ function that crosses
// between Go and Objective-C, the Go code on the other side of it, and the macOS
// APIs its implementation reaches.
//
// Go callers come from the syntax of the cgo files. The Objective-C side is read
// as text: a function reaches the APIs named in its body and in the static
// functions and classes of the same file that it uses, so those are inferred.
package main

import (
	"encoding/json"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

type request struct {
	Repository struct {
		Root    string `json:"root"`
		Project string `json:"project"`
	} `json:"repository"`
}

type evidence struct {
	Kind   string `json:"kind"`
	Source string `json:"source"`
}

type entity struct {
	ID         string         `json:"id"`
	Kind       string         `json:"kind"`
	Label      string         `json:"label"`
	Confidence string         `json:"confidence,omitempty"`
	Data       map[string]any `json:"data,omitempty"`
	Evidence   []evidence     `json:"evidence,omitempty"`
}

type extraction struct {
	ProtocolVersion int      `json:"protocolVersion"`
	Schema          string   `json:"schema"`
	Entities        []entity `json:"entities"`
	Relationships   []any    `json:"relationships"`
}

// apis are the macOS API families, by the identifiers that show their use.
var apis = []struct {
	name    string
	pattern *regexp.Regexp
}{
	{"Accessibility", regexp.MustCompile(`^(AXUIElement|AXValue|AXObserver|AXIsProcess|kAX)`)},
	{"Event taps", regexp.MustCompile(`^CGEventTap`)},
	{"Windows and displays", regexp.MustCompile(`^(CGWindow|CGDisplay|CGWarp|CGGetActive|CGGetOnline|CGMainDisplay|NSScreen$)`)},
	{"AppKit", regexp.MustCompile(`^(NSApp|NSApplication|NSWindow|NSPanel|NSView|NSMenu|NSMenuItem|NSStatusBar|NSStatusItem|NSButton|NSTextField|NSImage|NSWorkspace|NSRunningApplication|NSEvent|NSAlert|NSOpenPanel|NSSavePanel|CALayer|CAShapeLayer)$`)},
	{"Carbon", regexp.MustCompile(`^(RegisterEventHotKey|UnregisterEventHotKey|InstallEventHandler|InstallApplicationEventHandler|ReceiveNextEvent|CreateEvent|PostEventToQueue|GetEventClass|SendEventToEventTarget|GetApplicationEventTarget|GetEventDispatcherTarget)$`)},
	{"Service Management", regexp.MustCompile(`^SMAppService$`)},
	{"Private", regexp.MustCompile(`^(_AX|CGS[A-Z]|SLS[A-Z]|_SLPS)`)},
}

var (
	identifier     = regexp.MustCompile(`[A-Za-z_]\w*`)
	objcFunction   = regexp.MustCompile(`^[A-Za-z_][^;(=]*?\b(\w+)\(`)
	implementation = regexp.MustCompile(`^@implementation\s+(\w+)`)
	comment        = regexp.MustCompile(`(?s)//[^\n]*|/\*.*?\*/`)
)

func fail(err error) {
	fmt.Fprintln(os.Stderr, err)
	os.Exit(1)
}

// blocks splits an Objective-C file into its top-level functions and class
// implementations, each as the identifiers it uses.
func blocks(text string) map[string]map[string]bool {
	text = comment.ReplaceAllString(text, "")
	out := map[string]map[string]bool{}
	var current map[string]bool
	end := ""
	for line := range strings.Lines(text) {
		if current == nil {
			if m := implementation.FindStringSubmatch(line); m != nil {
				current, end = map[string]bool{}, "@end"
				out[m[1]] = current
			} else if m := objcFunction.FindStringSubmatch(line); m != nil && !strings.Contains(line, ";") {
				current, end = map[string]bool{}, "}"
				out[m[1]] = current
			} else if m != nil && strings.Contains(line, "{") {
				// A function on one line.
				one := map[string]bool{}
				for _, name := range identifier.FindAllString(line, -1) {
					one[name] = true
				}
				out[m[1]] = one
				continue
			}
		}
		if current == nil {
			continue
		}
		for _, name := range identifier.FindAllString(line, -1) {
			current[name] = true
		}
		// A prototype spread over lines ends without a body.
		if strings.HasPrefix(line, end) || (end == "}" && strings.HasSuffix(strings.TrimSpace(line), ");") && !strings.HasPrefix(line, "    ")) {
			current = nil
		}
	}
	return out
}

// reached are the API families a function uses, itself or through the helpers of
// its file. Other rg_ functions have their own entries.
func reached(name string, file map[string]map[string]bool) []string {
	seen, queue, found := map[string]bool{name: true}, []string{name}, map[string]bool{}
	for len(queue) > 0 {
		block := file[queue[0]]
		queue = queue[1:]
		for used := range block {
			for _, api := range apis {
				if api.pattern.MatchString(used) {
					found[api.name] = true
				}
			}
			if file[used] != nil && !seen[used] && !strings.HasPrefix(used, "rg_") {
				seen[used] = true
				queue = append(queue, used)
			}
		}
	}
	var out []string
	for _, api := range apis {
		if found[api.name] {
			out = append(out, api.name)
		}
	}
	return out
}

// goSide reads the Go functions that call each rg_ function, and the ones
// exported to Objective-C.
func goSide(root string) (callers map[string]map[string]bool, exports map[string]string, err error) {
	callers, exports = map[string]map[string]bool{}, map[string]string{}
	paths, err := filepath.Glob(filepath.Join(root, "*.go"))
	if err != nil {
		return nil, nil, err
	}
	for _, path := range paths {
		if strings.HasSuffix(path, "_test.go") {
			continue
		}
		file, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.ParseComments|parser.SkipObjectResolution)
		if err != nil {
			return nil, nil, err
		}
		for _, decl := range file.Decls {
			f, ok := decl.(*ast.FuncDecl)
			if !ok {
				continue
			}
			name := f.Name.Name
			if f.Recv != nil && len(f.Recv.List) > 0 {
				t := f.Recv.List[0].Type
				if star, ok := t.(*ast.StarExpr); ok {
					t = star.X
				}
				if r, ok := t.(*ast.Ident); ok {
					name = r.Name + "." + name
				}
			}
			if f.Doc != nil {
				for _, line := range f.Doc.List {
					if exported, ok := strings.CutPrefix(line.Text, "//export "); ok {
						exports[strings.TrimSpace(exported)] = filepath.Base(path)
					}
				}
			}
			ast.Inspect(f, func(n ast.Node) bool {
				if sel, ok := n.(*ast.SelectorExpr); ok {
					if x, ok := sel.X.(*ast.Ident); ok && x.Name == "C" && strings.HasPrefix(sel.Sel.Name, "rg_") {
						if callers[sel.Sel.Name] == nil {
							callers[sel.Sel.Name] = map[string]bool{}
						}
						callers[sel.Sel.Name][name] = true
					}
				}
				return true
			})
		}
	}
	return callers, exports, nil
}

func extract(root string) (extraction, error) {
	result := extraction{Schema: "graph/v0", Entities: []entity{}, Relationships: []any{}}
	callers, exports, err := goSide(root)
	if err != nil {
		return result, err
	}
	paths, err := filepath.Glob(filepath.Join(root, "*.m"))
	if err != nil {
		return result, err
	}
	if len(paths) == 0 || len(callers) == 0 {
		return result, fmt.Errorf("no Objective-C files or no C.rg_ calls in the module's root package: the bridge moved, so update this extractor")
	}
	defined := map[string]bool{}
	for _, path := range paths {
		text, err := os.ReadFile(path)
		if err != nil {
			return result, err
		}
		file, base := blocks(string(text)), filepath.Base(path)
		for name := range file {
			if callers[name] == nil {
				continue
			}
			defined[name] = true
			result.Entities = append(result.Entities, entity{
				ID: "bridge:" + name, Kind: "function", Label: name, Confidence: "inferred",
				Data: map[string]any{
					"direction": "Go calls C", "file": base,
					"go":   strings.Join(slices.Sorted(maps.Keys(callers[name])), ", "),
					"apis": strings.Join(reached(name, file), ", "),
				},
				Evidence: []evidence{{Kind: "file", Source: base}},
			})
		}
	}
	for name := range callers {
		if !defined[name] {
			// Reported rather than dropped, so a parsing gap shows.
			fmt.Fprintf(os.Stderr, "no definition found for %s\n", name)
		}
	}
	for name, base := range exports {
		result.Entities = append(result.Entities, entity{
			ID: "bridge:" + name, Kind: "callback", Label: name,
			Data:     map[string]any{"direction": "C calls Go", "file": base, "go": name, "apis": ""},
			Evidence: []evidence{{Kind: "file", Source: base}},
		})
	}
	slices.SortFunc(result.Entities, func(a, b entity) int { return strings.Compare(a.ID, b.ID) })
	return result, nil
}

func main() {
	var req request
	if err := json.NewDecoder(os.Stdin).Decode(&req); err != nil {
		fail(err)
	}
	result, err := extract(filepath.Join(req.Repository.Root, filepath.FromSlash(req.Repository.Project)))
	if err != nil {
		fail(err)
	}
	if err := json.NewEncoder(os.Stdout).Encode(result); err != nil {
		fail(err)
	}
}
