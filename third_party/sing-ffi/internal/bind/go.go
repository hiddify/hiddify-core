package bind

import (
	"bytes"
	"fmt"
	"go/types"
	"slices"
	"strings"
)

func (m *module) cTypes() string {
	decl := fmt.Sprintf("typedef struct { void *data; size_t size; int32_t failed; } %sResult;\n", m.name)
	if m.hasAsync() {
		decl += fmt.Sprintf("typedef void (*%[1]sCompletion)(uintptr_t user, %[1]sResult result);\n", m.name)
	}
	if m.hasCallbacks() {
		decl += fmt.Sprintf("typedef void (*%[1]sDispatch)(uintptr_t user, int32_t method, void *data, size_t size, %[1]sResult *out);\n", m.name)
	}
	return decl
}

func (m *module) header() []byte {
	var b bytes.Buffer
	b.WriteString("#pragma once\n#include <stddef.h>\n#include <stdint.h>\n")
	b.WriteString(m.cTypes())
	fmt.Fprintf(&b, "void ffi_%s_free(void *data);\n", m.name)
	if m.hasObjects() {
		fmt.Fprintf(&b, "uint64_t ffi_%[1]s_object_retain(uint64_t handle);\nvoid ffi_%[1]s_object_release(uint64_t handle);\n", m.name)
	}
	if m.hasCallbacks() {
		fmt.Fprintf(&b, `void *ffi_%[1]s_alloc(size_t size);
uint64_t ffi_%[1]s_callback_create(uintptr_t user, %[1]sDispatch dispatch);
void ffi_%[1]s_callback_release(uint64_t handle);
`, m.name)
	}
	if m.hasAsyncCallbacks() {
		fmt.Fprintf(&b, "int32_t ffi_%s_callback_complete(uint64_t id, void *data, size_t size, int32_t failed);\n", m.name)
	}
	if m.hasAsync() {
		fmt.Fprintf(&b, `uint64_t ffi_%[1]s_context_create(void);
void ffi_%[1]s_context_cancel(uint64_t handle);
void ffi_%[1]s_context_release(uint64_t handle);
`, m.name)
	}
	for _, f := range m.functions {
		ret, params := m.name+"Result", "void *data, size_t size"
		if f.async {
			ret = "void"
			params = "uint64_t handle, " + params + ", uintptr_t user, " + m.name + "Completion completion"
		}
		fmt.Fprintf(&b, "%s ffi_%s_%s(%s);\n", ret, m.name, f.symbol(), params)
	}
	return b.Bytes()
}

func (m *module) goSource() []byte {
	var b bytes.Buffer
	b.WriteString("package main\n/*\n#include <stdint.h>\n#include <stdlib.h>\n")
	b.WriteString(m.cTypes())
	if m.hasAsync() {
		fmt.Fprintf(&b, "static inline void complete(%[1]sCompletion fn, uintptr_t user, %[1]sResult result) { fn(user, result); }\n", m.name)
	}
	if m.hasCallbacks() {
		fmt.Fprintf(&b, "static inline void invoke(%[1]sDispatch fn, uintptr_t user, int32_t method, void *data, size_t size, %[1]sResult *out) { fn(user, method, data, size, out); }\n", m.name)
	}
	b.WriteString("*/\nimport \"C\"\nimport (\n\"unsafe\"\n\"encoding/binary\"\n")
	references := m.hasAsync() || m.hasObjects() || m.hasCallbacks()
	if references {
		b.WriteString("\"errors\"\n\"sync\"\n")
	}
	if m.hasAsync() || m.hasCallbacks() {
		b.WriteString("\"context\"\n")
	}
	if m.hasCallbacks() {
		b.WriteString("\"runtime\"\n")
	}
	if slices.ContainsFunc(m.values, func(v *value) bool { return v.kind == types.Float32 || v.kind == types.Float64 }) {
		b.WriteString("\"math\"\n")
	}
	fmt.Fprintf(&b, "target %q\n)\n", m.pkg.Path())
	fmt.Fprintf(&b, `func main() {}

//export ffi_%[1]s_free
func ffi_%[1]s_free(data unsafe.Pointer) { C.free(data) }

type input []byte
func (r *input) take(n int) []byte {
	data:=(*r)[:n:n]
	*r=(*r)[n:]
	return data
}
func (r *input) count() int {return int(binary.LittleEndian.Uint64(r.take(8)))}
func count(b []byte,n int) []byte {return binary.LittleEndian.AppendUint64(b,uint64(n))}
func result(size int) C.%[1]sResult {
	out:=C.%[1]sResult{size:C.size_t(size)}
	if size>0 {out.data=C.malloc(out.size)}
	return out
}
func failure(err error) C.%[1]sResult {
	message:=err.Error()
	out:=result(len(message))
	copy(unsafe.Slice((*byte)(out.data),len(message)),message)
	out.failed=1
`, m.name)
	if m.hasAsync() || m.hasCallbacks() {
		b.WriteString(`switch {
	case errors.Is(err, context.Canceled):
		out.failed=2
	case errors.Is(err, context.DeadlineExceeded):
		out.failed=3
	}
`)
	}
	b.WriteString("return out\n}\n")
	if references {
		m.goReferences(&b)
	}
	if m.hasAsync() {
		m.goContexts(&b)
	}
	for _, v := range m.values {
		if v.input {
			v.goRead(&b)
		}
		if v.output {
			v.goSize(&b)
			v.goWrite(&b)
		}
	}
	for _, f := range m.functions {
		m.goFunction(&b, f)
	}
	return b.Bytes()
}

