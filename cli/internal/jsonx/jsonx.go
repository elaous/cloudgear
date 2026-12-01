// Package jsonx is JSON with object key order kept, written the way JSON.stringify(value, null, 2) does.
package jsonx

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"math/big"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode/utf16"

	"github.com/elaous/cloudgear/cli/internal/prototxt"
)

type Value interface{ isValue() }

type Null struct{}
type Bool bool

// Number keeps its source text.
type Number string
type String string
type Array []Value
type Member struct {
	Key   string
	Value Value
}

// Object keeps JavaScript's key order: integer-like keys ascending first, then insertion order.
type Object []Member

func (Null) isValue()   {}
func (Bool) isValue()   {}
func (Number) isValue() {}
func (String) isValue() {}
func (Array) isValue()  {}
func (Object) isValue() {}

func (o Object) Get(key string) (Value, bool) {
	for _, m := range o {
		if m.Key == key {
			return m.Value, true
		}
	}
	return nil, false
}

// MustGet is Get that returns nil for a missing key.
func (o Object) MustGet(key string) Value {
	v, _ := o.Get(key)
	return v
}

// Set replaces the value of key in place, or appends it.
func (o Object) Set(key string, v Value) Object {
	for i := range o {
		if o[i].Key == key {
			o[i].Value = v
			return o
		}
	}
	return jsOrder(append(o, Member{key, v}))
}

// Parse reads one JSON document. Duplicate keys keep the first position and the last value.
func Parse(text string) (Value, error) {
	dec := json.NewDecoder(strings.NewReader(text))
	dec.UseNumber()
	v, err := read(dec)
	if err != nil {
		return nil, err
	}
	if _, err := dec.Token(); err != io.EOF {
		return nil, fmt.Errorf("unexpected data after the JSON document")
	}
	return v, nil
}

func read(dec *json.Decoder) (Value, error) {
	tok, err := dec.Token()
	if err != nil {
		return nil, err
	}
	switch t := tok.(type) {
	case nil:
		return Null{}, nil
	case bool:
		return Bool(t), nil
	case json.Number:
		return Number(FormatNumber(string(t))), nil
	case string:
		return String(t), nil
	case json.Delim:
		if t == '[' {
			arr := Array{}
			for dec.More() {
				v, err := read(dec)
				if err != nil {
					return nil, err
				}
				arr = append(arr, v)
			}
			_, err := dec.Token()
			return arr, err
		}
		obj := Object{}
		for dec.More() {
			k, err := dec.Token()
			if err != nil {
				return nil, err
			}
			v, err := read(dec)
			if err != nil {
				return nil, err
			}
			obj = obj.Set(k.(string), v)
		}
		if _, err := dec.Token(); err != nil {
			return nil, err
		}
		return jsOrder(obj), nil
	}
	return nil, fmt.Errorf("unexpected token %v", tok)
}

func arrayIndex(key string) (uint64, bool) {
	n, err := strconv.ParseUint(key, 10, 32)
	if err != nil || n == 1<<32-1 || strconv.FormatUint(n, 10) != key {
		return 0, false
	}
	return n, true
}

// JsOrder sorts integer-like keys first, ascending, as JavaScript objects enumerate.
func jsOrder(o Object) Object {
	var ints, rest Object
	for _, m := range o {
		if _, ok := arrayIndex(m.Key); ok {
			ints = append(ints, m)
		} else {
			rest = append(rest, m)
		}
	}
	if len(ints) == 0 {
		return o
	}
	sort.SliceStable(ints, func(i, j int) bool {
		a, _ := arrayIndex(ints[i].Key)
		b, _ := arrayIndex(ints[j].Key)
		return a < b
	})
	return append(ints, rest...)
}

// Marshal renders v like JSON.stringify(v, null, 2), without a trailing newline.
func Marshal(v Value) string {
	var b bytes.Buffer
	write(&b, v, 0)
	return b.String()
}

