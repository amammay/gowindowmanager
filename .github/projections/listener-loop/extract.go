// Extractor for the "listener-loop" projection: the controllers one pass of the
// listener polls, in order, what wakes the loop for each, and how long it may
// sleep.
//
// It reads the wiring from package main's syntax: listenerRuntime.poll gives the
// order, the earliestWake call gives the controllers with deadlines, and the
// native constructors passed in the start methods lead to the Objective-C file
// whose event source feeds each controller.
package main

import (
	"encoding/json"
	"fmt"
	"go/ast"
	"go/parser"
	"go/printer"
	"go/token"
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
	ID       string         `json:"id"`
	Kind     string         `json:"kind"`
	Label    string         `json:"label"`
	Data     map[string]any `json:"data,omitempty"`
	Evidence []evidence     `json:"evidence,omitempty"`
}

type relationship struct {
	ID   string `json:"id"`
	Kind string `json:"kind"`
	From string `json:"from"`
	To   string `json:"to"`
}

type extraction struct {
	ProtocolVersion int            `json:"protocolVersion"`
	Schema          string         `json:"schema"`
	Presence        string         `json:"presence,omitempty"`
	MissingInputs   []string       `json:"missingInputs,omitempty"`
	Entities        []entity       `json:"entities"`
	Relationships   []relationship `json:"relationships"`
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, err)
	os.Exit(1)
}

// source is package main as this projection reads it.
type source struct {
	fset      *token.FileSet
	methods   map[string]*ast.FuncDecl // "receiver.name", or the name alone for a function
	files     map[string]string        // the file declaring each key of methods and each type
	constants map[string]string
	objc      map[string]objcFile // by file name
}

// objcFile is the rg_ functions an Objective-C file defines and whether it wakes
// the loop.
type objcFile struct {
	defines map[string]bool
	wakes   bool
}

var (
	objcDefinition = regexp.MustCompile(`(?m)^[A-Za-z_][^;\n(]*\b(rg_\w+)\([^;{]*\)\s*\{`)
	objcWake       = regexp.MustCompile(`(?m)^\s.*\brg_listener_wake\(\);`)
)

func receiver(f *ast.FuncDecl) string {
	if f.Recv == nil || len(f.Recv.List) == 0 {
		return ""
	}
	t := f.Recv.List[0].Type
	if star, ok := t.(*ast.StarExpr); ok {
		t = star.X
	}
	if name, ok := t.(*ast.Ident); ok {
		return name.Name
	}
	return ""
}

func read(root string) (*source, error) {
	s := &source{fset: token.NewFileSet(), methods: map[string]*ast.FuncDecl{}, files: map[string]string{}, constants: map[string]string{}, objc: map[string]objcFile{}}
	paths, err := filepath.Glob(filepath.Join(root, "*.go"))
	if err != nil {
		return nil, err
	}
	for _, path := range paths {
		base := filepath.Base(path)
		if strings.HasSuffix(base, "_test.go") || strings.HasSuffix(base, "_other.go") {
			continue
		}
		file, err := parser.ParseFile(s.fset, path, nil, parser.ParseComments|parser.SkipObjectResolution)
		if err != nil {
			return nil, err
		}
		for _, decl := range file.Decls {
			switch d := decl.(type) {
			case *ast.FuncDecl:
				key := d.Name.Name
				if r := receiver(d); r != "" {
					key = r + "." + key
				}
				s.methods[key], s.files[key] = d, base
			case *ast.GenDecl:
				for _, spec := range d.Specs {
					switch spec := spec.(type) {
					case *ast.TypeSpec:
						s.files[spec.Name.Name] = base
					case *ast.ValueSpec:
						for i, name := range spec.Names {
							if d.Tok == token.CONST && i < len(spec.Values) {
								var b strings.Builder
								_ = printer.Fprint(&b, s.fset, spec.Values[i])
								s.constants[name.Name] = b.String()
							}
						}
					}
				}
			}
		}
	}
	sources, err := filepath.Glob(filepath.Join(root, "*.m"))
	if err != nil {
		return nil, err
	}
	for _, path := range sources {
		text, err := os.ReadFile(path)
		if err != nil {
			return nil, err
		}
		file := objcFile{defines: map[string]bool{}, wakes: objcWake.Match(text)}
		for _, match := range objcDefinition.FindAllSubmatch(text, -1) {
			file.defines[string(match[1])] = true
		}
		s.objc[filepath.Base(path)] = file
	}
	return s, nil
}

