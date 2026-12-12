// Extractor for the "window-actions" projection: every action in the catalogue,
// with the frame the repository's own geometry code gives it.
//
// It does not parse geometry. It maps a small probe file into the examined
// revision's package main with a build overlay (nothing is written there), and
// the probe calls that revision's ActionList and placeOn. The build has cgo off,
// so it uses native_other.go and never touches a real window.
package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"math"
	"os"
	"os/exec"
	"path/filepath"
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

type extraction struct {
	ProtocolVersion int      `json:"protocolVersion"`
	Schema          string   `json:"schema"`
	Entities        []entity `json:"entities"`
	Relationships   []any    `json:"relationships"`
}

// probeAction is one line of the probe's output.
type probeAction struct {
	Name                string
	Aliases             []string
	Kind                string
	Count, Cols, Rows   int
	Span                float64
	Landscape, Portrait [4]float64
}

type probeShortcut struct {
	Key       string
	Modifiers []string
	Action    string
}

type probeMenuRow struct{ Action, Title, Category string }

type probeOutput struct {
	Actions   []probeAction
	Shortcuts []probeShortcut
	Menu      []probeMenuRow
}

// The sample screens and window, in points. Their sizes divide evenly by every
// grid in the catalogue, so fractions stay exact. The window is off center, and large
// enough that halving it stays above the minimum window size.
const probeTemplate = `package main

import (
	"encoding/json"
	"os"
	"reflect"
)

func init() {
	type action struct {
		Name string
		Aliases []string
		Kind string
		Count, Cols, Rows int
		Span float64
		Landscape, Portrait [4]float64
	}
	type shortcut struct { Key string; Modifiers []string; Action string }
	type menuRow struct { Action, Title, Category string }
	var out struct { Actions []action; Shortcuts []shortcut; Menu []menuRow }
	kinds := map[actionKind]string{ %[1]s }
	place := func(d ActionDefinition, w, h float64) [4]float64 {
		window := Rect{X: w * 0.1, Y: h * 0.1, Width: w * 0.6, Height: h * 0.6}
		r := placeOn(window, Rect{Width: w, Height: h}, d)
		return [4]float64{r.X / w, r.Y / h, r.Width / w, r.Height / h}
	}
	for _, d := range ActionList() {
		v := reflect.ValueOf(d)
		number := func(name string) int {
			if f := v.FieldByName(name); f.IsValid() { return int(f.Int()) }
			return 0
		}
		span := 0.0
		if f := v.FieldByName("span"); f.IsValid() { span = f.Float() }
		out.Actions = append(out.Actions, action{
			Name: d.Name, Aliases: d.Aliases, Kind: kinds[d.kind],
			Count: number("count"), Cols: number("colsLandscape"), Rows: number("rowsLandscape"), Span: span,
			Landscape: place(d, 1440, 960), Portrait: place(d, 960, 1440),
		})
	}
	%[2]s
	%[3]s
	if err := json.NewEncoder(os.Stdout).Encode(out); err != nil { panic(err) }
	os.Exit(0)
}
`

const probeShortcuts = `for _, s := range %s() {
		out.Shortcuts = append(out.Shortcuts, shortcut{s.Key, s.Modifiers, s.Action})
	}`

const probeMenu = `for _, row := range windowMenuActionRows {
		if name, _, _, ok := rectangleActionFor(row.upstream); ok && row.display != "" && !row.excludedFromMenu {
			out.Menu = append(out.Menu, menuRow{name, row.display, row.category})
		}
	}`

func fail(err error) {
	fmt.Fprintln(os.Stderr, err)
	os.Exit(1)
}

// declarations finds where package main declares each name, and the actionKind
// constants.
func declarations(root string) (declared map[string]string, kinds []string, err error) {
	paths, err := filepath.Glob(filepath.Join(root, "*.go"))
	if err != nil {
		return nil, nil, err
	}
	declared = map[string]string{}
	for _, path := range paths {
		base := filepath.Base(path)
		if strings.HasSuffix(base, "_test.go") || strings.HasSuffix(base, "_darwin.go") {
			continue
		}
		file, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.SkipObjectResolution)
		if err != nil {
			return nil, nil, err
		}
		for _, decl := range file.Decls {
			switch d := decl.(type) {
			case *ast.FuncDecl:
				if d.Recv == nil {
					declared[d.Name.Name] = base
				}
			case *ast.GenDecl:
				isKinds := false
				for _, spec := range d.Specs {
					value, ok := spec.(*ast.ValueSpec)
					if !ok {
						continue
					}
					if named, ok := value.Type.(*ast.Ident); ok {
						isKinds = named.Name == "actionKind"
					}
					for _, name := range value.Names {
						declared[name.Name] = base
						if isKinds && d.Tok == token.CONST && name.Name != "_" {
							kinds = append(kinds, name.Name)
						}
					}
				}
			}
		}
	}
	return declared, kinds, nil
}