func write(b *bytes.Buffer, v Value, depth int) {
	pad := strings.Repeat("  ", depth+1)
	end := strings.Repeat("  ", depth)
	switch x := v.(type) {
	case Null:
		b.WriteString("null")
	case Bool:
		b.WriteString(strconv.FormatBool(bool(x)))
	case Number:
		b.WriteString(FormatNumber(string(x)))
	case String:
		b.WriteString(prototxt.Quote(string(x)))
	case Array:
		if len(x) == 0 {
			b.WriteString("[]")
			return
		}
		b.WriteString("[\n")
		for i, e := range x {
			b.WriteString(pad)
			write(b, e, depth+1)
			if i < len(x)-1 {
				b.WriteByte(',')
			}
			b.WriteByte('\n')
		}
		b.WriteString(end + "]")
	case Object:
		if len(x) == 0 {
			b.WriteString("{}")
			return
		}
		b.WriteString("{\n")
		for i, m := range x {
			b.WriteString(pad + prototxt.Quote(m.Key) + ": ")
			write(b, m.Value, depth+1)
			if i < len(x)-1 {
				b.WriteByte(',')
			}
			b.WriteByte('\n')
		}
		b.WriteString(end + "}")
	}
}

// FormatNumber renders a decimal literal the way JavaScript's String(Number(text)) does.
func FormatNumber(text string) string {
	f, err := strconv.ParseFloat(text, 64)
	if err != nil && !math.IsInf(f, 0) {
		return text
	}
	return FormatFloat(f)
}

var decimalLiteral = regexp.MustCompile(`^([0-9]+\.?[0-9]*|\.[0-9]+)([eE][+-]?[0-9]+)?$`)

// NumberLiteral is String(Number(literal)) for a JavaScript numeric literal: decimals (with a leading or trailing
// point, an exponent or digit separators) and 0x, 0o and 0b integers. BigInt literals are not ok; legacy octal such as 017 is octal and 08 is decimal.
func NumberLiteral(literal string) (string, bool) {
	text := strings.ReplaceAll(literal, "_", "")
	if text == "" {
		return "", false
	}
	if len(text) > 2 && text[0] == '0' {
		base := 0
		switch text[1] {
		case 'x', 'X':
			base = 16
		case 'o', 'O':
			base = 8
		case 'b', 'B':
			base = 2
		}
		if base != 0 {
			n, ok := new(big.Int).SetString(text[2:], base)
			if !ok {
				return "", false
			}
			f, _ := new(big.Float).SetInt(n).Float64()
			return FormatFloat(f), true
		}
	}
	if !decimalLiteral.MatchString(text) {
		return "", false
	}
	if len(text) > 1 && text[0] == '0' && text[1] >= '0' && text[1] <= '9' && strings.Trim(text, "01234567") == "" {
		n, _ := new(big.Int).SetString(text, 8)
		f, _ := new(big.Float).SetInt(n).Float64()
		return FormatFloat(f), true
	}
	f, err := strconv.ParseFloat(text, 64)
	if err != nil && !math.IsInf(f, 0) {
		return "", false
	}
	return FormatFloat(f), true
}

// LiteralValue is ts-morph's NumericLiteral.getLiteralValue: parseFloat of the normalized text when it has a point,
// else parseInt of it (so 3e21, written "3e+21", is 3).
func LiteralValue(literal string) (float64, bool) {
	printed, ok := NumberLiteral(literal)
	if !ok {
		return 0, false
	}
	if strings.Contains(printed, ".") {
		f, err := strconv.ParseFloat(printed, 64)
		return f, err == nil
	}
	end := 0
	for end < len(printed) && printed[end] >= '0' && printed[end] <= '9' {
		end++
	}
	if end == 0 {
		return 0, false
	}
	f, err := strconv.ParseFloat(printed[:end], 64)
	return f, err == nil
}

