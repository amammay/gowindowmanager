package snapdrag

import (
	"github.com/stretchr/testify/require"
	"testing"
)

func TestSnapHistorySizeCategoryList(t *testing.T) {
	size := []string{"almost-maximize", "maximize-height", "larger", "smaller", "larger-width", "smaller-width", "larger-height", "smaller-height"}
	for _, name := range size {
		require.Truef(t, IsSizeAction(name), "%s must be a size action", name)
	}
	for _, name := range []string{"left-half", "maximize", "first-third", "center", "move-left", "tile-rows", "restore", "left-todo"} {
		require.Falsef(t, IsSizeAction(name), "%s must not be a size action", name)
	}
}
