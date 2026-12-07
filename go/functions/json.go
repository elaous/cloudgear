package functions

import (
	"bytes"
	"encoding/json"
)

// marshal is json.Marshal without the HTML escaping, as JSON.stringify writes it.
func marshal(v any) ([]byte, error) {
	var out bytes.Buffer
	encoder := json.NewEncoder(&out)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(v); err != nil {
		return nil, err
	}
	return bytes.TrimRight(out.Bytes(), "\n"), nil
}