// selectorPath is l.session.animator.Poll as ["l" "session" "animator" "Poll"].
func selectorPath(e ast.Expr) []string {
	switch e := e.(type) {
	case *ast.Ident:
		return []string{e.Name}
	case *ast.SelectorExpr:
		if path := selectorPath(e.X); path != nil {
			return append(path, e.Sel.Name)
		}
	}
	return nil
}

// polled lists the controllers poll services, in the order it calls them.
func (s *source) polled() []string {
	var names []string
	ast.Inspect(s.methods["listenerRuntime.poll"].Body, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		path := selectorPath(call.Fun)
		switch {
		case len(path) > 2 && path[len(path)-1] == "Poll":
			names = append(names, path[len(path)-2])
		case len(path) == 1 && strings.HasPrefix(path[0], "poll"):
			names = append(names, strings.ToLower(path[0][4:5])+path[0][5:])
		}
		return true
	})
	return names
}

// deadlines are the controllers whose NextDeadline the wait is cut to.
func (s *source) deadlines() map[string]bool {
	out := map[string]bool{}
	for _, f := range s.methods {
		ast.Inspect(f, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			if name, ok := call.Fun.(*ast.Ident); !ok || name.Name != "earliestWake" {
				return true
			}
			for _, arg := range call.Args {
				if path := selectorPath(arg); len(path) > 1 {
					out[path[len(path)-2]] = true
				}
			}
			return true
		})
	}
	return out
}

// wiring is how the runtime builds one controller.
type wiring struct {
	typeName string
	natives  []string // native constructors and starters, such as newSnapTapNative
	session  bool
}

// wirings reads every "l.<controller> = ..." of the runtime's methods, and the
// assignments through locals it is built from.
func (s *source) wirings() map[string]wiring {
	out := map[string]wiring{}
	// Locals holding a native source, by name: newListener starts the URL source and
	// passes it on under the same name.
	nativeLocals := map[string][]string{}
	for key, f := range s.methods {
		if s.files[key] != s.files["listenerRuntime.poll"] {
			continue
		}
		ast.Inspect(f, func(n ast.Node) bool {
			if assign, ok := n.(*ast.AssignStmt); ok && len(assign.Lhs) == len(assign.Rhs) {
				for i, left := range assign.Lhs {
					if name, ok := left.(*ast.Ident); ok {
						if call, ok := assign.Rhs[i].(*ast.CallExpr); ok {
							if natives := s.wiringOf(call).natives; len(natives) > 0 {
								nativeLocals[name.Name] = natives
							}
						}
					}
				}
			}
			return true
		})
	}
	for key, f := range s.methods {
		if !strings.HasPrefix(key, "listenerRuntime.") {
			continue
		}
		locals := map[string]ast.Expr{}
		ast.Inspect(f, func(n ast.Node) bool {
			assign, ok := n.(*ast.AssignStmt)
			if !ok || len(assign.Lhs) != len(assign.Rhs) {
				return true
			}
			for i, left := range assign.Lhs {
				path := selectorPath(left)
				if len(path) == 1 {
					locals[path[0]] = assign.Rhs[i]
					continue
				}
				value := assign.Rhs[i]
				if len(path) == 3 {
					// l.trustMonitor.changes = changes
					if name, ok := value.(*ast.Ident); ok && len(nativeLocals[name.Name]) > 0 {
						w := out[path[1]]
						w.natives = append(w.natives, nativeLocals[name.Name]...)
						out[path[1]] = w
					}
					continue
				}
				if len(path) != 2 {
					continue
				}
				if name, ok := value.(*ast.Ident); ok && locals[name.Name] != nil {
					value = locals[name.Name]
				}
				w := s.wiringOf(value)
				ast.Inspect(value, func(n ast.Node) bool {
					if name, ok := n.(*ast.Ident); ok {
						w.natives = append(w.natives, nativeLocals[name.Name]...)
					}
					return true
				})
				if w.typeName != "" || len(w.natives) > 0 {
					out[path[1]] = w
				}
			}
			return true
		})
	}
	return out
}

