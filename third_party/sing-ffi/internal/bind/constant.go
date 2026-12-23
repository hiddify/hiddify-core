package bind

import (
	"fmt"
	"go/constant"
	"go/types"
	"math"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	E "github.com/sagernet/sing/common/exceptions"
)

type namedConstant struct {
	name string
	kind types.BasicKind
	text string
}

func bindConstant(obj *types.Const) (namedConstant, error) {
	kind := types.Default(obj.Type()).Underlying().(*types.Basic).Kind()
	c := namedConstant{name: obj.Name(), kind: kind}
	v := obj.Val()
	switch kind {
	case types.String:
		c.text = constant.StringVal(v)
		if !utf8.ValidString(c.text) {
			return c, E.New("string constant is not valid UTF-8")
		}
	case types.Float32, types.Float64:
		f, _ := constant.Float64Val(v)
		if kind == types.Float32 {
			single, _ := constant.Float32Val(v)
			f = float64(single)
		}
		if math.IsInf(f, 0) || f == 0 && constant.Sign(v) != 0 {
			return c, E.New("floating-point constant out of range")
		}
		c.text = strconv.FormatFloat(f, 'g', -1, width[kind])
		if !strings.ContainsAny(c.text, ".e") {
			c.text += ".0"
		}
	default:
		if width[kind] == 0 {
			return c, E.New("unsupported constant type ", obj.Type())
		}
		if kind == types.Int {
			if _, ok := constant.Int64Val(v); !ok {
				if _, ok := constant.Uint64Val(v); !ok {
					return c, E.New("integer constant out of range")
				}
				c.kind = types.Uint64
			}
		}
		c.text = v.ExactString()
	}
	return c, nil
}

func (c namedConstant) literal(target string) string {
	switch c.kind {
	case types.String:
		var b strings.Builder
		b.WriteByte('"')
		for _, r := range c.text {
			switch {
			case r == '"' || r == '\\' || r == '$' && target == "kotlin":
				b.WriteByte('\\')
				b.WriteRune(r)
			case unicode.IsControl(r) || r == '\u2028' || r == '\u2029':
				if target == "swift" {
					fmt.Fprintf(&b, "\\u{%x}", r)
				} else {
					fmt.Fprintf(&b, "\\u%04x", r)
				}
			default:
				b.WriteRune(r)
			}
		}
		b.WriteByte('"')
		return b.String()
	case types.Float32:
		if target != "swift" {
			return c.text + "f"
		}
	case types.Uint, types.Uint8, types.Uint16, types.Uint32, types.Uint64:
		if target == "kotlin" {
			return c.text + "u"
		}
	case types.Int, types.Int64:
		if target == "kotlin" && c.text == "-9223372036854775808" {
			return "Long.MIN_VALUE"
		}
	}
	return c.text
}
