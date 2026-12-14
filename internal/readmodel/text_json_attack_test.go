package readmodel

import (
	"encoding/json"
	"fmt"
	"reflect"
	"testing"

	"github.com/google/jsonschema-go/jsonschema"

	"github.com/amasok/yugao/internal/termsafe"
)

// shadowOf is t with every termsafe.Text made a string (the types before #155), the tags
// as they are. Types of other packages (time.Time) and named non-struct types stay.
func shadowOf(t *testing.T, ty reflect.Type, seen map[reflect.Type]bool) reflect.Type {
	t.Helper()
	switch {
	case ty == reflect.TypeOf(termsafe.Text("")):
		return reflect.TypeOf("")
	case ty.PkgPath() != "" && ty.Kind() != reflect.Struct:
		return ty
	}
	switch ty.Kind() {
	case reflect.Pointer:
		return reflect.PointerTo(shadowOf(t, ty.Elem(), seen))
	case reflect.Slice:
		return reflect.SliceOf(shadowOf(t, ty.Elem(), seen))
	case reflect.Array:
		return reflect.ArrayOf(ty.Len(), shadowOf(t, ty.Elem(), seen))
	case reflect.Map:
		return reflect.MapOf(shadowOf(t, ty.Key(), seen), shadowOf(t, ty.Elem(), seen))
	case reflect.Struct:
		if ty.PkgPath() != reflect.TypeOf(Comment{}).PkgPath() {
			return ty
		}
		if seen[ty] {
			t.Fatalf("%s is recursive", ty)
		}
		seen[ty] = true
		defer delete(seen, ty)
		var fs []reflect.StructField
		byName, promoted := map[string]bool{}, map[string]bool{}
		for i := 0; i < ty.NumField(); i++ {
			f := ty.Field(i)
			if !f.IsExported() {
				continue
			}
			if f.Anonymous {
				// Its fields are promoted into the JSON object: do the same by hand.
				if f.Tag.Get("json") != "" || f.Type.Kind() != reflect.Struct {
					t.Fatalf("%s embeds %s with a tag or a non-struct: the shadow would change the JSON", ty, f.Type)
				}
				inner := shadowOf(t, f.Type, seen)
				for j := 0; j < inner.NumField(); j++ {
					if _, dup := byName[inner.Field(j).Name]; !dup {
						byName[inner.Field(j).Name] = true
						promoted[inner.Field(j).Name] = true
						fs = append(fs, inner.Field(j))
					}
				}
				continue
			}
			if promoted[f.Name] { // the outer field hides the promoted one
				for j := range fs {
					if fs[j].Name == f.Name {
						fs = append(fs[:j], fs[j+1:]...)
						break
					}
				}
				delete(promoted, f.Name)
			}
			byName[f.Name] = true
			fs = append(fs, reflect.StructField{Name: f.Name, Type: shadowOf(t, f.Type, seen), Tag: f.Tag})
		}
		return reflect.StructOf(fs)
	}
	return ty
}

// fill writes a value into v: strings with what JSON escapes, two of each slice, and
// nothing for the zero variant.
func fill(v reflect.Value, n *int, empty bool) {
	switch v.Kind() {
	case reflect.String:
		if v.CanSet() && !empty {
			*n++
			v.SetString(fmt.Sprintf("s%d <&> \"q\"   日本", *n))
		}
	case reflect.Bool:
		v.SetBool(!empty)
	case reflect.Int, reflect.Int64, reflect.Int32:
		if !empty {
			*n++
			v.SetInt(int64(*n))
		}
	case reflect.Pointer:
		v.Set(reflect.New(v.Type().Elem()))
		fill(v.Elem(), n, empty)
	case reflect.Slice:
		v.Set(reflect.MakeSlice(v.Type(), 2, 2))
		for i := 0; i < 2; i++ {
			fill(v.Index(i), n, empty)
		}
	case reflect.Map:
		v.Set(reflect.MakeMap(v.Type()))
		k, e := reflect.New(v.Type().Key()).Elem(), reflect.New(v.Type().Elem()).Elem()
		fill(k, n, false)
		fill(e, n, empty)
		v.SetMapIndex(k, e)
	case reflect.Struct:
		if v.Type().PkgPath() != reflect.TypeOf(Comment{}).PkgPath() {
			return
		}
		for i := 0; i < v.NumField(); i++ {
			if v.Type().Field(i).IsExported() {
				fill(v.Field(i), n, empty)
			}
		}
	}
}