func (s *source) wiringOf(value ast.Expr) wiring {
	var w wiring
	ast.Inspect(value, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.CompositeLit:
			if name, ok := n.Type.(*ast.Ident); ok && w.typeName == "" {
				w.typeName = name.Name
			}
		case *ast.KeyValueExpr:
			// Only the value: the key may be a field named session.
			inner := s.wiringOf(n.Value)
			w.natives, w.session = append(w.natives, inner.natives...), w.session || inner.session
			return false
		case *ast.CallExpr:
			name, ok := n.Fun.(*ast.Ident)
			if !ok || s.methods[name.Name] == nil {
				return true
			}
			if strings.HasSuffix(s.files[name.Name], "_darwin.go") {
				w.natives = append(w.natives, name.Name)
			} else if w.typeName == "" {
				w.typeName = resultType(s.methods[name.Name])
			}
		case *ast.Ident:
			w.session = w.session || n.Name == "session"
		case *ast.SelectorExpr:
			// session.logf takes a part of the session; l.session is the session itself.
			if path := selectorPath(n); len(path) == 2 && (path[0] == "session" || path[1] == "session") {
				w.session = w.session || path[1] == "session"
				return false
			}
		}
		return true
	})
	return w
}

func resultType(f *ast.FuncDecl) string {
	if f.Type.Results == nil || len(f.Type.Results.List) == 0 {
		return ""
	}
	t := f.Type.Results.List[0].Type
	if star, ok := t.(*ast.StarExpr); ok {
		t = star.X
	}
	return strings.Join(selectorPath(t), ".")
}

// feeders are the Objective-C files whose functions start or drain the event
// source behind a native constructor: those named _start, _take, _next or _show.
func (s *source) feeders(constructor string) []string {
	calls := map[string]bool{}
	collect := func(f *ast.FuncDecl) {
		ast.Inspect(f, func(n ast.Node) bool {
			if path, ok := n.(*ast.SelectorExpr); ok {
				if x, ok := path.X.(*ast.Ident); ok && x.Name == "C" && strings.HasPrefix(path.Sel.Name, "rg_") {
					calls[path.Sel.Name] = true
				}
			}
			return true
		})
	}
	collect(s.methods[constructor])
	// The concrete type the constructor returns, whose methods make the calls.
	ast.Inspect(s.methods[constructor], func(n ast.Node) bool {
		if lit, ok := n.(*ast.CompositeLit); ok {
			if name, ok := lit.Type.(*ast.Ident); ok {
				for key, f := range s.methods {
					if strings.HasPrefix(key, name.Name+".") {
						collect(f)
					}
				}
			}
		}
		return true
	})
	var out []string
	for name, file := range s.objc {
		for call := range calls {
			if file.defines[call] && sourceFunction.MatchString(call) && !slices.Contains(out, name) {
				out = append(out, name)
			}
		}
	}
	slices.Sort(out)
	return out
}

var sourceFunction = regexp.MustCompile(`_(start|take|next|count|show)\b`)

// sentence is the first sentence of a doc comment, without the name it opens with.
func sentence(doc *ast.CommentGroup, name string) string {
	text := strings.Join(strings.Fields(doc.Text()), " ")
	if i := strings.Index(text, ". "); i >= 0 {
		text = text[:i]
	}
	text = strings.TrimSuffix(strings.TrimPrefix(text, name+" "), ".")
	text = strings.TrimPrefix(text, "is ")
	if text == "" {
		return ""
	}
	return strings.ToUpper(text[:1]) + text[1:]
}

var wordBoundary = regexp.MustCompile(`([a-z])([A-Z])`)

// words is the controller field name snapDrag as "Snap drag".
func words(name string) string {
	switch name {
	case "urls":
		return "URL actions"
	case "enhancedUI":
		return "Enhanced UI"
	}
	text := strings.ToLower(wordBoundary.ReplaceAllString(name, "$1 $2"))
	return strings.ToUpper(text[:1]) + text[1:]
}

