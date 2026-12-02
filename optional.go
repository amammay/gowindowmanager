package main

// optional is a value that may be absent. The zero value is absent.
type optional[T any] struct {
	value T
	ok    bool
}

// some returns a present optional holding v.
func some[T any](v T) optional[T] { return optional[T]{value: v, ok: true} }

// get returns the value and reports whether it is present. An absent optional
// returns the zero value.
func (o optional[T]) get() (T, bool) { return o.value, o.ok }

// isSet reports whether the value is present.
func (o optional[T]) isSet() bool { return o.ok }

// set stores v and marks it present.
func (o *optional[T]) set(v T) { *o = some(v) }

// clear marks the value absent and drops it.
func (o *optional[T]) clear() { *o = optional[T]{} }