// FormatFloat is String(f) in JavaScript.
func FormatFloat(f float64) string {
	switch {
	case math.IsNaN(f):
		return "NaN"
	case math.IsInf(f, 1):
		return "Infinity"
	case math.IsInf(f, -1):
		return "-Infinity"
	case f == 0:
		return "0"
	}
	sign := ""
	if f < 0 {
		sign, f = "-", -f
	}
	e := strconv.FormatFloat(f, 'e', -1, 64)
	mant, expText, _ := strings.Cut(e, "e")
	digits := strings.Replace(mant, ".", "", 1)
	n, _ := strconv.Atoi(expText)
	n++ // value = 0.digits * 10^n
	k := len(digits)
	switch {
	case k <= n && n <= 21:
		return sign + digits + strings.Repeat("0", n-k)
	case 0 < n && n <= 21:
		return sign + digits[:n] + "." + digits[n:]
	case -6 < n && n <= 0:
		return sign + "0." + strings.Repeat("0", -n) + digits
	}
	exp := n - 1
	expSign := "+"
	if exp < 0 {
		expSign, exp = "-", -exp
	}
	if k == 1 {
		return sign + digits + "e" + expSign + strconv.Itoa(exp)
	}
	return sign + digits[:1] + "." + digits[1:] + "e" + expSign + strconv.Itoa(exp)
}

// MarshalCompact renders v like JSON.stringify(v).
func MarshalCompact(v Value) string {
	switch x := v.(type) {
	case Object:
		parts := make([]string, len(x))
		for i, m := range x {
			parts[i] = prototxt.Quote(m.Key) + ":" + MarshalCompact(m.Value)
		}
		return "{" + strings.Join(parts, ",") + "}"
	case Array:
		parts := make([]string, len(x))
		for i, e := range x {
			parts[i] = MarshalCompact(e)
		}
		return "[" + strings.Join(parts, ",") + "]"
	}
	return Marshal(v)
}

// JSOrder lists integer-like keys first, ascending, as JavaScript enumerates an object's keys.
func JSOrder(o Object) Object { return jsOrder(o) }

// SortKeys sorts every object's keys by UTF-16 code unit, as a policy document's keys are before they are stored.
func SortKeys(v Value) Value {
	switch x := v.(type) {
	case Array:
		out := make(Array, len(x))
		for i, item := range x {
			out[i] = SortKeys(item)
		}
		return out
	case Object:
		sorted := append(Object{}, x...)
		sort.SliceStable(sorted, func(i, j int) bool { return utf16Less(sorted[i].Key, sorted[j].Key) })
		out := make(Object, len(sorted))
		for i, m := range sorted {
			out[i] = Member{Key: m.Key, Value: SortKeys(m.Value)}
		}
		return jsOrder(out)
	}
	return v
}

func utf16Less(a, b string) bool {
	x, y := utf16.Encode([]rune(a)), utf16.Encode([]rune(b))
	for i := 0; i < len(x) && i < len(y); i++ {
		if x[i] != y[i] {
			return x[i] < y[i]
		}
	}
	return len(x) < len(y)
}

var numberText = regexp.MustCompile(`^([0-9]+\.?[0-9]*|\.[0-9]+)([eE][+-]?[0-9]+)?$`)

// ParseNumber is Number(text) in JavaScript for a string: NaN when it is not a number.
func ParseNumber(text string) float64 {
	t := strings.TrimFunc(text, func(r rune) bool {
		switch r {
		case '\t', '\n', '\v', '\f', '\r', ' ', 0xa0, 0x1680, 0x2028, 0x2029, 0x202f, 0x205f, 0x3000, 0xfeff:
			return true
		}
		return r >= 0x2000 && r <= 0x200a
	})
	if t == "" {
		return 0
	}
	sign, rest := 1.0, t
	switch t[0] {
	case '+':
		rest = t[1:]
	case '-':
		sign, rest = -1, t[1:]
	}
	if rest == "Infinity" {
		return sign * math.Inf(1)
	}
	if len(rest) > 2 && rest[0] == '0' && strings.ContainsRune("xXoObB", rune(rest[1])) && rest == t {
		if printed, ok := NumberLiteral(rest); ok && !strings.Contains(rest, "_") {
			f, _ := strconv.ParseFloat(printed, 64)
			return f
		}
		return math.NaN()
	}
	if !numberText.MatchString(rest) {
		return math.NaN()
	}
	f, err := strconv.ParseFloat(rest, 64)
	if err != nil && !math.IsInf(f, 0) {
		return math.NaN()
	}
	return sign * f
}
