package site

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"unicode/utf16"
)

// MaxFiles is how many files a site may hold.
const MaxFiles = 10_000

// CacheRule gives the files a glob matches a Cache-Control header; the first matching rule wins.
type CacheRule struct{ Match, Value string }

// Rules select and describe a site's files.
type Rules struct {
	Include, Exclude []string
	CacheControl     []CacheRule
}

// File is one file of a site.
type File struct {
	// Key is the slash-separated path relative to the directory.
	Key          string
	Path         string
	Size         int64
	SHA256       string
	ContentType  string
	CacheControl string
	HasCache     bool
}

var contentTypes = map[string]string{
	"html": "text/html; charset=utf-8", "htm": "text/html; charset=utf-8", "css": "text/css; charset=utf-8",
	"js": "text/javascript; charset=utf-8", "mjs": "text/javascript; charset=utf-8", "json": "application/json; charset=utf-8",
	"map": "application/json; charset=utf-8", "webmanifest": "application/manifest+json; charset=utf-8",
	"txt": "text/plain; charset=utf-8", "md": "text/markdown; charset=utf-8", "xml": "application/xml; charset=utf-8",
	"csv": "text/csv; charset=utf-8", "svg": "image/svg+xml", "png": "image/png", "jpg": "image/jpeg", "jpeg": "image/jpeg",
	"gif": "image/gif", "webp": "image/webp", "avif": "image/avif", "ico": "image/x-icon", "woff": "font/woff",
	"woff2": "font/woff2", "ttf": "font/ttf", "otf": "font/otf", "wasm": "application/wasm", "pdf": "application/pdf",
	"mp4": "video/mp4", "webm": "video/webm", "mp3": "audio/mpeg", "zip": "application/zip",
}

// ContentType is the type a file is served with, by its extension.
func ContentType(key string) string {
	base := key[strings.LastIndex(key, "/")+1:]
	dot := strings.LastIndex(base, ".")
	if dot <= 0 {
		return "application/octet-stream"
	}
	if t, ok := contentTypes[strings.ToLower(base[dot+1:])]; ok {
		return t
	}
	return "application/octet-stream"
}

func matches(patterns []string, key string) bool {
	for _, p := range patterns {
		if Match(p, key) {
			return true
		}
	}
	return false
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

type found struct{ key, file string }

func walk(dir, prefix string, rules Rules, out *[]found) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	sort.SliceStable(entries, func(i, j int) bool { return utf16Less(entries[i].Name(), entries[j].Name()) })
	for _, e := range entries {
		file := filepath.Join(dir, e.Name())
		key := e.Name()
		if prefix != "" {
			key = prefix + "/" + e.Name()
		}
		excluded := matches(rules.Exclude, key) || matches(rules.Exclude, key+"/_")
		switch {
		case e.Type()&os.ModeSymlink != 0:
			if !excluded && (len(rules.Include) == 0 || matches(rules.Include, key)) {
				return fmt.Errorf("%s is a symbolic link; the site directory must hold real files", file)
			}
		case e.IsDir():
			if !matches(rules.Exclude, key+"/_") {
				if err := walk(file, key, rules, out); err != nil {
					return err
				}
			}
		case e.Type().IsRegular():
			if !matches(rules.Exclude, key) && (len(rules.Include) == 0 || matches(rules.Include, key)) {
				*out = append(*out, found{key, file})
				if len(*out) > MaxFiles {
					return fmt.Errorf("the site holds more than %d files; narrow it with include and exclude", MaxFiles)
				}
			}
		}
	}
	return nil
}

// List lists the files a site uploads, in key order, with hashes and headers.
func List(dir string, rules Rules, root string) ([]File, error) {
	base, err := filepath.Abs(root)
	if err != nil {
		return nil, err
	}
	target, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	if target != base && !strings.HasPrefix(target, base+string(filepath.Separator)) {
		return nil, fmt.Errorf("site directory %s is outside %s", dir, root)
	}
	if info, err := os.Stat(target); err != nil || !info.IsDir() {
		return nil, fmt.Errorf("site directory %s does not exist; build the site first", dir)
	}
	realBase, err1 := filepath.EvalSymlinks(base)
	real, err2 := filepath.EvalSymlinks(target)
	if err1 != nil || err2 != nil {
		return nil, fmt.Errorf("site directory %s does not exist; build the site first", dir)
	}
	if real != realBase && !strings.HasPrefix(real, realBase+string(filepath.Separator)) {
		return nil, fmt.Errorf("site directory %s resolves outside %s", dir, root)
	}
	var list []found
	if err := walk(target, "", rules, &list); err != nil {
		return nil, err
	}
	files := make([]File, 0, len(list))
	for _, f := range list {
		bytes, err := os.ReadFile(f.file)
		if err != nil {
			return nil, err
		}
		sum := sha256.Sum256(bytes)
		file := File{Key: f.key, Path: f.file, Size: int64(len(bytes)), SHA256: hex.EncodeToString(sum[:]), ContentType: ContentType(f.key)}
		for _, rule := range rules.CacheControl {
			if Match(rule.Match, f.key) {
				file.CacheControl, file.HasCache = rule.Value, true
				break
			}
		}
		files = append(files, file)
	}
	return files, nil
}

// Hash changes when a file's name, content, type or headers change.
func Hash(files []File) string {
	h := sha256.New()
	for _, f := range files {
		fmt.Fprintf(h, "%s\x00%s\x00%s\x00%s\n", f.Key, f.SHA256, f.ContentType, f.CacheControl)
	}
	return hex.EncodeToString(h.Sum(nil))
}
