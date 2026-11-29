package main

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"sort"
	"strings"
)

// rectangleChord is one key combination with the actions bound to it.
type rectangleChord struct {
	field   string
	key     string
	keyName string
	mods    []string
	actions []rectangleChordAction
}

type rectangleChordAction struct {
	upstream string
	name     string
	// rejectedInCycle marks an action that cannot be part of an action cycle:
	// a multi-window or stacked-window action.
	rejectedInCycle bool
	pos             int
}

// importRectangleShortcuts converts the bound shortcuts into doc. Chords that
// share a key and modifiers become one action cycle. When allowAnyShortcut is
// set, a shortcut without modifiers imports with an empty modifier list;
// otherwise it is skipped with a note. The Todo and stack badge shortcuts go to
// their own settings keys.
func importRectangleShortcuts(objects map[string]json.RawMessage, doc map[string]json.RawMessage, allowAnyShortcut bool) []ImportNote {
	chords, appShortcuts, notes := collectRectangleChords(objects, allowAnyShortcut)
	kept, cycleNotes := orderRectangleChords(chords)
	notes = append(notes, cycleNotes...)
	notes = append(notes, addRectangleAppShortcuts(appShortcuts, chords, doc)...)
	return append(notes, addRectangleShortcuts(kept, doc)...)
}

// collectRectangleChords reads the bound shortcuts. Action shortcuts are
// grouped by key combination, and Todo and stack badge shortcuts are returned by
// their settings key.
func collectRectangleChords(objects map[string]json.RawMessage, allowAnyShortcut bool) (chords, appShortcuts map[string]*rectangleChord, notes []ImportNote) {
	chords = map[string]*rectangleChord{}
	appShortcuts = map[string]*rectangleChord{}
	for _, member := range sortedRawKeys(objects) {
		upstream := member
		label := "shortcuts." + member
		if isRectangleAppShortcut(upstream) {
			chord, note := importRectangleAppShortcut(label, objects[member], allowAnyShortcut)
			if note != nil {
				notes = append(notes, *note)
			}
			if chord != nil {
				chord.field = upstream
				appShortcuts[upstream] = chord
			}
			continue
		}
		if primary, isAlias := rectangleShortcutAliases[upstream]; isAlias {
			// Upstream reads shortcuts[action.name] ?? shortcuts[aliasName], so an
			// alias counts only when the action's own name is absent.
			if _, named := objects[primary]; named {
				notes = append(notes, ImportNote{importNoteSkipped, label, fmt.Sprintf("not imported: %s is also present and takes precedence, as in Rectangle", primary)})
				continue
			}
			upstream = primary
		}
		name, rejectedInCycle, pos, ok := rectangleActionFor(upstream)
		if !ok {
			notes = append(notes, ImportNote{importNoteUnsupported, label, "no matching action in this project"})
			continue
		}
		keyName, flags, bound, err := rectangleBinding(objects[member])
		if err != nil {
			notes = append(notes, notImportedNote(label, err))
			continue
		}
		if !bound {
			continue
		}
		mods, unknown := rectangleModifiers(flags)
		if unknown != 0 {
			notes = append(notes, ignoredModifierNote(label, unknown))
		}
		if len(mods) == 0 {
			if !allowAnyShortcut && !isMouseButtonKey(keyName) {
				notes = append(notes, notImportedNote(label, errRectangleNoModifier))
				continue
			}
			mods = []string{} // Encode as [] rather than null.
		}
		chordKey := rectangleChordKey(mods, keyName)
		chord := chords[chordKey]
		if chord == nil {
			chord = &rectangleChord{key: chordKey, keyName: keyName, mods: mods}
			chords[chordKey] = chord
		}
		chord.actions = append(chord.actions, rectangleChordAction{upstream: member, name: name, rejectedInCycle: rejectedInCycle, pos: pos})
	}
	return chords, appShortcuts, notes
}