func runProbe(root string, declared map[string]string, kinds []string) (probeOutput, error) {
	var out probeOutput
	names := ""
	for _, kind := range kinds {
		names += fmt.Sprintf("%s: %q, ", kind, kind)
	}
	shortcuts, menu := "", ""
	for _, name := range []string{"rectangleRecommendedShortcuts", "defaultShortcuts"} {
		if declared[name] != "" {
			shortcuts = fmt.Sprintf(probeShortcuts, name)
			break
		}
	}
	if declared["windowMenuActionRows"] != "" && declared["rectangleActionFor"] != "" {
		menu = probeMenu
	}
	temp, err := os.MkdirTemp("", "window-actions-probe-")
	if err != nil {
		return out, err
	}
	defer os.RemoveAll(temp)
	probe := filepath.Join(temp, "probe.go")
	if err := os.WriteFile(probe, fmt.Appendf(nil, probeTemplate, names, shortcuts, menu), 0o600); err != nil {
		return out, err
	}
	overlay, err := json.Marshal(map[string]any{"Replace": map[string]string{filepath.Join(root, "projections_probe.go"): probe}})
	if err != nil {
		return out, err
	}
	overlayPath := filepath.Join(temp, "overlay.json")
	if err := os.WriteFile(overlayPath, overlay, 0o600); err != nil {
		return out, err
	}
	var stdout bytes.Buffer
	run := exec.Command("go", "run", "-buildvcs=false", "-overlay", overlayPath, ".")
	run.Dir = root
	run.Env = append(os.Environ(), "CGO_ENABLED=0", "GOFLAGS=-mod=readonly")
	run.Stdout, run.Stderr = &stdout, os.Stderr
	if err := run.Run(); err != nil {
		return out, fmt.Errorf("run the geometry probe: %w", err)
	}
	return out, json.Unmarshal(stdout.Bytes(), &out)
}

// family is the group an action is drawn in, and whether it has a frame of its
// own to draw.
func family(a probeAction) (name string, placed bool) {
	parts := map[int]string{3: "Thirds", 4: "Fourths", 6: "Sixths", 8: "Eighths", 9: "Ninths", 12: "Twelfths", 16: "Sixteenths"}
	switch a.Kind {
	case "kindHalf", "kindCenteredFraction":
		return "Halves", true
	case "kindCorner":
		if a.Span != 0 {
			return "Corner thirds", true
		}
		return "Corners", true
	case "kindOrientedBand":
		return parts[a.Count], true
	case "kindVerticalBand":
		return "Vertical " + strings.ToLower(parts[a.Count]), true
	case "kindAxisBand":
		return "Vertical " + strings.ToLower(parts[a.Count]), true
	case "kindGrid":
		return parts[a.Cols*a.Rows], true
	case "kindMax", "kindMaxHeight", "kindAlmostMax", "kindSpecified":
		return "Maximize", true
	case "kindCenter", "kindCenterProminent", "kindMove":
		return "Center and move", true
	case "kindResize", "kindHalfDouble":
		return "Resize", true
	case "kindDisplayNext", "kindDisplayPrev", "kindDisplayIndex":
		return "Displays", false
	case "kindMultiWindow":
		return "Many windows", false
	case "kindStackCycle":
		return "Stacked windows", false
	case "kindTodo":
		return "Todo", false
	}
	return "Other", false
}

func chord(s probeShortcut) string {
	text := ""
	for _, m := range [][2]string{{"Control", "⌃"}, {"Option", "⌥"}, {"Shift", "⇧"}, {"Command", "⌘"}} {
		if slices.Contains(s.Modifiers, m[0]) {
			text += m[1]
		}
	}
	glyphs := map[string]string{"Left": "←", "Right": "→", "Up": "↑", "Down": "↓", "Return": "↩", "Delete": "⌫", "Equal": "=", "Minus": "-"}
	if glyph := glyphs[s.Key]; glyph != "" {
		return text + glyph
	}
	return text + s.Key
}

func rounded(frame [4]float64) []float64 {
	out := make([]float64, len(frame))
	for i, v := range frame {
		out[i] = math.Round(v*1000) / 1000
	}
	return out
}

func extract(root string) (extraction, error) {
	result := extraction{Schema: "graph/v0", Entities: []entity{}, Relationships: []any{}}
	declared, kinds, err := declarations(root)
	if err != nil {
		return result, err
	}
	if declared["ActionList"] == "" || declared["placeOn"] == "" {
		return result, fmt.Errorf("package main declares no ActionList and placeOn: the action catalogue moved, so update this extractor")
	}
	probe, err := runProbe(root, declared, kinds)
	if err != nil {
		return result, err
	}
	shortcuts := map[string]string{}
	for _, s := range probe.Shortcuts {
		shortcuts[s.Action] = chord(s)
	}
	menu := map[string]string{}
	for _, row := range probe.Menu {
		title := row.Title
		if row.Category != "" {
			title = strings.ToUpper(row.Category[:1]) + row.Category[1:] + " › " + title
		}
		menu[row.Action] = title
	}
	for _, a := range probe.Actions {
		group, placed := family(a)
		data := map[string]any{"family": group}
		if placed {
			data["landscape"], data["portrait"] = rounded(a.Landscape), rounded(a.Portrait)
		}
		if s := shortcuts[a.Name]; s != "" {
			data["shortcut"] = s
		}
		if m := menu[a.Name]; m != "" {
			data["menu"] = m
		}
		if len(a.Aliases) > 0 {
			data["alias"] = strings.Join(a.Aliases, ", ")
		}
		result.Entities = append(result.Entities, entity{
			ID: "action:" + a.Name, Kind: "action", Label: a.Name, Data: data,
			Evidence: []evidence{{Kind: "file", Source: declared["ActionList"]}},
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
	// The go command resolves symlinks in its directory, and overlay paths must match.
	root, err := filepath.EvalSymlinks(filepath.Join(req.Repository.Root, filepath.FromSlash(req.Repository.Project)))
	if err != nil {
		fail(err)
	}
	result, err := extract(root)
	if err != nil {
		fail(err)
	}
	if err := json.NewEncoder(os.Stdout).Encode(result); err != nil {
		fail(err)
	}
}
