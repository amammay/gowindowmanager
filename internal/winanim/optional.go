package winanim

// optional is a value that may be absent. The zero value is absent.
type optional[T any] struct {
	value T
	ok    bool
}

// some returns a present optional holding v.
func some[T any](v T) optional[T] { return optional[T]{value: v, ok: true} }

// optionalOf returns v as present when ok is set, and absent otherwise, so a
// two-result read such as w.AppBundleID() converts in one call.
func optionalOf[T any](v T, ok bool) optional[T] {
	if !ok {
		return optional[T]{}
	}
	return some(v)
}

// get returns the value and reports whether it is present. An absent optional
// returns the zero value.
func (o optional[T]) get() (T, bool) { return o.value, o.ok }

// isSet reports whether the value is present.
func (o optional[T]) isSet() bool { return o.ok }
