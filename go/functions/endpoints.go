package functions

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
)

// DefaultEndpointsFile is where cloudgear apply writes deployed function URLs.
const DefaultEndpointsFile = ".cloudgear/endpoints.json"

// Endpoints are the deployed URLs of a project's routes, keyed by "<METHOD> <path>".
type Endpoints struct {
	Routes map[string]string
	Auth   string
	API    *EndpointsAPI
}

// EndpointsAPI is the custom domain fronting the routes.
type EndpointsAPI struct {
	Domain string
	URL    string
	Via    string
}

type endpointsFile struct {
	Provider string            `json:"provider"`
	Routes   map[string]string `json:"routes"`
	Auth     string            `json:"auth"`
	API      *struct {
		Domain string `json:"domain"`
		URL    string `json:"url"`
		Via    string `json:"via"`
	} `json:"api"`
}

// LoadEndpoints reads CLOUDGEAR_ENDPOINTS (routes as JSON), else the given file, CLOUDGEAR_ENDPOINTS_FILE
// or the nearest DefaultEndpointsFile; it returns nil when nothing is deployed.
func LoadEndpoints(provider, file string) (*Endpoints, error) {
	if raw := os.Getenv("CLOUDGEAR_ENDPOINTS"); raw != "" {
		var routes map[string]string
		if err := json.Unmarshal([]byte(raw), &routes); err != nil {
			return nil, fmt.Errorf("CLOUDGEAR_ENDPOINTS: %w", err)
		}
		if len(routes) == 0 {
			return nil, nil
		}
		return &Endpoints{Routes: routes}, nil
	}
	if file == "" {
		file = os.Getenv("CLOUDGEAR_ENDPOINTS_FILE")
	}
	if file == "" {
		cwd, err := os.Getwd()
		if err != nil {
			return nil, err
		}
		file = findUp(cwd, DefaultEndpointsFile)
	}
	if file == "" {
		return nil, nil
	}
	data, err := os.ReadFile(file)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var parsed endpointsFile
	if err := json.Unmarshal(data, &parsed); err != nil {
		return nil, fmt.Errorf("%s: %w", file, err)
	}
	if parsed.Provider != provider {
		return nil, fmt.Errorf("%s was deployed for provider %q, router uses %q", file, parsed.Provider, provider)
	}
	if len(parsed.Routes) == 0 {
		return nil, nil
	}
	endpoints := &Endpoints{Routes: parsed.Routes, Auth: parsed.Auth}
	if parsed.API != nil && parsed.API.Domain != "" {
		endpoints.API = &EndpointsAPI{Domain: parsed.API.Domain, URL: parsed.API.URL, Via: parsed.API.Via}
	}
	return endpoints, nil
}

// findUp stops at the nearest project root (package.json or go.mod); parent endpoints are not used.
func findUp(dir, relative string) string {
	for current := dir; ; current = filepath.Dir(current) {
		candidate := filepath.Join(current, relative)
		if _, err := os.Stat(candidate); err == nil {
			return candidate
		}
		for _, marker := range []string{"package.json", "go.mod", "pyproject.toml"} {
			if _, err := os.Stat(filepath.Join(current, marker)); err == nil {
				return ""
			}
		}
		if filepath.Dir(current) == current {
			return ""
		}
	}
}
