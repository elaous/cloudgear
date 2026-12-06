package gcp

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/elaous/cloudgear/cli/internal/config"
	"github.com/elaous/cloudgear/cli/internal/drivers/dns"
	"github.com/elaous/cloudgear/cli/internal/jsonx"
)

const (
	certificateManager = "https://certificatemanager.googleapis.com/v1"
	compute            = "https://compute.googleapis.com/compute/v1"
	operationAttempts  = 120
	operationWait      = 5 * time.Second
)

// EdgeDeps is what certificates and CDNs need besides the Google APIs.
type EdgeDeps struct {
	HTTP HTTP
	// DNS opens the driver of the zone that holds the records; token is the provider's secret, when the spec names one.
	DNS   func(ctx context.Context, provider, zone string, token *config.SecretRef) (dns.Driver, error)
	Sleep func(ctx context.Context, d time.Duration) error
}

func (e EdgeDeps) sleep(ctx context.Context, d time.Duration) error {
	if e.Sleep != nil {
		return e.Sleep(ctx, d)
	}
	return sleepContext(ctx, d)
}

func sleepContext(ctx context.Context, d time.Duration) error {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

func trimHyphens(text string) string { return strings.TrimRight(text, "-") }

var nonAlnum = regexp.MustCompile(`[^a-z0-9]+`)

// edgeID is the id of a GCP edge resource for a domain: lowercase letters, digits and hyphens, at most 63 characters,
// unique per domain.
func edgeID(domain, suffix string) string {
	const limit = 63
	name := "cg-" + domain
	if strings.HasPrefix(domain, "*.") {
		name = "cg-wildcard-" + domain[2:]
	}
	readable := trimHyphens(nonAlnum.ReplaceAllString(strings.ToLower(name), "-"))
	// The hash of the raw domain keeps names that sanitize alike apart.
	sum := sha256.Sum256([]byte(strings.ToLower(domain)))
	hash := hex.EncodeToString(sum[:])[:8]
	room := max(0, limit-len(suffix)-len(hash)-1)
	if len(readable) > room {
		readable = readable[:room]
	}
	return trimHyphens(readable) + "-" + hash + suffix
}

var inUsePattern = regexp.MustCompile(`(?i)in use|resourceInUse|being used|still referenced`)

// isInUse is a delete refused because something still uses the resource.
func isInUse(err error) bool {
	status := statusOf(err)
	return status == http.StatusConflict || (status == http.StatusBadRequest && inUsePattern.MatchString(err.Error()))
}

func sameTarget(a, b string) bool {
	normalize := func(v string) string { return strings.TrimSuffix(strings.ToLower(strings.TrimSpace(v)), ".") }
	return normalize(a) == normalize(b)
}

type certificateOperation struct {
	Name  string `json:"name"`
	Done  bool   `json:"done"`
	Error *struct {
		Message *string `json:"message"`
	} `json:"error"`
}

// waitCertificateOperation waits for a Certificate Manager operation; one that ended in an error is an error here.
func (e EdgeDeps) waitCertificateOperation(ctx context.Context, operation certificateOperation) error {
	current := operation
	for attempt := 0; !current.Done; attempt++ {
		if attempt >= operationAttempts || current.Name == "" {
			what := current.Name
			if what == "" {
				what = "a Certificate Manager operation"
			}
			return fmt.Errorf("Timed out waiting for %s", what)
		}
		if err := e.sleep(ctx, operationWait); err != nil {
			return err
		}
		next := certificateOperation{}
		if err := e.HTTP.Do(ctx, http.MethodGet, certificateManager+"/"+current.Name, nil, &next); err != nil {
			return err
		}
		current = next
	}
	if current.Error != nil {
		if current.Error.Message != nil {
			return errors.New(*current.Error.Message)
		}
		return errors.New("a Certificate Manager operation failed")
	}
	return nil
}

// certificateCall sends a Certificate Manager request that starts an operation and waits for it.
func (e EdgeDeps) certificateCall(ctx context.Context, method, url string, body any) error {
	var operation certificateOperation
	if err := e.HTTP.Do(ctx, method, url, body, &operation); err != nil {
		return err
	}
	return e.waitCertificateOperation(ctx, operation)
}

type computeOperation struct {
	Name   string `json:"name"`
	Status string `json:"status"`
	Error  *struct {
		Errors []struct {
			Message string `json:"message"`
		} `json:"errors"`
	} `json:"error"`
}

// waitComputeOperation waits for a global Compute operation, which has its own wait call.
func (e EdgeDeps) waitComputeOperation(ctx context.Context, project string, operation computeOperation) error {
	current := operation
	for attempt := 0; current.Status != "DONE"; attempt++ {
		if attempt >= operationAttempts || current.Name == "" {
			return fmt.Errorf("Timed out waiting for the Compute operation %s", current.Name)
		}
		next := computeOperation{}
		if err := e.HTTP.Do(ctx, http.MethodPost, fmt.Sprintf("%s/projects/%s/global/operations/%s/wait", compute, project, current.Name), nil, &next); err != nil {
			return err
		}
		current = next
	}
	if current.Error != nil && len(current.Error.Errors) > 0 {
		messages := make([]string, len(current.Error.Errors))
		for i, m := range current.Error.Errors {
			messages[i] = m.Message
		}
		return errors.New(strings.Join(messages, "; "))
	}
	return nil
}

// computeCall sends a Compute request that starts an operation and waits for it.
func (e EdgeDeps) computeCall(ctx context.Context, project, method, url string, body any) error {
	var operation computeOperation
	if err := e.HTTP.Do(ctx, method, url, body, &operation); err != nil {
		return err
	}
	return e.waitComputeOperation(ctx, project, operation)
}

// secretRefOf reads the dns_token member of a spec.
func secretRefOf(spec jsonx.Object) *config.SecretRef {
	token := object(spec, "dns_token")
	if token == nil {
		return nil
	}
	return &config.SecretRef{Provider: text(token, "provider"), Service: text(token, "service"), Region: text(token, "region"), KMSKey: text(token, "kms_key"), Path: text(token, "path"), Name: text(token, "name")}
}

func (e EdgeDeps) dnsFor(ctx context.Context, spec jsonx.Object) (dns.Driver, error) {
	return e.DNS(ctx, text(spec, "dns_provider"), text(spec, "dns_zone"), secretRefOf(spec))
}
