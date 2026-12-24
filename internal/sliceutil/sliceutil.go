// Package sliceutil holds small slice helpers shared by the library packages.
package sliceutil

import "slices"

// FirstOf returns a copy of xs that keeps only the first element for each key.
func FirstOf[T any, K comparable](xs []T, key func(T) K) []T {
	seen := make(map[K]bool, len(xs))

	return slices.DeleteFunc(slices.Clone(xs), func(x T) bool {
		k := key(x)
		repeat := seen[k]
		seen[k] = true

		return repeat
	})
}

// Map returns f of each element, or nil if there are none.
func Map[T, U any](xs []T, f func(T) U) []U {
	var out []U
	for _, x := range xs {
		out = append(out, f(x))
	}

	return out
}
