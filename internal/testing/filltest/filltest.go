// Package filltest sets every field of a struct for round-trip tests, so a
// field added after the test was written is covered without editing it.
package filltest

import (
	"fmt"
	"reflect"
	"strconv"
)

// Special ends every string Fill sets, so a round trip checks each field's
// escaping: XML's markup characters, a PDF string's delimiters and escape,
// and a non-ASCII letter.
const Special = ` &<>"'()\é`

// Fill sets every exported field reachable from ptr to a distinct non-zero
// value. A string holds its own path, such as "Authors.SortName 1", so a
// failure names the field, followed by Special. A slice gets two elements, a
// pointer a filled target.
//
// override sets a field the derived value cannot satisfy, keyed by its path
// without indices ("Authors.SortName"). Its value is assigned to every
// occurrence as is, so a zero value leaves the field unset.
func Fill(ptr any, override map[string]any) {
	fill(reflect.ValueOf(ptr).Elem(), "", "", override)
}

func fill(v reflect.Value, path, suffix string, set map[string]any) {
	if o, ok := set[path]; ok {
		v.Set(reflect.ValueOf(o))
		return
	}

	switch v.Kind() {
	case reflect.Struct:
		for i := range v.NumField() {
			f := v.Type().Field(i)
			if !f.IsExported() {
				continue
			}

			p := f.Name
			if path != "" {
				p = path + "." + f.Name
			}

			fill(v.Field(i), p, suffix, set)
		}
	case reflect.Pointer:
		v.Set(reflect.New(v.Type().Elem()))
		fill(v.Elem(), path, suffix, set)
	case reflect.Slice:
		v.Set(reflect.MakeSlice(v.Type(), 2, 2))

		for i := range 2 {
			fill(v.Index(i), path, suffix+" "+strconv.Itoa(i), set)
		}
	case reflect.String:
		v.SetString(path + suffix + Special)
	case reflect.Bool:
		v.SetBool(true)
	default:
		panic(fmt.Sprintf("filltest: no value for %s (%s); pass one in override", path, v.Type()))
	}
}

// Set returns the paths of v's top-level fields that hold a value. An empty
// slice or map counts as unset, since a reader may return either for none.
func Set(v any) []string {
	rv := reflect.ValueOf(v)

	var out []string

	for i := range rv.NumField() {
		f := rv.Field(i)

		switch f.Kind() {
		case reflect.Slice, reflect.Map:
			if f.Len() == 0 {
				continue
			}
		default:
			if f.IsZero() {
				continue
			}
		}

		out = append(out, rv.Type().Field(i).Name)
	}

	return out
}
