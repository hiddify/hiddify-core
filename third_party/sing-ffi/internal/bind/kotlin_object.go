package bind

import (
	"bytes"
	"fmt"
	"strings"

	"github.com/sagernet/sing/common"
)

const kotlinObjectHandle = `
internal class _Handle(private val id: Long) : AutoCloseable {
    private var references = 1
    private var closed = false

    @Synchronized fun acquire(): Long {
        check(!closed) { "Go object is closed" }
        references++
        return id
    }

    fun retain(): Long {
        val handle = acquire()
        return try {
            Native.retainObject(handle)
        } finally {
            release()
        }
    }

    @Synchronized fun release() {
        if (--references == 0) Native.releaseObject(id)
    }

    @Synchronized override fun close() {
        if (!closed) {
            closed = true
            release()
        }
    }

    protected fun finalize() = close()
}
`

func (m *module) kotlinResources(b *bytes.Buffer) {
	if m.hasObjects() {
		b.WriteString(`
    private var objects: MutableList<_Handle>? = null

    fun objectHandle(value: _Handle?) {
        val id = value?.acquire() ?: 0L
        if (value != null) {
            val refs = objects ?: ArrayList<_Handle>(1).also { objects = it }
            refs.add(value)
        }
        reserve(8).putLong(id)
    }
`)
	}
	if m.hasCallbacks() {
		b.WriteString(`
    private var callbacks: MutableList<Long>? = null

    private fun callback(value: _Callback) {
        val refs = callbacks ?: ArrayList<Long>(1).also { callbacks = it }
        val token = Native.createCallback(value)
        refs.add(token)
        reserve(8).putLong(token)
    }

    fun success() { reserve(1).put(0) }
`)
	}
	b.WriteString("\n    override fun close() {\n")
	if m.hasObjects() {
		b.WriteString("        objects?.forEach { it.release() }\n")
	}
	if m.hasCallbacks() {
		b.WriteString("        callbacks?.forEach { Native.releaseCallback(it) }\n")
	}
	b.WriteString("    }\n")
}

func (f function) kotlinMemberName(closeable bool) string {
	name := kotlinName(f.name)
	if len(f.params) == 0 || name == "wait" {
		switch name {
		case "close":
			if closeable {
				return "go" + f.name
			}
		case "hashCode", "toString", "getClass", "notify", "notifyAll", "wait", "finalize", "clone":
			return "go" + f.name
		}
	}
	return name
}

func (m *module) kotlinObject(b *bytes.Buffer, v *value, jvm bool) {
	fmt.Fprintf(b, `
class %s internal constructor(handle: Long) : AutoCloseable {
    @get:JvmSynthetic internal val _handle = _Handle(handle)
    override fun close() = _handle.close()
`, v.name)
	for i, f := range m.functions {
		if f.receiver != v {
			continue
		}
		if f.property != "" {
			if f.result != nil {
				name := kotlinName(f.property)
				b.WriteString("\n")
				if name == "`class`" {
					b.WriteString("    @get:JvmName(\"getGoClass\")\n")
				} else if len(name) > 2 && strings.HasPrefix(name, "is") && name[2] >= 'A' && name[2] <= 'Z' {
					fmt.Fprintf(b, "    @get:JvmName(%q) @set:JvmName(%q)\n", "get"+f.property, "set"+f.property)
				}
				fmt.Fprintf(b, "    var %s: %s\n", name, f.result.kotlinType())
				fmt.Fprintf(b, "        get() = ByteBuffer.wrap(_handle.field(%d)).order(ByteOrder.LITTLE_ENDIAN).read%d()\n", i, f.result.id)
			} else {
				fmt.Fprintf(b, "        set(value) { _handle.field(%d) { it.write%d(value) } }\n", i, f.params[0].typ.id)
			}
			continue
		}
		var method bytes.Buffer
		f.kotlinFunction(&method, i, jvm)
		for line := range strings.Lines(method.String()) {
			if line != "\n" {
				b.WriteString("    ")
			}
			b.WriteString(line)
		}
	}
	b.WriteString("}\n")
}

