package bind

import (
	"context"
	"go/ast"
	"go/format"
	"go/types"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode"

	"github.com/sagernet/sing-ffi/internal/project"
	E "github.com/sagernet/sing/common/exceptions"

	"golang.org/x/tools/go/packages"
)

type Sources struct {
	Job                 *project.Job
	Async, Callbacks    bool
	AsyncCallbacks      bool
	Go, Header, Swift   []byte
	Kotlin, JNI, CSharp []byte
}

type module struct {
	javaPackage, libName  string
	namespace, entrypoint string
	name                  string
	pkg                   *types.Package
	values                []*value
	byType                map[string]*value
	constants             []namedConstant
	functions             []function
}

type function struct {
	property    string
	member      string
	constructor bool
	receiver    *value
	name        string
	params      []field
	result      *value
	hasError    bool
	async       bool
}

type field struct {
	name string
	typ  *value
}

type flow uint8

const (
	plain flow = iota
	toGo
	toHost
)

type value struct {
	goType           types.Type
	object, callback bool
	methods          []function
	id               int
	goName, name     string
	kind             types.BasicKind
	fields           []field
	element          *value
	length           int64
	input, output    bool
	checksLength     bool
	byteSlice        bool
}

func Generate(ctx context.Context, job *project.Job, env ...string) (*Sources, error) {
	work, err := os.MkdirTemp("", "sing-ffi-bind-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(work)
	overlayPath := filepath.Join(work, "overlay.json")
	err = project.WriteOverlay(overlayPath, job.Builds[0].Overlay)
	if err != nil {
		return nil, err
	}
	flags := append(job.Builds[0].BuildFlags(), "-buildmode="+job.BuildMode(), "-overlay="+overlayPath)
	pkgs, err := packages.Load(&packages.Config{
		Context:    ctx,
		BuildFlags: flags,
		Dir:        job.Dir,
		Mode:       packages.LoadSyntax,
		Env:        append(os.Environ(), env...),
	}, ".")
	if err != nil {
		return nil, E.Cause(err, "load Go package")
	}
	if len(pkgs) != 1 {
		return nil, E.New("expected one Go package in ", job.Dir)
	}
	p := pkgs[0]
	if len(p.Errors) > 0 {
		return nil, p.Errors[0]
	}
	if p.Name == "main" {
		return nil, E.New("cannot bind a main package")
	}
	m := module{
		name: job.Name, pkg: p.Types, byType: make(map[string]*value),
		javaPackage: job.Platform.JavaPackage, libName: job.Platform.LibName,
		namespace: job.Platform.Namespace, entrypoint: job.Platform.Entrypoint,
	}
	if err := m.collect(p, job.Exclude); err != nil {
		return nil, err
	}
	src, err := format.Source(m.goSource())
	if err != nil {
		return nil, E.Cause(err, "format Go bindings")
	}
	sources := &Sources{Job: job, Async: m.hasAsync(), Callbacks: m.hasCallbacks(), AsyncCallbacks: m.hasAsyncCallbacks(), Go: src}
	switch target := job.Platform.Binding(); target {
	case "swift":
		sources.Swift = m.swiftSource()
		sources.Header = m.header()
	case "csharp":
		sources.CSharp = m.csharpSource()
	case "kotlin", "android":
		sources.Kotlin = m.kotlinSource(target == "kotlin")
		sources.JNI = m.jniSource()
	default:
		return nil, E.New("unknown target ", target)
	}
	return sources, nil
}

func (m *module) hasAsync() bool {
	return slices.ContainsFunc(m.functions, func(f function) bool { return f.async })
}

func (m *module) hasObjects() bool {
	return slices.ContainsFunc(m.values, func(v *value) bool { return v.object })
}

func (m *module) hasCallbacks() bool {
	return slices.ContainsFunc(m.values, func(v *value) bool { return v.callback })
}

func (m *module) hasAsyncCallbacks() bool {
	return slices.ContainsFunc(m.values, func(v *value) bool {
		return v.callback && slices.ContainsFunc(v.methods, func(f function) bool { return f.async })
	})
}

func (f function) symbol() string {
	if f.receiver != nil {
		return f.receiver.name + "_" + f.name
	}
	return f.name
}

func (m *module) collect(p *packages.Package, exclude []string) error {
	scope := p.Types.Scope()
	for _, symbol := range scope.Names() {
		if !ast.IsExported(symbol) || slices.Contains(exclude, symbol) {
			continue
		}
		switch obj := scope.Lookup(symbol).(type) {
		case *types.Const:
			c, err := bindConstant(obj)
			if err != nil {
				return E.Cause(err, symbol)
			}
			m.constants = append(m.constants, c)
		case *types.Func:
			f, err := m.signature(obj, false)
			if err != nil {
				return E.Cause(err, obj.FullName())
			}
			m.functions = append(m.functions, f)
		}
	}
	if len(m.functions) == 0 {
		return E.New("no exported functions in ", p.PkgPath)
	}

	names := make(map[string]*value)
	for i := 0; i < len(m.values); i++ {
		v := m.values[i]
		if v.name == "" {
			continue
		}
		if prev := names[v.name]; prev != nil {
			return E.New("cannot bind ", v.name, " as both a record and an object")
		}
		names[v.name] = v
		if v.object {
			methods := types.NewMethodSet(v.goType)
			if ptr, ok := v.goType.(*types.Pointer); ok {
				if err := m.objectFields(v, ptr.Elem().Underlying().(*types.Struct), methods, exclude); err != nil {
					return err
				}
			}
			for method := range methods.Methods() {
				fn := method.Obj().(*types.Func)
				if !fn.Exported() || fn.Pkg() != m.pkg && len(method.Index()) > 1 || slices.Contains(exclude, v.name+"."+fn.Name()) {
					continue
				}
				f, err := m.signature(fn, false)
				if err != nil {
					return E.Cause(err, fn.FullName())
				}
				f.receiver = v
				m.functions = append(m.functions, f)
			}
		}
		if v.callback {
			iface := v.goType.Underlying().(*types.Interface)
			if iface.NumMethods() == 0 || !iface.IsMethodSet() {
				return E.New("expected a nonempty interface: ", v.name)
			}
			for fn := range iface.Methods() {
				if !fn.Exported() {
					return E.New("cannot implement unexported interface method ", fn.FullName())
				}
				f, err := m.signature(fn, true)
				if err != nil {
					return E.Cause(err, fn.FullName())
				}
				v.methods = append(v.methods, f)
			}
			if err := checkNames(v.methods); err != nil {
				return E.Cause(err, v.name)
			}
		}
	}
	for _, v := range m.values {
		if v.input {
			if v.element != nil && v.element.object {
				return E.New("arrays of Go objects can only be returned to the host: ", v.goType)
			}
			v.checksLength = v.hasArray(make(map[*value]bool))
		}
	}
	return checkNames(m.functions)
}

func (m *module) objectFields(v *value, st *types.Struct, methods *types.MethodSet, exclude []string) error {
	var generated, private bool
	members := make(map[string]int)
	for method := range methods.Methods() {
		members[lowerCamel(method.Obj().Name())]++
	}
	for member := range st.Fields() {
		if member.Exported() {
			members[lowerCamel(member.Name())]++
		} else {
			private = true
		}
	}
	for member := range st.Fields() {
		name := member.Name()
		if !member.Exported() || member.Embedded() || slices.Contains(exclude, v.name+"."+name) {
			continue
		}
		if methods.Lookup(m.pkg, "Get"+name) != nil || methods.Lookup(m.pkg, "Set"+name) != nil {
			continue
		}
		out, err := m.resolve(member.Type(), toHost)
		if err != nil {
			return E.Cause(err, v.name, ".", name)
		}
		in, err := m.resolve(member.Type(), toGo)
		if err != nil {
			return E.Cause(err, v.name, ".", name)
		}
		out.mark(false)
		in.mark(true)
		get := function{receiver: v, name: "Get" + name, member: name, result: out}
		set := function{receiver: v, name: "Set" + name, member: name, params: []field{{"value", in}}}
		if out == in && members[lowerCamel(name)] == 1 && !in.hasArray(make(map[*value]bool)) {
			get.property, set.property = name, name
		}
		m.functions = append(m.functions, get, set)
		generated = true
	}
	constructor := "New" + v.name
	if generated && !private && m.pkg.Scope().Lookup(constructor) == nil && !slices.Contains(exclude, constructor) {
		v.mark(false)
		m.functions = append(m.functions, function{name: constructor, result: v, constructor: true})
	}
	return nil
}

func checkNames(functions []function) error {
	seen := make(map[string]string)
	symbols := make(map[string]bool)
	for _, f := range functions {
		name := f.symbol()
		if symbols[name] {
			return E.New("duplicate binding symbol ", name)
		}
		symbols[name] = true
		key := lowerCamel(name)
		if f.receiver != nil {
			key = f.receiver.name + "." + lowerCamel(f.name)
		}
		if prev := seen[key]; prev != "" {
			return E.New(name, " conflicts with ", prev, " after name conversion")
		}
		seen[key] = name
	}
	return nil
}

func (m *module) signature(fn *types.Func, reverse bool) (function, error) {
	sig := fn.Signature()
	f := function{name: fn.Name()}
	if sig.TypeParams().Len() != 0 || sig.Variadic() {
		return f, E.New("generic or variadic function")
	}
	params, result := toGo, toHost
	if reverse {
		params, result = toHost, toGo
	}
	for i := range sig.Params().Len() {
		param := sig.Params().At(i)
		named, _ := types.Unalias(param.Type()).(*types.Named)
		if named != nil && named.Obj().Name() == "Context" && named.Obj().Pkg().Path() == "context" {
			if i != 0 {
				return f, E.New("context.Context must be the first argument")
			}
			f.async = true
			continue
		}
		t, err := m.resolve(param.Type(), params)
		if err != nil {
			return f, E.Cause(err, "argument ", i+1)
		}
		t.mark(!reverse)
		f.params = append(f.params, field{param.Name(), t})
	}
	results := sig.Results()
	n := results.Len()
	if n > 0 && types.Identical(results.At(n-1).Type(), types.Universe.Lookup("error").Type()) {
		f.hasError = true
		n--
	}
	if f.async && !f.hasError {
		return f, E.New("context.Context requires error as the last result")
	}
	if n > 1 {
		return f, E.New("expected one value and an optional error")
	}
	if n == 1 {
		t, err := m.resolve(results.At(0).Type(), result)
		if err != nil {
			return f, E.Cause(err, "result")
		}
		t.mark(reverse)
		f.result = t
	}
	return f, nil
}

func (m *module) resolve(t types.Type, direction flow) (*value, error) {
	t = types.Unalias(t)
	if direction == plain {
		switch t.Underlying().(type) {
		case *types.Pointer, *types.Interface:
			return nil, E.New("expected a plain value, got ", t)
		}
	}
	key := types.TypeString(t, nil)
	if _, ok := t.Underlying().(*types.Interface); ok && direction == toHost {
		key += ":ref"
	}
	if v := m.byType[key]; v != nil {
		return v, nil
	}
	v := &value{goType: t, id: len(m.values), goName: types.TypeString(t, func(*types.Package) string { return "target" })}
	m.byType[key] = v
	m.values = append(m.values, v)
	named, _ := t.(*types.Named)
	if named != nil && (named.Obj().Pkg() != m.pkg || !named.Obj().Exported() || named.TypeArgs().Len() != 0) {
		return nil, E.New("unsupported named type ", t)
	}
	switch u := t.Underlying().(type) {
	case *types.Pointer:
		elem, _ := types.Unalias(u.Elem()).(*types.Named)
		if elem == nil || named != nil || elem.Obj().Pkg() != m.pkg || !elem.Obj().Exported() || elem.TypeArgs().Len() != 0 {
			return nil, E.New("expected a pointer to a local exported struct, got ", t)
		}
		if _, ok := elem.Underlying().(*types.Struct); !ok {
			return nil, E.New("expected a pointer to a struct, got ", t)
		}
		v.object = true
		v.name = elem.Obj().Name()
	case *types.Interface:
		if named == nil {
			return nil, E.New("expected a named interface, got ", t)
		}
		v.name = named.Obj().Name()
		if direction == toHost {
			v.object = true
			v.name += "Ref"
		} else {
			v.callback = true
		}
	case *types.Basic:
		v.kind = u.Kind()
		if v.kind != types.String && width[v.kind] == 0 {
			return nil, E.New("unsupported type ", t)
		}
	case *types.Struct:
		if named == nil {
			return nil, E.New("expected a named struct, got ", t)
		}
		v.name = named.Obj().Name()
		seen := make(map[string]string)
		for member := range u.Fields() {
			if !member.Exported() {
				return nil, E.New(t, " has private field ", member.Name())
			}
			key := lowerCamel(member.Name())
			if prev := seen[key]; prev != "" {
				return nil, E.New(member.Name(), " conflicts with ", prev, " in ", t)
			}
			seen[key] = member.Name()
			ft, err := m.resolve(member.Type(), plain)
			if err != nil {
				return nil, E.Cause(err, t, ".", member.Name())
			}
			if ft.hasObject() {
				return nil, E.New("expected a plain value, got ", member.Type(), " in ", t, ".", member.Name())
			}
			v.fields = append(v.fields, field{member.Name(), ft})
		}
	case *types.Slice, *types.Array:
		var elem types.Type
		if array, ok := u.(*types.Array); ok {
			elem, v.length = array.Elem(), array.Len()
		} else {
			elem, v.length = u.(*types.Slice).Elem(), -1
			v.byteSlice = types.Identical(elem, types.Typ[types.Uint8])
		}
		elementFlow := plain
		if _, ok := elem.Underlying().(*types.Pointer); ok {
			elementFlow = toHost
		}
		et, err := m.resolve(elem, elementFlow)
		if err != nil {
			return nil, err
		}
		if et.kind == types.Invalid && et.name == "" && et.element == nil {
			return nil, E.New("recursive array ", t)
		}
		v.element = et
	default:
		return nil, E.New("unsupported type ", t)
	}
	return v, nil
}

func (v *value) mark(input bool) {
	if input {
		if v.input {
			return
		}
		v.input = true
	} else {
		if v.output {
			return
		}
		v.output = true
	}
	if v.element != nil {
		v.element.mark(input)
	}
	for _, field := range v.fields {
		field.typ.mark(input)
	}
}

func (v *value) hasArray(seen map[*value]bool) bool {
	if seen[v] {
		return false
	}
	seen[v] = true
	if v.element != nil {
		return v.length >= 0 || v.element.hasArray(seen)
	}
	return slices.ContainsFunc(v.fields, func(f field) bool { return f.typ.hasArray(seen) })
}

func lowerCamel(name string) string {
	r := []rune(name)
	i := 0
	for i < len(r) && unicode.IsUpper(r[i]) {
		if i > 0 && i+1 < len(r) && unicode.IsLower(r[i+1]) {
			break
		}
		i++
	}
	return strings.ToLower(string(r[:i])) + string(r[i:])
}

func (v *value) hasObject() bool {
	return v.object || v.element != nil && v.element.hasObject()
}