func (m *module) goContexts(b *bytes.Buffer) {
	fmt.Fprintf(b, `
type callContext struct {
	ctx context.Context
	cancel context.CancelFunc
}

//export ffi_%[1]s_context_create
func ffi_%[1]s_context_create() C.uint64_t {
	ctx, cancel := context.WithCancel(context.Background())
	return C.uint64_t(retain(callContext{ctx, cancel}))
}

//export ffi_%[1]s_context_cancel
func ffi_%[1]s_context_cancel(handle C.uint64_t) {
	if cancel := lookup[callContext](uint64(handle)).cancel; cancel != nil {
		cancel()
	}
}

//export ffi_%[1]s_context_release
func ffi_%[1]s_context_release(handle C.uint64_t) {
	if c,ok := drop(uint64(handle)).(callContext); ok { c.cancel() }
}

func run(handle C.uint64_t, user C.uintptr_t, completion C.%[1]sCompletion, call func(context.Context) C.%[1]sResult) {
	ctx := lookup[callContext](uint64(handle)).ctx
	var out C.%[1]sResult
	if ctx == nil || ctx.Err() != nil {
		out = failure(context.Canceled)
	} else {
		out = call(ctx)
	}
	ffi_%[1]s_context_release(handle)
	C.complete(completion, user, out)
}
`, m.name)
}

func (m *module) goFunction(b *bytes.Buffer, f function) {
	name := "ffi_" + m.name + "_" + f.symbol()
	params, ret := "data unsafe.Pointer,size C.size_t", "C."+m.name+"Result"
	if f.async {
		params = "handle C.uint64_t," + params + ",user C.uintptr_t,completion C." + m.name + "Completion"
		ret = ""
	}
	fmt.Fprintf(b, "\n//export %s\nfunc %s(%s) %s {\n", name, name, params, ret)
	var args, returns []string
	if f.async {
		args = append(args, "ctx")
	}
	if len(f.params) > 0 || f.receiver != nil {
		b.WriteString("r:=input(unsafe.Slice((*byte)(data),int(size)))\n")
	}
	target := "target"
	if f.receiver != nil {
		fmt.Fprintf(b, "obj:=lookup[%s](binary.LittleEndian.Uint64(r.take(8)))\n", f.receiver.goName)
		target = "obj"
	}
	for i, p := range f.params {
		arg := fmt.Sprintf("r.read%d()", p.typ.id)
		if f.async {
			fmt.Fprintf(b, "p%d:=%s\n", i, arg)
			arg = fmt.Sprintf("p%d", i)
		}
		args = append(args, arg)
	}
	if f.async {
		fmt.Fprintf(b, "go run(handle,user,completion,func(ctx context.Context) C.%sResult {\n", m.name)
	}
	if f.receiver != nil {
		b.WriteString("if obj==nil {return failure(errReleased)}\n")
	}
	if f.result != nil {
		returns = append(returns, "v")
	}
	if f.hasError {
		returns = append(returns, "err")
	}
	if len(returns) > 0 {
		fmt.Fprintf(b, "%s:=", strings.Join(returns, ","))
	}
	switch {
	case f.constructor:
		fmt.Fprintf(b, "new(target.%s)\n", f.result.name)
	case f.member != "" && f.result != nil:
		fmt.Fprintf(b, "obj.%s\n", f.member)
	case f.member != "":
		fmt.Fprintf(b, "obj.%s = %s\n", f.member, args[0])
	default:
		fmt.Fprintf(b, "%s.%s(%s)\n", target, f.name, strings.Join(args, ","))
	}
	if f.hasError {
		b.WriteString("if err!=nil{return failure(err)}\n")
	}
	if f.result != nil {
		fmt.Fprintf(b, "n:=size%[1]d(v)\nout:=result(n)\nwrite%[1]d(unsafe.Slice((*byte)(out.data),n)[:0],v)\nreturn out\n", f.result.id)
	} else {
		b.WriteString("return result(0)\n")
	}
	if f.async {
		b.WriteString("})\n")
	}
	b.WriteString("}\n")
}

var width = map[types.BasicKind]int{
	types.Bool: 8, types.Int8: 8, types.Uint8: 8,
	types.Int16: 16, types.Uint16: 16,
	types.Int32: 32, types.Uint32: 32, types.Float32: 32,
	types.Int64: 64, types.Uint64: 64, types.Float64: 64, types.Int: 64, types.Uint: 64,
}

