package cdn

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"regexp"
	"strings"
	"sync"

	"golang.org/x/oauth2/google"
)

// requester gets a JSON document; a 404 is a nil body.
type requester interface {
	get(ctx context.Context, url string) ([]byte, error)
	project(ctx context.Context) (string, error)
}

type googleRequester struct {
	mu     sync.Mutex
	client *http.Client
}

func (g *googleRequester) httpClient(ctx context.Context) (*http.Client, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.client == nil {
		client, err := google.DefaultClient(context.WithoutCancel(ctx), "https://www.googleapis.com/auth/cloud-platform")
		if err != nil {
			return nil, err
		}
		g.client = client
	}
	return g.client, nil
}

func (g *googleRequester) get(ctx context.Context, url string) ([]byte, error) {
	client, err := g.httpClient(ctx)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	res, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	data, err := io.ReadAll(res.Body)
	if err != nil {
		return nil, err
	}
	if res.StatusCode == http.StatusNotFound {
		return nil, nil
	}
	if res.StatusCode >= 400 {
		return nil, fmt.Errorf("GET %s failed: %d %s", url, res.StatusCode, truncate(string(data), 300))
	}
	return data, nil
}

func (*googleRequester) project(ctx context.Context) (string, error) {
	if project := os.Getenv("GOOGLE_CLOUD_PROJECT"); project != "" {
		return project, nil
	}
	creds, err := google.FindDefaultCredentials(ctx)
	if err != nil {
		return "", err
	}
	if creds.ProjectID == "" {
		return "", fmt.Errorf("No Google Cloud project: set GOOGLE_CLOUD_PROJECT")
	}
	return creds.ProjectID, nil
}

func truncate(text string, n int) string {
	runes := []rune(text)
	if len(runes) <= n {
		return text
	}
	return string(runes[:n])
}

var (
	nonAlnum = regexp.MustCompile(`[^a-z0-9]+`)
)

// EdgeID is the name of a GCP edge resource for a domain: lowercase letters, digits and hyphens,
// at most 63 characters, unique per domain.
func EdgeID(domain, suffix string, limit int) string {
	if limit == 0 {
		limit = 63
	}
	readable := strings.TrimRight(nonAlnum.ReplaceAllString(strings.ToLower("cg-"+strings.Replace(domain, "*.", "wildcard-", 1)), "-"), "-")
	sum := sha256.Sum256([]byte(strings.ToLower(domain)))
	hash := hex.EncodeToString(sum[:])[:8]
	room := max(0, limit-len(suffix)-len(hash)-1)
	if len(readable) > room {
		readable = readable[:room]
	}
	return strings.TrimRight(readable, "-") + "-" + hash + suffix
}

type gcpCDNDriver struct{ auth requester }

func newGcpDriver(context.Context) (Driver, error) {
	return &gcpCDNDriver{auth: &googleRequester{}}, nil
}

func (d *gcpCDNDriver) Describe(ctx context.Context, domain string) (Info, error) {
	project, err := d.auth.project(ctx)
	if err != nil {
		return Info{}, err
	}
	data, err := d.auth.get(ctx, fmt.Sprintf("https://compute.googleapis.com/compute/v1/projects/%s/global/forwardingRules/%s", project, EdgeID(domain, "-https-rule", 0)))
	if err != nil || data == nil {
		return Info{State: StateNone}, err
	}
	var rule struct{ Name string }
	if err := json.Unmarshal(data, &rule); err != nil {
		return Info{}, fmt.Errorf("forwarding rule: %w", err)
	}
	return Info{State: StateDeployed, ID: rule.Name, URL: "https://" + domain}, nil
}

var gcpCertStates = map[string]CertState{"ACTIVE": CertIssued, "PROVISIONING": CertPending, "FAILED": CertFailed}

type gcpCertDriver struct{ auth requester }

func newGcpCertDriver(context.Context, CertDriverOptions) (CertDriver, error) {
	return &gcpCertDriver{auth: &googleRequester{}}, nil
}

func (d *gcpCertDriver) Describe(ctx context.Context, domain string) (CertInfo, error) {
	project, err := d.auth.project(ctx)
	if err != nil {
		return CertInfo{}, err
	}
	data, err := d.auth.get(ctx, fmt.Sprintf("https://certificatemanager.googleapis.com/v1/projects/%s/locations/global/certificates/%s", project, EdgeID(domain, "", 0)))
	if err != nil || data == nil {
		return CertInfo{State: CertNone}, err
	}
	var found struct {
		Name    string
		Managed struct{ State string }
	}
	if err := json.Unmarshal(data, &found); err != nil {
		return CertInfo{}, fmt.Errorf("certificate: %w", err)
	}
	state, ok := gcpCertStates[found.Managed.State]
	if !ok {
		state = CertPending
	}
	return CertInfo{State: state, ID: found.Name}, nil
}
