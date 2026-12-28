package graph

import (
	"bytes"
	"encoding/json"
	"fmt"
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