// declared reports whether the struct type ty declares a field of its own (not promoted)
// with the name.
func declared(ty reflect.Type, name string) bool {
	for i := 0; i < ty.NumField(); i++ {
		if f := ty.Field(i); !f.Anonymous && f.Name == name {
			return true
		}
	}
	return false
}

// copyStruct copies the fields of src into the flat shadow dst, but those hidden names.
func copyStruct(dst, src reflect.Value, hidden func(string) bool) {
	for i := 0; i < src.NumField(); i++ {
		f := src.Type().Field(i)
		if !f.IsExported() {
			continue
		}
		if f.Anonymous {
			copyStruct(dst, src.Field(i), func(n string) bool { return hidden(n) || declared(src.Type(), n) })
			continue
		}
		if hidden(f.Name) {
			continue
		}
		if d := dst.FieldByName(f.Name); d.IsValid() {
			copyAsStrings(d, src.Field(i))
		}
	}
}

// copyAsStrings writes src into dst, the shadow of src's type, field by field (the promoted
// fields of an embedded struct are found by name).
func copyAsStrings(dst, src reflect.Value) {
	switch src.Kind() {
	case reflect.Pointer:
		if src.IsNil() {
			return
		}
		dst.Set(reflect.New(dst.Type().Elem()))
		copyAsStrings(dst.Elem(), src.Elem())
	case reflect.Slice:
		if src.IsNil() {
			return
		}
		dst.Set(reflect.MakeSlice(dst.Type(), src.Len(), src.Len()))
		for i := 0; i < src.Len(); i++ {
			copyAsStrings(dst.Index(i), src.Index(i))
		}
	case reflect.Map:
		if src.IsNil() {
			return
		}
		dst.Set(reflect.MakeMap(dst.Type()))
		for _, k := range src.MapKeys() {
			dk, de := reflect.New(dst.Type().Key()).Elem(), reflect.New(dst.Type().Elem()).Elem()
			copyAsStrings(dk, k)
			copyAsStrings(de, src.MapIndex(k))
			dst.SetMapIndex(dk, de)
		}
	case reflect.Struct:
		if src.Type().PkgPath() != reflect.TypeOf(Comment{}).PkgPath() {
			dst.Set(src)
			return
		}
		copyStruct(dst, src, func(string) bool { return false })
	case reflect.String:
		dst.SetString(src.String())
	default:
		dst.Set(src)
	}
}

// The JSON of the readmodel types is the same as when their text fields were strings: the
// same bytes, and the same JSON schema for the MCP tools (#155).
func TestTextJSONShapeUnchanged(t *testing.T) {
	for _, v := range []any{
		Comment{}, Thread{}, ChangeSummary{}, ChangeDetail{}, Diff{}, DiffFile{}, PRState{}, PRChecks{},
		SyncResult{}, GHBoard{}, Overview{}, BoardItem{}, OriginCode{}, FixCommit{}, ReplyDraft{},
		ChangeResult{}, ThreadResult{}, Status{}, Approval{}, ProposeResult{},
	} {
		ty := reflect.TypeOf(v)
		t.Run(ty.Name(), func(t *testing.T) {
			sh := shadowOf(t, ty, map[reflect.Type]bool{})
			for _, empty := range []bool{false, true} {
				n := 0
				orig := reflect.New(ty).Elem()
				fill(orig, &n, empty)
				a, err := json.Marshal(orig.Interface())
				if err != nil {
					t.Fatal(err)
				}
				back := reflect.New(sh)
				copyAsStrings(back.Elem(), orig)
				b, err := json.Marshal(back.Elem().Interface())
				if err != nil {
					t.Fatal(err)
				}
				if string(a) != string(b) {
					t.Errorf("empty=%v: JSON of %s\n  %s\nbut as strings\n  %s", empty, ty, a, b)
				}
				// A Text is a JSON string, whatever it holds.
				var generic any
				if err := json.Unmarshal(a, &generic); err != nil {
					t.Fatal(err)
				}
			}
			sa, err := jsonschema.ForType(ty, &jsonschema.ForOptions{})
			if err != nil {
				t.Fatal(err)
			}
			sb, err := jsonschema.ForType(sh, &jsonschema.ForOptions{})
			if err != nil {
				t.Fatal(err)
			}
			ja, _ := json.Marshal(sa)
			jb, _ := json.Marshal(sb)
			if string(ja) != string(jb) {
				t.Errorf("schema of %s\n  %s\nbut as strings\n  %s", ty, ja, jb)
			}
		})
	}
}
