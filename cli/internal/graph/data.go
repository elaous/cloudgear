package graph

import (
	"bytes"
	"encoding/json"
	"fmt"
	"regexp"
)

// DataVersion changes when cloudgear.graph.json changes shape.
const DataVersion = 1

// Data is the content of cloudgear.graph.json.
type Data struct {
	Version   int            `json:"version"`
	Functions []FunctionData `json:"functions"`
}

type FunctionData struct {
	Name  string `json:"name"`
	Calls []Call `json:"calls"`
	// Uncounted names accesses that no call count covers, as "kind resource".
	Uncounted []string `json:"uncounted,omitempty"`
}

// Call counts the sites of one operation on one resource; InLoop of them repeat.
type Call struct {
	Kind      string   `json:"kind"`
	Resource  string   `json:"resource"`
	Operation string   `json:"operation"`
	Count     int      `json:"count"`
	InLoop    int      `json:"inLoop,omitempty"`
	LoopSites []string `json:"loopSites,omitempty"`
}

var reference = regexp.MustCompile(`\$\{([A-Za-z_][A-Za-z0-9_]*)\}`)

// Expand fills the ${NAME} references the config loader also fills.
func (d Data) Expand(lookup func(string) (string, bool)) {
	expand := func(s string) string {
		return reference.ReplaceAllStringFunc(s, func(m string) string {
			if value, ok := lookup(m[2 : len(m)-1]); ok && value != "" {
				return value
			}
			return m
		})
	}
	for _, f := range d.Functions {
		for i := range f.Calls {
			f.Calls[i].Resource = expand(f.Calls[i].Resource)
		}
		for i := range f.Uncounted {
			f.Uncounted[i] = expand(f.Uncounted[i])
		}
	}
}

func EncodeData(d Data) ([]byte, error) {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(d); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}

func DecodeData(data []byte) (Data, error) {
	var d Data
	if err := json.Unmarshal(data, &d); err != nil {
		return Data{}, err
	}
	if d.Version != DataVersion {
		return Data{}, fmt.Errorf("version %d is not %d", d.Version, DataVersion)
	}
	return d, nil
}