func duration(expression string) string {
	count, unit, found := strings.Cut(expression, " * ")
	if !found {
		count, unit = "1", expression
	}
	units := map[string]string{"time.Millisecond": "ms", "time.Second": "s", "time.Minute": "min"}
	if units[unit] == "" {
		return expression
	}
	return count + " " + units[unit]
}

func extract(root string) (extraction, error) {
	result := extraction{Schema: "graph/v0", Entities: []entity{}, Relationships: []relationship{}}
	s, err := read(root)
	if err != nil {
		return result, err
	}
	// The runtime type replaced one long closure, so earlier revisions lack the subject.
	if s.methods["listenerRuntime.poll"] == nil {
		result.Presence, result.MissingInputs = "absent", []string{"cmd_listen_session.go"}
		return result, nil
	}
	names := s.polled()
	if len(names) == 0 {
		return result, fmt.Errorf("listenerRuntime.poll polls nothing this extractor recognizes: update it")
	}
	deadlines, wirings := s.deadlines(), s.wirings()
	pace := duration(s.constants["hotkeyPollInterval"])
	idle := pace
	if v := s.constants["listenerIdleWait"]; v != "" {
		idle = duration(v)
	}
	result.Entities = append(result.Entities, entity{
		ID: "loop:listener", Kind: "loop", Label: "Wait",
		Data:     map[string]any{"idleWait": idle, "pollingPace": pace},
		Evidence: []evidence{{Kind: "file", Source: "listener.go"}},
	})
	sources := map[string]bool{}
	addSource := func(file, controller string) {
		id, to := "source:"+file, "controller:"+controller
		if controller == "loop" {
			to = "loop:listener"
		}
		if !sources[file] {
			sources[file] = true
			result.Entities = append(result.Entities, entity{
				ID: id, Kind: "source", Label: file,
				Data:     map[string]any{"wakesLoop": s.objc[file].wakes || controller == "loop"},
				Evidence: []evidence{{Kind: "file", Source: file}},
			})
		}
		result.Relationships = append(result.Relationships, relationship{ID: "feeds:" + file + "->" + controller, Kind: "feeds", From: id, To: to})
	}
	// The loop waits inside the hotkey source, so it wakes for every shortcut.
	for _, native := range wirings["source"].natives {
		for _, file := range s.feeders(native) {
			addSource(file, "loop")
		}
	}
	previous := "loop:listener"
	for _, name := range names {
		w := wirings[name]
		data := map[string]any{"deadline": deadlines[name], "performsActions": w.session}
		if w.typeName != "" {
			data["type"] = w.typeName
		}
		if f := s.methods[w.typeName+".NextDeadline"]; f != nil && deadlines[name] {
			if f.Doc != nil {
				data["wakesFor"] = sentence(f.Doc, "NextDeadline")
			}
			ast.Inspect(f.Body, func(n ast.Node) bool {
				if id, ok := n.(*ast.Ident); ok && id.Name == "hotkeyPollInterval" {
					data["pollsWhileActive"] = true
				}
				return true
			})
		}
		id := "controller:" + name
		from := s.files[w.typeName]
		if from == "" {
			from = s.files["listenerRuntime.poll"]
		}
		result.Entities = append(result.Entities, entity{ID: id, Kind: "controller", Label: words(name), Data: data, Evidence: []evidence{{Kind: "file", Source: from}}})
		result.Relationships = append(result.Relationships, relationship{ID: "then:" + strings.TrimPrefix(previous, "controller:") + "->" + name, Kind: "then", From: previous, To: id})
		previous = id
		for _, native := range w.natives {
			for _, file := range s.feeders(native) {
				addSource(file, name)
			}
		}
	}
	slices.SortFunc(result.Entities, func(a, b entity) int { return strings.Compare(a.ID, b.ID) })
	slices.SortFunc(result.Relationships, func(a, b relationship) int { return strings.Compare(a.ID, b.ID) })
	result.Relationships = slices.Compact(result.Relationships)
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
