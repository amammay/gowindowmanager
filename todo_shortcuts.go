package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
)

// Todo shortcuts (upstream issue #15, TodoManager). toggleTodo flips Todo mode
// for the running listener, and reflowTodo runs the Todo reflow while Todo mode
// is on. Upstream binds toggleTodo while todo is on, and reflowTodo while todo
// and todoMode are both on. Both default to Control+Option with B and N.
//
// The toggle is session-only: it never writes the settings file. A reload keeps
// the toggled mode, unless the file's own todoMode value changed since the
// previous load, in which case the file's value wins.

// The two internal actions below label the Todo bindings in a registration set.
// They are not public actions: LookupAction rejects them, so no configuration
// can name them, and only validateRegistrationShortcuts accepts them.
const (
	todoToggleMarker = "internal:todo-toggle"
	todoReflowMarker = "internal:todo-reflow"
)

// todoShortcutDocument is the on-disk shape of toggleTodo and reflowTodo. An
// unbound shortcut is an empty object, so both fields are omitted when empty.
type todoShortcutDocument struct {
	Key       string   `json:"key,omitempty"`
	Modifiers []string `json:"modifiers,omitempty"`
}

// todoShortcutJSON returns the document form of a Todo shortcut, where nil is
// the empty object.
func todoShortcutJSON(s *Shortcut) todoShortcutDocument {
	if s == nil {
		return todoShortcutDocument{}
	}
	return todoShortcutDocument{Key: s.Key, Modifiers: s.Modifiers}
}

// validateTodoShortcut validates a Todo shortcut with the same key and modifier
// rules as a shortcut entry. Nil stays nil, meaning unbound. The modifier
// requirement follows allowAnyShortcut, as for shortcut entries.
func validateTodoShortcut(name string, s *Shortcut, allowAnyShortcut bool) (*Shortcut, error) {
	if s == nil {
		return nil, nil
	}
	key, err := shortcutKeyName(s.Key, name)
	if err != nil {
		return nil, err
	}
	mods, err := shortcutModifierList(s.Modifiers, name)
	if err != nil {
		return nil, err
	}
	if len(mods) == 0 && !allowAnyShortcut && !isMouseButtonKey(key) {
		return nil, fmt.Errorf("%s: at least one modifier is required", name)
	}
	return &Shortcut{Key: key, Modifiers: mods}, nil
}

// decodeTodoShortcut decodes toggleTodo or reflowTodo. An empty object means
// unbound and decodes to nil. Any other object must hold only key and modifiers,
// so an action field is rejected.
func decodeTodoShortcut(name string, raw json.RawMessage) (*Shortcut, error) {
	if bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
		return nil, fmt.Errorf("%s must be an object", name)
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		return nil, fmt.Errorf("invalid %s: %w", name, err)
	}
	if len(fields) == 0 {
		return nil, nil
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	var doc struct {
		Key       string   `json:"key"`
		Modifiers []string `json:"modifiers"`
	}
	if err := dec.Decode(&doc); err != nil {
		return nil, fmt.Errorf("invalid %s: %w", name, err)
	}
	if err := ensureJSONEOF(dec); err != nil {
		return nil, err
	}
	return &Shortcut{Key: doc.Key, Modifiers: doc.Modifiers}, nil
}

