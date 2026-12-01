package main

import (
	"maps"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// settingsKeys must list every preference exactly once, agreeing with the
// snapshot, both document shapes and the preference inventory.
func TestSettingsKeysAgree(t *testing.T) {
	var table []string
	for _, k := range settingsKeys {
		table = append(table, k.key)
	}
	slices.Sort(table)
	for _, typ := range []reflect.Type{
		reflect.TypeOf(SettingsSnapshot{}),
		reflect.TypeOf(settingsDocument{}),
		reflect.TypeOf(versionedSettingsDocument{}),
	} {
		names := jsonFieldNames(typ)
		delete(names, "version")
		if want := slices.Sorted(maps.Keys(names)); !slices.Equal(table, want) {
			assert.Failf(t, "test failure", "settingsKeys and %s differ:\n table %v\n type  %v", typ.Name(), table, want)
		}
	}

	status := map[string]string{}
	lines := strings.Split(strings.TrimSpace(string(mustReadFile(t, "docs/preference-inventory.tsv"))), "\n")
	for _, line := range lines[1:] {
		fields := strings.Split(line, "\t")
		require.GreaterOrEqualf(t, len(fields), 4, "short inventory row: %q", line)
		status[fields[0]] = fields[3]
	}
	supported := func(key string) bool { return status[key] == "supported" || status[key] == "partial" }
	for _, k := range settingsKeys {
		if k.rect != 0 && !supported(k.key) {
			assert.Failf(t, "test failure", "%s converts a Rectangle default but its inventory status is %q", k.key, status[k.key])
		}
		assert.Falsef(t, k.rect == 0 && status[k.key] != "", "%s is in the inventory but has no Rectangle conversion", k.key)
	}
	for key := range status {
		assert.Falsef(t, supported(key) && rectangleNotImportedKeys[key] == "" && !slices.Contains(table, key), "inventory preference %s is not in settingsKeys", key)
	}
}

// Every key decoded by its field type must have a decoder for that type.
func TestSettingsKeysHaveDecoders(t *testing.T) {
	for _, k := range settingsKeys {
		if k.manual || k.decode != nil {
			continue
		}
		var s SettingsSnapshot
		err := decodeSettingsField(k.key, []byte("null"), settingsField(&s, k.key))
		assert.Falsef(t, err == nil || !strings.HasPrefix(err.Error(), k.key+" must be "), "%s: null gave %v", k.key, err)
	}
}
