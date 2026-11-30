package main

import (
	"testing"

	"github.com/amammay/gowindowmanager/internal/snaparea"
	"github.com/stretchr/testify/assert"
)

// Every action name the resolver can return must be a catalogued action, and no
// name may repeat. The catalogue check is in package main, which owns LookupAction.
func TestSnapActionNamesAreCatalogued(t *testing.T) {
	seen := map[string]bool{}
	names := snaparea.ActionNames()
	for _, name := range names {
		assert.Falsef(t, seen[name], "duplicate action name %q", name)
		seen[name] = true
		_, ok := LookupAction(name)
		assert.Truef(t, ok, "LookupAction(%q) is not accepted", name)
	}
	assert.Lenf(t, names, 37, "got %d snap action names, want 37", len(names))
}
