package engine

import (
	"slices"
	"strings"
)

func knownList(names string) string {
	if names == "" {
		return ""
	}
	return "; it knows " + names
}

func sourceNames(m map[string]HealthSource) string {
	return strings.Join(slices.Sorted(mapKeys(m)), ", ")
}

func mapKeys[V any](m map[string]V) func(func(string) bool) {
	return func(yield func(string) bool) {
		for k := range m {
			if !yield(k) {
				return
			}
		}
	}
}