// listenerShortcutSet returns the shortcuts to register for config, with Todo
// mode effective as todoMode. It is the configured shortcuts, then each internal
// binding that applies. toggleTodo applies while todo is on, and reflowTodo
// applies while todo and todoMode are both on. toggleStackBadge applies always,
// so the badge can be turned on from off. A shortcut whose chord equals a
// configured shortcut, or an earlier internal binding, is not bound, and one
// message per skipped binding is returned in skipped. Configured shortcuts
// always win.
func listenerShortcutSet(config listenerConfig, todoMode bool) (set []Shortcut, skipped []string) {
	set = append([]Shortcut(nil), config.Shortcuts...)
	taken := map[string]string{}
	for _, s := range config.Shortcuts {
		taken[shortcutChord(s.Key, s.Modifiers)] = "a configured shortcut"
	}
	candidates := []struct {
		name, marker string
		shortcut     *Shortcut
		enabled      bool
	}{
		{"toggleTodo", todoToggleMarker, config.TodoToggleShortcut, config.Todo},
		{"reflowTodo", todoReflowMarker, config.TodoReflowShortcut, config.Todo && todoMode},
		{"toggleStackBadge", stackBadgeToggleMarker, config.StackBadgeToggleShortcut, true},
	}
	for _, c := range candidates {
		if !c.enabled || c.shortcut == nil {
			continue
		}
		chord := shortcutChord(c.shortcut.Key, c.shortcut.Modifiers)
		if owner, ok := taken[chord]; ok {
			skipped = append(skipped, fmt.Sprintf("%s %s is not bound: it conflicts with %s", c.name, chord, owner))
			continue
		}
		taken[chord] = c.name
		set = append(set, Shortcut{Key: c.shortcut.Key, Modifiers: append([]string(nil), c.shortcut.Modifiers...), Action: c.marker})
	}
	return set, skipped
}

// reloadedTodoMode is the effective todoMode after a reload. The session keeps
// its effective value, which may come from a toggle, unless the file's own
// todoMode changed since the previous load, in which case the file's value wins.
func reloadedTodoMode(effective, fileAtLastLoad, fileNow bool) bool {
	if fileNow != fileAtLastLoad {
		return fileNow
	}
	return effective
}

// validateRegistrationShortcuts validates a set handed to a registrar. The
// configured shortcuts go through validateShortcuts, and the internal bindings
// (the Todo pair and the stack badge toggle) are checked for a valid chord only.
// The 32-entry cap counts the configured shortcuts alone, and a set holding only
// internal bindings is accepted. The result is the configured shortcuts followed
// by the internal bindings, and no chord may appear twice.
func validateRegistrationShortcuts(in []Shortcut) ([]Shortcut, error) {
	var configured, todo []Shortcut
	for _, s := range in {
		switch s.Action {
		case todoToggleMarker, todoReflowMarker, stackBadgeToggleMarker:
			if len(s.Actions) > 0 {
				return nil, fmt.Errorf("todo binding %s must not carry an action group", s.Action)
			}
			key, err := shortcutKeyName(s.Key, s.Action)
			if err != nil {
				return nil, err
			}
			mods, err := shortcutModifierList(s.Modifiers, s.Action)
			if err != nil {
				return nil, err
			}
			todo = append(todo, Shortcut{Key: key, Modifiers: mods, Action: s.Action})
		default:
			configured = append(configured, s)
		}
	}
	// Internal bindings alone are a valid set while the configured shortcuts are
	// suspended, so the 1-entry minimum applies only when none is given.
	var validated []Shortcut
	if len(configured) > 0 || len(todo) == 0 {
		var err error
		validated, err = validateShortcuts(configured)
		if err != nil {
			return nil, err
		}
	}
	out := slices.Concat(validated, todo)
	seen := map[string]bool{}
	for i, s := range out {
		chord := shortcutChord(s.Key, s.Modifiers)
		if seen[chord] {
			return nil, fmt.Errorf("shortcut %d: duplicate shortcut %s", i+1, chord)
		}
		seen[chord] = true
	}
	return out, nil
}

// todoHotkeys owns the Todo bindings of a running listener. It holds the
// registrar, the set currently registered and the last applied config. It
// performs the two internal bindings itself and hands every other shortcut to
// the session. While a disabled application is frontmost, the configured
// shortcuts are unregistered and only the Todo and stack badge bindings stay;
// see app_toggle.go.
type todoHotkeys struct {
	session   *actionSession
	registrar shortcutRegistrar
	// stackBadge handles the toggleStackBadge binding. Nil leaves it unhandled.
	stackBadge *stackBadgeController
	// mouse receives the mouse-button shortcuts of every registration. Nil leaves
	// mouse-button shortcuts unbound, as a listener without the active tap does.
	mouse      *mouseButtonController
	config     listenerConfig
	registered []Shortcut
	// frontmost reports the frontmost application's bundle identifier. Nil
	// means the configured shortcuts are never suspended.
	frontmost func() (string, bool)
	// suspended is true while the configured shortcuts are unregistered.
	suspended bool
	// failed is the frontmost state of a suspension change that could not be
	// registered. Poll does not retry that state until it changes.
	failed *appToggleState
}