// orderRectangleChords orders the actions of each chord, drops those an action
// cycle cannot hold, and returns the chords that keep an action in the order of
// their first one.
func orderRectangleChords(chords map[string]*rectangleChord) ([]*rectangleChord, []ImportNote) {
	var notes []ImportNote
	var kept []*rectangleChord
	for _, chord := range chords {
		sort.Slice(chord.actions, func(i, j int) bool { return chord.actions[i].pos < chord.actions[j].pos })
		if len(chord.actions) > 1 {
			var remaining []rectangleChordAction
			for _, action := range chord.actions {
				if action.rejectedInCycle {
					notes = append(notes, ImportNote{importNoteSkipped, "shortcuts." + action.upstream, fmt.Sprintf("not imported: action %q cannot be part of an action cycle", action.name)})
					continue
				}
				remaining = append(remaining, action)
			}
			chord.actions = remaining
		}
		if len(chord.actions) > rectangleMaxCycleActions {
			for _, action := range chord.actions[rectangleMaxCycleActions:] {
				notes = append(notes, ImportNote{importNoteSkipped, "shortcuts." + action.upstream, fmt.Sprintf("not imported: an action cycle holds at most %d actions", rectangleMaxCycleActions)})
			}
			chord.actions = chord.actions[:rectangleMaxCycleActions]
		}
		if len(chord.actions) > 0 {
			kept = append(kept, chord)
		}
	}
	sort.Slice(kept, func(i, j int) bool {
		if kept[i].actions[0].pos != kept[j].actions[0].pos {
			return kept[i].actions[0].pos < kept[j].actions[0].pos
		}
		return kept[i].key < kept[j].key
	})
	return kept, notes
}

// addRectangleAppShortcuts puts each Todo and stack badge shortcut into doc,
// unless its key combination is taken by an action or an earlier one of these.
func addRectangleAppShortcuts(appShortcuts, chords map[string]*rectangleChord, doc map[string]json.RawMessage) []ImportNote {
	var notes []ImportNote
	for _, upstream := range slices.Sorted(maps.Keys(appShortcuts)) {
		chord := appShortcuts[upstream]
		label := "shortcuts." + upstream
		conflict := ""
		if _, taken := chords[chord.key]; taken {
			conflict = "an action"
		} else {
			for _, other := range slices.Sorted(maps.Keys(appShortcuts)) {
				if o := appShortcuts[other]; o != nil && other < upstream && o.key == chord.key {
					conflict = other
				}
			}
		}
		if conflict != "" {
			notes = append(notes, ImportNote{importNoteSkipped, label, "not imported: shares its key combination with " + conflict + "; this project's default applies"})
			delete(appShortcuts, upstream)
			continue
		}
		raw, err := json.Marshal(todoShortcutDocument{Key: chord.keyName, Modifiers: chord.mods})
		if err != nil {
			notes = append(notes, notImportedNote(label, err))
			continue
		}
		doc[chord.field] = raw
		notes = append(notes, ImportNote{importNoteImported, label, "imported as " + chord.key})
	}
	return notes
}

// addRectangleShortcuts puts the action shortcuts into doc["shortcuts"], up to
// this project's limit.
func addRectangleShortcuts(kept []*rectangleChord, doc map[string]json.RawMessage) []ImportNote {
	var notes []ImportNote
	var shortcuts []Shortcut
	for i, chord := range kept {
		label := "shortcuts." + chord.key
		if i >= rectangleMaxShortcuts {
			notes = append(notes, ImportNote{importNoteSkipped, label, fmt.Sprintf("not imported: this project accepts at most %d shortcuts", rectangleMaxShortcuts)})
			continue
		}
		names := make([]string, len(chord.actions))
		for j, action := range chord.actions {
			names[j] = action.name
		}
		shortcut := Shortcut{Key: chord.keyName, Modifiers: chord.mods, Action: names[0]}
		if len(names) > 1 {
			shortcut = Shortcut{Key: chord.keyName, Modifiers: chord.mods, Actions: names}
			notes = append(notes, ImportNote{importNoteWarning, label, "shares one key combination with several actions; they are imported as one action cycle in this project's catalogue order"})
		}
		shortcuts = append(shortcuts, shortcut)
		notes = append(notes, ImportNote{importNoteImported, label, "imported as " + strings.Join(names, ", ")})
	}

	if len(shortcuts) == 0 {
		notes = append(notes, ImportNote{importNoteWarning, "shortcuts", "no shortcuts were imported; this project's default shortcuts apply"})
		return notes
	}
	data, err := json.Marshal(shortcuts)
	if err != nil {
		// Shortcut contains only strings, so this cannot fail in practice.
		notes = append(notes, notImportedNote("shortcuts", err))
		return notes
	}
	doc["shortcuts"] = data
	return notes
}

// rectangleShortcutAliases maps upstream WindowAction.aliasName values to the
// action name whose shortcut they stand in for.
var rectangleShortcutAliases = func() map[string]string {
	m := make(map[string]string, len(newWindowAliases))
	for name, alias := range newWindowAliases {
		m[alias] = name
	}
	return m
}()
