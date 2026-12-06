package gcp

import "encoding/json"

func jsonUnmarshal(data []byte, into any) error { return json.Unmarshal(data, into) }
