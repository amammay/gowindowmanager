package snaparea

// DefaultLandscape is upstream's SnapAreaModel.defaultLandscape.
func DefaultLandscape() map[Directional]Config {
	return map[Directional]Config{
		DirTopLeft:     {Action: ActTopLeft},
		DirTop:         {Action: ActMaximize},
		DirTopRight:    {Action: ActTopRight},
		DirLeft:        {Compound: CompoundLeftTopBottomHalf},
		DirRight:       {Compound: CompoundRightTopBottomHalf},
		DirBottomLeft:  {Action: ActBottomLeft},
		DirBottom:      {Compound: CompoundThirds},
		DirBottomRight: {Action: ActBottomRight},
	}
}

// DefaultPortrait is upstream's SnapAreaModel.defaultPortrait.
func DefaultPortrait() map[Directional]Config {
	return map[Directional]Config{
		DirTopLeft:     {Action: ActTopLeft},
		DirTop:         {Action: ActMaximize},
		DirTopRight:    {Action: ActTopRight},
		DirLeft:        {Compound: CompoundPortraitThirdsSide},
		DirRight:       {Compound: CompoundPortraitThirdsSide},
		DirBottomLeft:  {Action: ActBottomLeft},
		DirBottom:      {Compound: CompoundHalves},
		DirBottomRight: {Action: ActBottomRight},
	}
}

// DefaultOptions returns upstream's defaults: 5-point margins, a 20-point
// corner, a 145-point short edge, no early distance, nothing ignored, the
// default maps, and the Todo exception off with the right sidebar side.
func DefaultOptions() Options {
	return Options{
		MarginTop: 5, MarginBottom: 5, MarginLeft: 5, MarginRight: 5,
		CornerSize: 20, ShortEdgeSize: 145, EarlyDistance: 0,
		Ignored:   0,
		Landscape: DefaultLandscape(),
		Portrait:  DefaultPortrait(),
		TodoSide:  TodoSideRight,
	}
}

// Migrate is SnapAreaModel.migrate as a pure function. It starts from
// the given landscape and portrait maps, which are not modified, and returns the
// migrated copies. sixths is Defaults.sixthsSnapArea.userEnabled, and ignored is
// the ignoredSnapAreas bitmask.
func Migrate(landscape, portrait map[Directional]Config, sixths bool, ignored Option) (map[Directional]Config, map[Directional]Config) {
	land := CloneMap(landscape)
	port := CloneMap(portrait)

	if sixths {
		land[DirTop] = Config{Compound: CompoundTopSixths}
		land[DirBottom] = Config{Compound: CompoundBottomSixths}
	}

	if ignored <= 0 {
		return land, port
	}

	optionFor := []struct {
		d   Directional
		opt Option
	}{
		{DirTopLeft, OptTopLeft},
		{DirTop, OptTop},
		{DirTopRight, OptTopRight},
		{DirLeft, OptLeft},
		{DirRight, OptRight},
		{DirBottomLeft, OptBottomLeft},
		{DirBottom, OptBottom},
		{DirBottomRight, OptBottomRight},
	}
	for _, o := range optionFor {
		if ignored.contains(o.opt) {
			delete(land, o.d)
			delete(port, o.d)
		}
	}

	if ignored.contains(OptBottomLeftShort) && ignored.contains(OptTopLeftShort) {
		land[DirLeft] = Config{Action: ActLeftHalf}
	}
	if ignored.contains(OptBottomRightShort) && ignored.contains(OptTopRightShort) {
		land[DirRight] = Config{Action: ActRightHalf}
	}
	return land, port
}

// CloneMap returns a copy of m. The copy is never nil, even when m is.
func CloneMap(m map[Directional]Config) map[Directional]Config {
	out := make(map[Directional]Config, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}
