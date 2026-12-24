package providers

import "regexp"

// GCPSourceRuntimes are the Cloud Functions runtimes a user-built source zip may declare.
var GCPSourceRuntimes = map[string]bool{
	"go126": true, "go127": true,
	"python311": true, "python312": true, "python313": true, "python314": true, "python315": true,
}

// GCPEntryPoint is the identifier a source zip registers as its function entry point.
var GCPEntryPoint = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]{0,127}$`)

// DefaultGCPEntryPoint is the entry point of a source zip that names none.
const DefaultGCPEntryPoint = "handler"

// APIGatewayRegions are the regions Google Cloud API Gateway runs gateways in.
var APIGatewayRegions = []string{
	"asia-northeast1", "australia-southeast1", "europe-west1", "europe-west2",
	"us-central1", "us-east1", "us-east4", "us-west2", "us-west3", "us-west4",
}