func (v *value) kotlinCallback(b *bytes.Buffer) {
	b.WriteString("\n")
	if len(v.methods) == 1 {
		b.WriteString("fun ")
	}
	fmt.Fprintf(b, "interface %s {\n", v.name)
	for _, f := range v.methods {
		signature, _ := f.kotlinSignature()
		if f.hasError {
			b.WriteString("    @Throws(Exception::class)\n")
		}
		if f.async {
			b.WriteString("    suspend ")
		} else {
			b.WriteString("    ")
		}
		fmt.Fprintf(b, "fun %s(%s)", f.kotlinMemberName(false), signature)
		if f.result != nil {
			fmt.Fprintf(b, ": %s", f.result.kotlinType())
			if f.result.callback {
				b.WriteString("?")
			}
		}
		b.WriteString("\n")
	}
	fmt.Fprintf(b, `}

private fun _dispatch%d(target: %s): _Callback = _callback { method, input ->
    when (method) {
`, v.id, v.name)
	for i, f := range v.methods {
		fmt.Fprintf(b, "        %d -> {\n", i)
		if f.async {
			b.WriteString("            val id = input.long\n")
			args := make([]string, len(f.params))
			for j, p := range f.params {
				name := fmt.Sprintf("arg%d", j)
				fmt.Fprintf(b, "            val %s = input.read%d()\n", name, p.typ.id)
				args[j] = name
			}
			call := "target." + f.kotlinMemberName(false) + "(" + strings.Join(args, ", ") + ")"
			b.WriteString("            Native.startCallback(id) {\n")
			switch {
			case f.result == nil:
				fmt.Fprintf(b, "                %s\n                Native.completeCallback(id, null, 0)\n", call)
			case f.result.object || f.result.callback:
				transfer, release := "value?._handle?.retain()", "releaseObject"
				if f.result.callback {
					transfer = fmt.Sprintf("value?.let { Native.createCallback(_dispatch%d(it)) }", f.result.id)
					release = "releaseCallback"
				}
				fmt.Fprintf(b, `                val value = %s
                val handle = %s ?: 0L
                var accepted = false
                try {
                    val output = ByteBuffer.allocate(8).order(ByteOrder.LITTLE_ENDIAN).putLong(handle).array()
                    accepted = Native.completeCallback(id, output, 0)
                } finally {
                    if (!accepted && handle != 0L) Native.%s(handle)
                }
`, call, transfer, release)
			default:
				fmt.Fprintf(b, `                val value = %s
                val output = _Input()
                output.write%d(value)
                Native.completeCallback(id, output.bytes(), 0)
`, call, f.result.id)
			}
			b.WriteString("            }\n            byteArrayOf(0)\n        }\n")
			continue
		}
		args := common.Map(f.params, func(p field) string { return fmt.Sprintf("input.read%d()", p.typ.id) })
		call := "target." + f.kotlinMemberName(false) + "(" + strings.Join(args, ", ") + ")"
		switch {
		case f.result == nil:
			fmt.Fprintf(b, "            %s\n            byteArrayOf(0)\n", call)
		case f.result.object || f.result.callback:
			token := "value?._handle?.retain()"
			if f.result.callback {
				token = fmt.Sprintf("value?.let { Native.createCallback(_dispatch%d(it)) }", f.result.id)
			}
			fmt.Fprintf(b, `            val value = %s
            val output = ByteBuffer.allocate(9).order(ByteOrder.LITTLE_ENDIAN)
            output.putLong(1, %s ?: 0L).array()
`, call, token)
		default:
			fmt.Fprintf(b, `            val value = %s
            val output = _Input()
            output.success()
            output.write%d(value)
            output.bytes()
`, call, f.result.id)
		}
		b.WriteString("        }\n")
	}
	b.WriteString(`        else -> error("Unknown callback method")
    }
}
`)
}
