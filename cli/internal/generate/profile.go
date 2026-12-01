package generate

import (
	"regexp"
	"strings"
)

// profile is the part of providerProfile in src/providers.ts that generate reads.
type profile struct {
	functionType string
	runtime      string
	memoryMB     int
	timeoutS     int
	reservedEnv  *regexp.Regexp
	blobType     string
	blobActions  map[string][]string
	certType     string
	cdnType      string
}

var (
	awsReserved = regexp.MustCompile(`^(AWS_|CLOUDGEAR_|LAMBDA_|NODE_OPTIONS$|_)`)
	gcpReserved = regexp.MustCompile(`^(CLOUDGEAR_|FUNCTION_|K_|GOOGLE_|GCP_|NODE_OPTIONS$|_)`)
)

var profiles = map[string]*profile{
	"aws": {
		functionType: "@aws.Lambda",
		runtime:      "nodejs22.x",
		memoryMB:     256,
		timeoutS:     10,
		reservedEnv:  awsReserved,
		blobType:     "@aws.S3",
		blobActions: map[string][]string{
			"read":   {"s3:GetObject", "s3:ListBucket"},
			"write":  {"s3:PutObject"},
			"delete": {"s3:DeleteObject"},
			"list":   {"s3:ListBucket"},
		},
		certType: "@aws.Certificate",
		cdnType:  "@aws.CloudFront",
	},
	"gcp": {
		functionType: "@gcp.CloudFunction",
		runtime:      "nodejs22",
		memoryMB:     256,
		timeoutS:     60,
		reservedEnv:  gcpReserved,
		blobType:     "@gcp.GCS",
		blobActions: map[string][]string{
			"read":   {"storage.objects.get"},
			"write":  {"storage.objects.create"},
			"delete": {"storage.objects.delete"},
			"list":   {"storage.objects.list"},
		},
		certType: "@gcp.Certificate",
		cdnType:  "@gcp.CloudCdn",
	},
}

var (
	gcpIDChars  = regexp.MustCompile(`[^a-z0-9]+`)
	gcpIDDashes = regexp.MustCompile(`-{2,}`)
)

// gcpFunctionID is gcpFunctionIdFor in src/names.ts.
func gcpFunctionID(project, name string) string {
	id := strings.ToLower(strings.ReplaceAll(project+"-"+name, "İ", "i̇"))
	id = strings.Trim(gcpIDChars.ReplaceAllString(id, "-"), "-")
	if id == "" || id[0] < 'a' || id[0] > 'z' {
		id = "f-" + id
	}
	return strings.TrimRight(gcpIDDashes.ReplaceAllString(fitName(id, 63), "-"), "-")
}

func functionPhysicalName(provider, project, name string) string {
	if provider == "gcp" {
		return gcpFunctionID(project, name)
	}
	return fitName(project+"-"+sanitizeName(name), 64)
}