func (v *value) goRead(b *bytes.Buffer) {
	fmt.Fprintf(b, "func (r *input) read%d() %s {\n", v.id, v.goName)
	switch {
	case v.object:
		fmt.Fprintf(b, "return lookup[%s](binary.LittleEndian.Uint64(r.take(8)))\n", v.goName)
	case v.callback:
		fmt.Fprintf(b, "c:=lookup[*callback](binary.LittleEndian.Uint64(r.take(8)));if c==nil{return nil};return proxy%d{c}\n", v.id)
	case v.byteSlice:
		fmt.Fprintf(b, "return append(%s{},r.take(r.count())...)\n", v.goName)
	case v.element != nil:
		if v.length < 0 {
			fmt.Fprintf(b, "v:=make(%s,r.count())\n", v.goName)
		} else {
			fmt.Fprintf(b, "var v %s\n", v.goName)
		}
		fmt.Fprintf(b, "for i:=range v{v[i]=r.read%d()}\nreturn v\n", v.element.id)
	case v.kind == types.Invalid:
		fmt.Fprintf(b, "var v %s\n", v.goName)
		for _, f := range v.fields {
			fmt.Fprintf(b, "v.%s=r.read%d()\n", f.name, f.typ.id)
		}
		b.WriteString("return v\n")
	case v.kind == types.String:
		fmt.Fprintf(b, "return %s(r.take(r.count()))\n", v.goName)
	case v.kind == types.Bool:
		fmt.Fprintf(b, "return %s(r.take(1)[0]!=0)\n", v.goName)
	default:
		bits := width[v.kind]
		expr := "r.take(1)[0]"
		if bits > 8 {
			expr = fmt.Sprintf("binary.LittleEndian.Uint%d(r.take(%d))", bits, bits/8)
		}
		if v.kind == types.Float32 || v.kind == types.Float64 {
			expr = fmt.Sprintf("math.Float%dfrombits(%s)", bits, expr)
		}
		fmt.Fprintf(b, "return %s(%s)\n", v.goName, expr)
	}
	b.WriteString("}\n")
}

func (v *value) goSize(b *bytes.Buffer) {
	fmt.Fprintf(b, "func size%d(v %s) int {\n", v.id, v.goName)
	switch {
	case v.object:
		b.WriteString("return 8\n")
	case v.kind == types.String:
		b.WriteString("return 8+len(v)\n")
	case v.element != nil:
		prefix := 0
		if v.length < 0 {
			prefix = 8
		}
		if bits := width[v.element.kind]; bits != 0 {
			fmt.Fprintf(b, "return %d+len(v)*%d\n", prefix, bits/8)
		} else {
			fmt.Fprintf(b, "n:=%d\nfor i:=range v {n+=size%d(v[i])}\nreturn n\n", prefix, v.element.id)
		}
	case v.kind == types.Invalid:
		b.WriteString("return 0")
		for _, f := range v.fields {
			fmt.Fprintf(b, "+size%d(v.%s)", f.typ.id, f.name)
		}
		b.WriteString("\n")
	default:
		fmt.Fprintf(b, "return %d\n", width[v.kind]/8)
	}
	b.WriteString("}\n")
}

func (v *value) goWrite(b *bytes.Buffer) {
	fmt.Fprintf(b, "func write%d(b []byte,v %s) []byte {\n", v.id, v.goName)
	switch {
	case v.object:
		b.WriteString("var id uint64\nif v!=nil{id=retain(v)}\nreturn binary.LittleEndian.AppendUint64(b,id)\n")
	case v.byteSlice || v.kind == types.String:
		b.WriteString("return append(count(b,len(v)),v...)\n")
	case v.element != nil:
		if v.length < 0 {
			b.WriteString("b=count(b,len(v))\n")
		}
		fmt.Fprintf(b, "for i:=range v {b=write%d(b,v[i])}\nreturn b\n", v.element.id)
	case v.kind == types.Invalid:
		for _, f := range v.fields {
			fmt.Fprintf(b, "b=write%d(b,v.%s)\n", f.typ.id, f.name)
		}
		b.WriteString("return b\n")
	case v.kind == types.Bool:
		b.WriteString("if v{return append(b,1)}\nreturn append(b,0)\n")
	case width[v.kind] == 8:
		b.WriteString("return append(b,byte(v))\n")
	case v.kind == types.Float32 || v.kind == types.Float64:
		fmt.Fprintf(b, "return binary.LittleEndian.AppendUint%[1]d(b,math.Float%[1]dbits(float%[1]d(v)))\n", width[v.kind])
	default:
		fmt.Fprintf(b, "return binary.LittleEndian.AppendUint%[1]d(b,uint%[1]d(v))\n", width[v.kind])
	}
	b.WriteString("}\n")
}
