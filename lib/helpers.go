package lib

import (
	"reflect"
)

// isUnset reports whether v is nil (for nilable kinds) or the zero value (for
// value kinds). An invalid value (nil interface) counts as unset.
func isUnset(v reflect.Value) bool {
	if !v.IsValid() {
		return true
	}
	switch v.Kind() {
	case reflect.Chan, reflect.Func, reflect.Interface, reflect.Map, reflect.Pointer, reflect.Slice:
		return v.IsNil()
	}
	return v.IsZero()
}

// Coalesce returns the first parameter that is set: non-nil for pointers, maps,
// slices, channels, funcs and interfaces, and non-zero for value types such as
// numbers, strings and structs. If no parameter is set, the zero value is
// returned.
func Coalesce[T any](params ...T) T {
	for _, param := range params {
		if !isUnset(reflect.ValueOf(param)) {
			return param
		}
	}
	var zero T
	return zero
}

func CoalesceString(params ...string) string {
	for _, param := range params {
		if param != "" {
			return param
		}
	}
	return ""
}
