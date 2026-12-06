package gcp

import (
	"context"
	"net/http"
	"os/exec"
	"strings"
	"sync"
	"time"

	"golang.org/x/oauth2"
	"golang.org/x/oauth2/google"

	"github.com/elaous/cloudgear/cli/internal/apply"
	"github.com/elaous/cloudgear/cli/internal/config"
	"github.com/elaous/cloudgear/cli/internal/drivers/bundles"
	"github.com/elaous/cloudgear/cli/internal/drivers/dns"
)

const cloudPlatformScope = "https://www.googleapis.com/auth/cloud-platform"

func init() { apply.Register("gcp", factory) }

// Credentials are looked up on the first request.
type credentials struct {
	ctx   context.Context
	once  sync.Once
	creds *google.Credentials
	err   error
}

func (c *credentials) find() (*google.Credentials, error) {
	c.once.Do(func() { c.creds, c.err = google.FindDefaultCredentials(c.ctx, cloudPlatformScope) })
	return c.creds, c.err
}

type lazyTransport struct{ creds *credentials }

func (t lazyTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	creds, err := t.creds.find()
	if err != nil {
		return nil, err
	}
	return (&oauth2.Transport{Source: creds.TokenSource, Base: http.DefaultTransport}).RoundTrip(req)
}

// DefaultHTTP is a REST client signed with the application default credentials, found on the first request.
func DefaultHTTP(ctx context.Context) HTTP {
	return NewHTTP(&http.Client{Transport: lazyTransport{&credentials{ctx: ctx}}}, &http.Client{})
}

func (c *credentials) defaultProject(ctx context.Context) (string, error) {
	if project := getenv("GCLOUD_PROJECT"); project != "" {
		return project, nil
	}
	creds, err := c.find()
	if err != nil {
		return "", err
	}
	if creds.ProjectID != "" {
		return creds.ProjectID, nil
	}
	lookup, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	out, err := exec.CommandContext(lookup, "gcloud", "config", "get-value", "project", "--quiet").Output()
	if err != nil {
		return "", nil
	}
	if project := strings.TrimSpace(string(out)); project != "(unset)" {
		return project, nil
	}
	return "", nil
}

func factory(ctx context.Context, env apply.Env) (apply.Drivers, error) {
	project := ""
	if env.Config != nil {
		project = env.Config.Project
	}
	labels, err := baseTags(project, ToolVersion, env.Environment, env.Author, env.ExtraTags)
	if err != nil {
		return nil, err
	}
	creds := &credentials{ctx: ctx}
	authorized := &http.Client{Transport: lazyTransport{creds}}
	api := NewHTTP(authorized, &http.Client{})
	var mu sync.Mutex
	clients := map[string]Storage{}
	return Drivers(Deps{
		Storage: func(project string) Storage {
			mu.Lock()
			defer mu.Unlock()
			if clients[project] == nil {
				clients[project] = NewStorage(api, project)
			}
			return clients[project]
		},
		DefaultProject: creds.defaultProject,
		SiteRoot:       env.ConfigDir,
		Labels:         labels,
		Log:            env.Log,
		Functions: &FunctionDeps{
			HTTP:    api,
			Region:  regionFor(env),
			Bundles: bundles.NewReader(env.ConfigDir),
		},
		Edge: &EdgeDeps{
			HTTP: api,
			DNS: func(ctx context.Context, provider, zone string, token *config.SecretRef) (dns.Driver, error) {
				options := dns.Options{}
				if token != nil {
					value, err := dns.ReadSecretRef(ctx, *token, env.Region)
					if err != nil {
						return nil, err
					}
					options.Token = value
				}
				return dns.Create(ctx, provider, zone, options)
			},
		},
	}), nil
}

func regionFor(env apply.Env) string {
	if env.Config != nil && env.Config.Region != "" {
		return env.Config.Region
	}
	if env.Region != "" {
		return env.Region
	}
	if region := getenv("GOOGLE_CLOUD_REGION"); region != "" {
		return region
	}
	return getenv("CLOUDSDK_COMPUTE_REGION")
}