// newTodoHotkeys computes the set to register at start from config, with Todo
// mode as the session holds it. Set registrar before the first reload or toggle.
func newTodoHotkeys(session *actionSession, config listenerConfig) *todoHotkeys {
	h := &todoHotkeys{session: session, config: config}
	h.registered = h.bindingsFor(config, session.todoModeOn)
	return h
}

// bindingsFor returns the set for config with the given Todo mode, and logs the
// Todo bindings that conflict.
func (h *todoHotkeys) bindingsFor(config listenerConfig, todoMode bool) []Shortcut {
	set, skipped := listenerShortcutSet(config, todoMode)
	if h.session.logf != nil {
		for _, msg := range skipped {
			h.session.logf("%s", msg)
		}
	}
	return set
}

// replace registers the set for a reloaded config. It is the listenerReload
// replace hook, and it works the way replaceShortcutBindings does: a recoverable
// error leaves the previous registration and the session unchanged. The Todo
// mode is the one a reload to next leaves in effect, which the session applies
// afterwards with UpdateSettings.
func (h *todoHotkeys) replace(next listenerConfig) error {
	if h.registrar == nil {
		return errors.New("shortcut source does not support reconfiguration")
	}
	mode := reloadedTodoMode(h.session.todoModeOn, h.session.todoFileMode, next.TodoMode)
	set := h.bindingsFor(next, mode)
	target := registrationFor(set, h.suspended)
	if err := h.applyRegistration(target); err != nil {
		return err
	}
	h.registered, h.config = target, next
	h.failed = nil
	return nil
}

// PerformShortcut runs one shortcut from the listener. The Todo bindings and the
// stack badge toggle are handled here, and any other shortcut goes to the session.
func (h *todoHotkeys) PerformShortcut(shortcut Shortcut) error {
	switch shortcut.Action {
	case todoToggleMarker, todoReflowMarker:
	case stackBadgeToggleMarker:
		if h.session.ignoreShortcutsInMissionControl && h.session.missionControlActive != nil && h.session.missionControlActive() {
			if h.session.logf != nil {
				h.session.logf("ignoring stacked window badge shortcut while Mission Control is active")
			}
			return nil
		}
		return h.stackBadge.Toggle()
	default:
		return h.session.PerformShortcut(shortcut)
	}
	if h.session.ignoreShortcutsInMissionControl && h.session.missionControlActive != nil && h.session.missionControlActive() {
		if h.session.logf != nil {
			h.session.logf("ignoring Todo shortcut while Mission Control is active")
		}
		return nil
	}
	if shortcut.Action == todoReflowMarker {
		return h.session.reflowTodo(true)
	}
	return h.toggle()
}

// toggle flips the session's Todo mode and re-registers the bindings, so the
// reflow binding appears or disappears. When the mode turns on, it runs the
// reflow. A failed registration restores the previous mode and returns the error.
// A fatal error from the registrar is returned unchanged, so the listener stops.
func (h *todoHotkeys) toggle() error {
	if h.registrar == nil {
		return errors.New("shortcut source does not support reconfiguration")
	}
	previous := h.session.todoModeOn
	h.session.todoModeOn = !previous
	set := h.bindingsFor(h.config, h.session.todoModeOn)
	target := registrationFor(set, h.suspended)
	if err := h.applyRegistration(target); err != nil {
		h.session.todoModeOn = previous
		return err
	}
	h.registered = target
	if h.session.todoEnabled && h.session.todoModeOn {
		return h.session.reflowTodo(true)
	}
	return nil
}
