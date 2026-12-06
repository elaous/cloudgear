// Package attached keeps the origins found on imported distributions in the config, so later plans keep them.
package attached

import (
	"fmt"
	"os"
	"strings"

	"github.com/elaous/cloudgear/cli/internal/config"
	"github.com/elaous/cloudgear/cli/internal/jsonx"
	"github.com/elaous/cloudgear/cli/internal/prototxt"
	"github.com/elaous/cloudgear/cli/internal/state"
)

// Result says what was written into the config.
type Result struct {
	Written []string
	// Problems are origins that could not be written into the config; apply would drop them.
	Problems []string
}

type behavior struct {
	pathPattern, behavior string
	position              jsonx.Number
}

type origin struct {
	id, origin string
	behavior   []behavior
}

func originsOf(spec jsonx.Object) []origin {
	var out []origin
	list, _ := spec.MustGet("attached").(jsonx.Array)
	for _, item := range list {
		o, ok := item.(jsonx.Object)
		if !ok {
			continue
		}
		text := func(owner jsonx.Object, key string) string {
			s, _ := owner.MustGet(key).(jsonx.String)
			return string(s)
		}
		parsed := origin{id: text(o, "id"), origin: text(o, "origin")}
		behaviors, _ := o.MustGet("behavior").(jsonx.Array)
		for _, b := range behaviors {
			bo, ok := b.(jsonx.Object)
			if !ok {
				continue
			}
			position, ok := bo.MustGet("position").(jsonx.Number)
			if !ok {
				position = "0"
			}
			parsed.behavior = append(parsed.behavior, behavior{text(bo, "path_pattern"), text(bo, "behavior"), position})
		}
		out = append(out, parsed)
	}
	return out
}

func block(items []origin) []string {
	var message prototxt.Message
	for _, item := range items {
		fields := prototxt.Message{{Name: "id", Value: prototxt.String(item.id)}, {Name: "origin", Value: prototxt.String(item.origin)}}
		for _, b := range item.behavior {
			fields = append(fields, prototxt.Field{Name: "behavior", Value: prototxt.Message{
				{Name: "path_pattern", Value: prototxt.String(b.pathPattern)},
				{Name: "behavior", Value: prototxt.String(b.behavior)},
				{Name: "position", Value: prototxt.Number(jsonx.FormatNumber(string(b.position)))},
			}})
		}
		message = append(message, prototxt.Field{Name: "attached", Value: fields})
	}
	lines := strings.Split(strings.TrimRight(prototxt.Encode(message, nil), " \t\r\n"), "\n")
	for i := range lines {
		lines[i] = "  " + lines[i]
	}
	return lines
}

// insert adds the attached blocks at the end of the cdn or api block of the domain.
func insert(lines []string, kind, domain string, items []origin) ([]string, bool) {
	wanted := "  domain: " + prototxt.Quote(domain)
	for start := 0; start < len(lines); start++ {
		if lines[start] != kind+" {" {
			continue
		}
		end := start + 1
		for end < len(lines) && lines[end] != "}" {
			end++
		}
		found := false
		for _, line := range lines[start:end] {
			found = found || line == wanted
		}
		if !found {
			continue
		}
		out := append([]string{}, lines[:end]...)
		out = append(out, block(items)...)
		return append(out, lines[end:]...), true
	}
	return lines, false
}

// Sync writes the attached origins of imported distributions into the config file.
func Sync(configPath string, st *state.State) (Result, error) {
	var result Result
	raw, err := os.ReadFile(configPath)
	if err != nil {
		return result, err
	}
	text := string(raw)
	cfg, err := config.Decode(text)
	if err != nil {
		result.Problems = append(result.Problems, fmt.Sprintf("%s could not be read to add the attached origins (%s)", configPath, err.Error()))
		return result, nil
	}
	lines := strings.Split(text, "\n")
	for _, entry := range st.Entries {
		if entry.Type != "@aws.CloudFront" {
			continue
		}
		items := originsOf(entry.Spec)
		if len(items) == 0 {
			continue
		}
		var owned []config.AttachedOrigin
		kind := ""
		for _, c := range cfg.CDN {
			if c.Domain == entry.Name {
				owned, kind = c.Attached, "cdn"
				break
			}
		}
		if kind == "" && cfg.API != nil && cfg.API.Via == "cloudfront" && cfg.API.Domain == entry.Name {
			owned, kind = cfg.API.Attached, "api"
		}
		if kind == "" {
			continue
		}
		ids := make([]string, len(items))
		for i, item := range items {
			ids[i] = item.id
		}
		if len(owned) > 0 {
			have := map[string]bool{}
			for _, a := range owned {
				have[a.ID] = true
			}
			var dropped []string
			for _, id := range ids {
				if !have[id] {
					dropped = append(dropped, id)
				}
			}
			if len(dropped) > 0 {
				result.Problems = append(result.Problems, fmt.Sprintf("%s: the config already lists attached origins, so %s will be removed by apply; add them to the config to keep them", entry.Name, strings.Join(dropped, ", ")))
			}
			continue
		}
		var inserted bool
		if lines, inserted = insert(lines, kind, entry.Name, items); inserted {
			result.Written = append(result.Written, fmt.Sprintf("%s: kept %d attached origin(s) in %s", entry.Name, len(items), configPath))
		} else {
			result.Problems = append(result.Problems, fmt.Sprintf("%s: the attached origin(s) %s could not be added to %s, whose %s block is not in the generated layout; run `cloudgear generate` and import again, or apply will remove them", entry.Name, strings.Join(ids, ", "), configPath, kind))
		}
	}
	if len(result.Written) == 0 {
		return result, nil
	}
	mode := os.FileMode(0o644)
	if info, err := os.Stat(configPath); err == nil {
		mode = info.Mode().Perm()
	}
	return result, os.WriteFile(configPath, []byte(strings.Join(lines, "\n")), mode)
}
