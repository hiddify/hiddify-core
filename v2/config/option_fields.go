package config

import (
	"reflect"
	"strings"
	"sync"

	"github.com/sagernet/sing-box/option"
)

// optionField is a field of an options struct: its name in the config, empty for one that has none, and
// whether options can be below it.
type optionField struct {
	index int
	name  string
	below bool
}

var (
	optionFieldsOf sync.Map // reflect.Type → []optionField
	optionsPackage = reflect.TypeFor[option.Outbound]().PkgPath()
	outboundType   = reflect.TypeFor[option.Outbound]()
	endpointType   = reflect.TypeFor[option.Endpoint]()
)

func optionFields(t reflect.Type) []optionField {
	if fields, ok := optionFieldsOf.Load(t); ok {
		return fields.([]optionField)
	}
	var fields []optionField
	for i := range t.NumField() {
		field := t.Field(i)
		if !field.IsExported() && !field.Anonymous {
			continue
		}
		name, _, _ := strings.Cut(field.Tag.Get("json"), ",")
		if name == "-" {
			name = ""
		}
		below := hasOptionsBelow(field.Type)
		if name != "" || below {
			fields = append(fields, optionField{index: i, name: name, below: below})
		}
	}
	optionFieldsOf.Store(t, fields)
	return fields
}

func hasOptionsBelow(t reflect.Type) bool {
	switch t.Kind() {
	case reflect.Pointer, reflect.Slice, reflect.Array, reflect.Map:
		return hasOptionsBelow(t.Elem())
	case reflect.Struct:
		return t.PkgPath() == optionsPackage
	case reflect.Interface:
		return t.NumMethod() == 0
	}
	return false
}

// optionVisitor is called for what is in the outbounds and endpoints of a config, at any depth: the legs of a
// bond, the outbound of a tunnel, a transport's own TLS. Both may change what they are given.
type optionVisitor struct {
	// item is an outbound or an endpoint, before what is in it
	item func(kind *string, tag string, options *any)
	// field is a field with a name, of the struct owner
	field func(owner reflect.Value, name string, field reflect.Value)
}

func (v optionVisitor) visitAll(options *option.Options) {
	for i := range options.Outbounds {
		v.visit(&options.Outbounds[i])
	}
	for i := range options.Endpoints {
		v.visit(&options.Endpoints[i])
	}
}

// visit goes through pointer, which points to an outbound, an endpoint or the options of one.
func (v optionVisitor) visit(pointer any) {
	v.walk(reflect.ValueOf(pointer))
}

func (v optionVisitor) walk(value reflect.Value) {
	switch value.Kind() {
	case reflect.Pointer:
		if !value.IsNil() {
			v.walk(value.Elem())
		}
	case reflect.Interface:
		// the options of an item, which are a pointer; not an error or a raw value
		if inner := value.Elem(); inner.Kind() == reflect.Pointer && inner.Type().Elem().PkgPath() == optionsPackage {
			v.walk(inner)
		}
	case reflect.Slice, reflect.Array:
		for i := range value.Len() {
			v.walk(value.Index(i))
		}
	case reflect.Map:
		for _, key := range value.MapKeys() { // its values can not be changed in place
			changed := reflect.New(value.Type().Elem()).Elem()
			changed.Set(value.MapIndex(key))
			v.walk(changed)
			value.SetMapIndex(key, changed)
		}
	case reflect.Struct:
		if v.item != nil {
			switch value.Type() {
			case outboundType:
				out := value.Addr().Interface().(*option.Outbound)
				v.item(&out.Type, out.Tag, &out.Options)
			case endpointType:
				end := value.Addr().Interface().(*option.Endpoint)
				v.item(&end.Type, end.Tag, &end.Options)
			}
		}
		for _, field := range optionFields(value.Type()) {
			fieldValue := value.Field(field.index)
			if field.name != "" && v.field != nil {
				v.field(value, field.name, fieldValue)
			}
			if field.below {
				v.walk(fieldValue)
			}
		}
	}
}

// withLegs is outbounds with the legs of every bond among them, for a step that changes the options of each:
// they are pointers, so the bond has the change.
func withLegs(outbounds []option.Outbound) []option.Outbound {
	all := outbounds[:len(outbounds):len(outbounds)]
	for _, out := range outbounds {
		if bond, ok := out.Options.(*option.BondOutboundOptions); ok {
			legs := make([]option.Outbound, len(bond.Outbounds))
			for i, leg := range bond.Outbounds {
				legs[i] = leg.Outbound
			}
			all = append(all, withLegs(legs)...)
		}
	}
	return all
}
