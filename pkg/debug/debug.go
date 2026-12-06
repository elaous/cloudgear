// Package debug writes diagnostic lines to stderr while CG_DEBUG is on, with secrets and large payloads left out.
package debug

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"reflect"
	"regexp"
	"sync"
	"time"
	"unicode/utf16"
)

// Sink receives one formatted line.
type Sink func(line string)

var (
	mu     sync.RWMutex
	sink   Sink = writeToStderr
	truthy      = regexp.MustCompile(`(?i)^(1|true|yes|on)$`)
)

func writeToStderr(line string) { fmt.Fprintln(os.Stderr, line) }

// IsDebug reads CG_DEBUG on every call, so setting it after startup takes effect.
func IsDebug() bool { return truthy.MatchString(os.Getenv("CG_DEBUG")) }

// SetSink replaces where lines go; nil restores stderr.
func SetSink(next Sink) {
	mu.Lock()
	defer mu.Unlock()
	if next == nil {
		next = writeToStderr
	}
	sink = next
}

var sensitive = regexp.MustCompile(`(?i)authorization|cookie|token|secret|passw|^pwd$|credential|accesskeyid|api[-_]?key|private[-_]?key|customerkey|signature|session|jwt|bearer|policy|environment|variables|zipfile|^body$|^headers$|^payload$|^input$|^value$|claims|^context$`)

const (
	maxString = 160
	maxItems  = 10
	maxDepth  = 3
)

// Redact drops values that could hold secrets or large payloads. Lengths count UTF-16 units like the TypeScript package.
func Redact(value any) any { return redact(value, "", 0) }

func redact(value any, key string, depth int) any {
	if sensitive.MatchString(key) {
		return "[redacted]"
	}
	switch v := value.(type) {
	case nil, bool, int, int8, int16, int32, int64, uint, uint8, uint16, uint32, uint64, float32, float64, json.Number:
		return v
	case string:
		units := utf16.Encode([]rune(v))
		if len(units) > maxString {
			return fmt.Sprintf("%s…(%d chars)", string(utf16.Decode(units[:maxString])), len(units))
		}
		return v
	case []byte:
		return fmt.Sprintf("[%d bytes]", len(v))
	case time.Time:
		return v.UTC().Format("2006-01-02T15:04:05.000Z")
	}
	rv := reflect.ValueOf(value)
	switch rv.Kind() {
	case reflect.Slice, reflect.Array:
		if depth >= maxDepth {
			return fmt.Sprintf("[%d items]", rv.Len())
		}
		count := min(rv.Len(), maxItems)
		items := make([]any, 0, count+1)
		for i := 0; i < count; i++ {
			items = append(items, redact(rv.Index(i).Interface(), key, depth+1))
		}
		if rv.Len() > maxItems {
			items = append(items, fmt.Sprintf("…%d more", rv.Len()-maxItems))
		}
		return items
	case reflect.Map:
		if depth >= maxDepth {
			return "[object]"
		}
		out := make(map[string]any, rv.Len())
		for _, k := range rv.MapKeys() {
			name := fmt.Sprint(k.Interface())
			out[name] = redact(rv.MapIndex(k).Interface(), name, depth+1)
		}
		return out
	case reflect.Pointer, reflect.Interface:
		if rv.IsNil() {
			return nil
		}
		return redact(rv.Elem().Interface(), key, depth)
	case reflect.Struct:
		if depth >= maxDepth {
			return "[object]"
		}
	}
	return fmt.Sprint(value)
}

// Debug writes "[cg:debug HH:MM:SS.mmm] scope: message {data}" when CG_DEBUG is on.
func Debug(scope, message string, data map[string]any) {
	DebugLazy(scope, message, func() map[string]any { return data })
}

// DebugLazy builds data only when debugging is on.
func DebugLazy(scope, message string, data func() map[string]any) {
	if !IsDebug() {
		return
	}
	detail := ""
	if data != nil {
		if resolved := data(); len(resolved) > 0 {
			detail = " " + encode(redact(resolved, "", 0))
		}
	}
	mu.RLock()
	write := sink
	mu.RUnlock()
	write(fmt.Sprintf("[cg:debug %s] %s: %s%s", time.Now().UTC().Format("15:04:05.000"), scope, message, detail))
}

func encode(value any) string {
	var buf bytes.Buffer
	encoder := json.NewEncoder(&buf)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(value); err != nil {
		return "{}"
	}
	return string(bytes.TrimSuffix(buf.Bytes(), []byte("\n")))
}

// ErrorSummary names an error without quoting a request body that failed to parse.
func ErrorSummary(err error) string {
	if err == nil {
		return "Error: null"
	}
	var syntax *json.SyntaxError
	var typed *json.UnmarshalTypeError
	if errors.As(err, &syntax) || errors.As(err, &typed) {
		return "SyntaxError: invalid input"
	}
	units := utf16.Encode([]rune(err.Error()))
	if len(units) > 300 {
		units = units[:300]
	}
	return "Error: " + string(utf16.Decode(units))
}
