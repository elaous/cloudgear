package functions

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	v4 "github.com/aws/aws-sdk-go-v2/aws/signer/v4"
	"github.com/aws/aws-sdk-go-v2/config"
	"github.com/elaous/cloudgear/go/internal/httpx"
)

// Mode says where a router runs its handlers.
type Mode string

const (
	// Local runs the handlers in this process.
	Local Mode = "local"
	// Remote forwards each request to the route's deployed function.
	Remote Mode = "remote"
)

var functionURLHost = regexp.MustCompile(`\.lambda-url\.([a-z0-9-]+)\.on\.aws(?:\.cn)?$`)

var hopByHop = map[string]bool{"connection": true, "content-length": true, "transfer-encoding": true}

type remoteConfig struct {
	mode        Mode
	endpoints   *Endpoints
	file        string
	auth        string
	credentials aws.CredentialsProvider
	region      string
	tokenHeader string
	client      *http.Client
	timeout     time.Duration

	loadOnce sync.Once
	loaded   *Endpoints
	loadErr  error

	credMu    sync.Mutex
	defaultCr aws.CredentialsProvider
}

var defaultClient = httpx.Client()

// WithMode forces local or remote handling; the default is remote when endpoints exist.
func WithMode(mode Mode) RouterOption { return func(r *Router) { r.remote.mode = mode } }

// WithEndpoints sets the deployed function URLs, keyed by "<METHOD> <path>", instead of reading them.
func WithEndpoints(routes map[string]string) RouterOption {
	return func(r *Router) { r.remote.endpoints = &Endpoints{Routes: routes} }
}

// WithEndpointsFile reads deployed URLs from a file instead of the default lookup.
func WithEndpointsFile(path string) RouterOption { return func(r *Router) { r.remote.file = path } }

// WithAuthentication sets how remote calls authenticate: "iam" signs them with SigV4, "none" does not.
func WithAuthentication(mode string) RouterOption { return func(r *Router) { r.remote.auth = mode } }

// WithCredentials sets the credentials that sign remote calls; the default is the AWS default chain.
func WithCredentials(credentials aws.CredentialsProvider) RouterOption {
	return func(r *Router) { r.remote.credentials = credentials }
}

// WithRegion sets the region used when a function URL does not name one.
func WithRegion(region string) RouterOption { return func(r *Router) { r.remote.region = region } }

// WithTokenHeader forwards that request header to deployed functions that verify the token themselves;
// set it to the Header of a JWTAuth that uses a header other than "authorization", or the function never
// receives the token. The "authorization" header is taken by the signature.
func WithTokenHeader(name string) RouterOption {
	return func(r *Router) { r.remote.tokenHeader = strings.ToLower(name) }
}

// WithTimeout sets how long each remote call and fetch may take to connect and receive response headers;
// the default is 60 seconds and the body read is not bounded. It must be positive and is ignored with WithHTTPClient.
func WithTimeout(timeout time.Duration) RouterOption {
	return func(r *Router) {
		if timeout <= 0 {
			r.timeoutErr = fmt.Errorf("WithTimeout needs a positive duration, got %s", timeout)
			return
		}
		r.remote.timeout = timeout
	}
}

// WithHTTPClient sets the client used for remote calls; it must not follow redirects.
func WithHTTPClient(client *http.Client) RouterOption {
	return func(r *Router) { r.remote.client = client }
}

func (c *remoteConfig) endpointsFor(provider string) (*Endpoints, error) {
	if c.endpoints != nil {
		return c.endpoints, nil
	}
	c.loadOnce.Do(func() { c.loaded, c.loadErr = LoadEndpoints(provider, c.file) })
	return c.loaded, c.loadErr
}

// Mode reports whether the router runs handlers locally or forwards to deployed functions.
func (rt *Router) Mode() (Mode, error) {
	if rt.remote.mode != "" {
		return rt.remote.mode, nil
	}
	endpoints, err := rt.remote.endpointsFor(rt.Provider)
	if err != nil {
		return "", err
	}
	if endpoints != nil {
		return Remote, nil
	}
	return Local, nil
}

func (rt *Router) authMode(endpoints *Endpoints) string {
	if rt.remote.auth != "" {
		return rt.remote.auth
	}
	if endpoints != nil && endpoints.Auth != "" {
		return endpoints.Auth
	}
	if rt.Provider == "aws" {
		return "iam"
	}
	return "none"
}

func (rt *Router) callFunction(ctx context.Context, candidate *route, request *Request, r *http.Request, raw []byte) Result {
	endpoints, err := rt.remote.endpointsFor(rt.Provider)
	if err != nil {
		log.Printf("cloudgear: endpoints: %v", err)
		return errorResult(502, "Function unreachable")
	}
	var target string
	if endpoints != nil {
		target = endpoints.Routes[candidate.key]
	}
	if target == "" {
		return errorResult(502, fmt.Sprintf("No deployed endpoint for %q", candidate.key))
	}

	payload := map[string]any{"input": request.Input, "context": map[string]any{}}
	if request.Auth != nil {
		claims := request.Auth.Claims
		if claims == nil {
			claims = map[string]any{}
		}
		payload["context"] = map[string]any{"auth": map[string]any{"subject": request.Auth.Subject, "claims": claims}}
	}
	if candidate.wantRequest {
		payload["request"] = serializeRequest(r, raw)
	}
	body, err := marshal(payload)
	if err != nil {
		return errorResult(500, "Internal Server Error")
	}
	headers := map[string]string{"content-type": InvokeContentType, RouteHeader: candidate.key}
	if rt.remote.tokenHeader != "" && rt.remote.tokenHeader != "authorization" && !candidate.public {
		if token := r.Header.Get(rt.remote.tokenHeader); token != "" {
			headers[rt.remote.tokenHeader] = token
		}
	}

	upstream, err := rt.post(ctx, target, string(body), headers, rt.authMode(endpoints) == "iam")
	if err != nil {
		log.Printf("cloudgear: remote call to %s failed: %v", candidate.key, err)
		return errorResult(502, "Function unreachable")
	}
	defer upstream.Body.Close()
	text, err := io.ReadAll(upstream.Body)
	if err != nil {
		log.Printf("cloudgear: remote call to %s failed: %v", candidate.key, err)
		return errorResult(502, "Function unreachable")
	}
	result := Result{Status: upstream.StatusCode, Headers: map[string]string{}, Body: string(text)}
	for name, values := range upstream.Header {
		lower := strings.ToLower(name)
		if lower == "content-encoding" || hopByHop[lower] {
			continue
		}
		if lower == "set-cookie" {
			result.Cookies = append(result.Cookies, values...)
			continue
		}
		result.Headers[lower] = strings.Join(values, ", ")
	}
	return result
}

func serializeRequest(r *http.Request, raw []byte) map[string]any {
	headers := map[string]string{}
	for name, values := range r.Header {
		if lower := strings.ToLower(name); !hopByHop[lower] {
			separator := ", "
			if lower == "cookie" {
				separator = "; "
			}
			headers[lower] = strings.Join(values, separator)
		}
	}
	scheme := "http"
	if r.TLS != nil {
		scheme = "https"
	}
	host := r.Host
	if host == "" {
		host = "localhost"
	}
	out := map[string]any{"method": r.Method, "url": scheme + "://" + host + r.URL.RequestURI(), "headers": headers}
	if len(raw) > 0 && r.Method != http.MethodGet && r.Method != http.MethodHead {
		out["body"] = base64.StdEncoding.EncodeToString(raw)
	}
	return out
}

func (rt *Router) post(ctx context.Context, target, body string, headers map[string]string, sign bool) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, target, strings.NewReader(body))
	if err != nil {
		return nil, err
	}
	for name, value := range headers {
		req.Header.Set(name, value)
	}
	if sign {
		if err := rt.sign(ctx, req, []byte(body)); err != nil {
			return nil, err
		}
	}
	return rt.do(req, 0)
}

func (rt *Router) sign(ctx context.Context, req *http.Request, body []byte) error {
	region := firstNonEmpty(regionFromURL(req.URL.String()), rt.remote.region)
	if region == "" {
		region = firstNonEmpty(os.Getenv("AWS_REGION"), os.Getenv("AWS_DEFAULT_REGION"))
	}
	if region == "" {
		return fmt.Errorf("Cannot determine the AWS region for %s; set WithRegion or AWS_REGION", req.URL)
	}
	credentials, err := rt.credentials(ctx)
	if err != nil {
		return err
	}
	value, err := credentials.Retrieve(ctx)
	if err != nil {
		return err
	}
	sum := sha256.Sum256(body)
	return v4.NewSigner().SignHTTP(ctx, value, req, hex.EncodeToString(sum[:]), "lambda", region, time.Now())
}

func (rt *Router) credentials(ctx context.Context) (aws.CredentialsProvider, error) {
	if rt.remote.credentials != nil {
		return rt.remote.credentials, nil
	}
	rt.remote.credMu.Lock()
	defer rt.remote.credMu.Unlock()
	if rt.remote.defaultCr == nil {
		cfg, err := config.LoadDefaultConfig(ctx)
		if err != nil {
			return nil, err
		}
		rt.remote.defaultCr = cfg.Credentials
	}
	return rt.remote.defaultCr, nil
}

// regionFromURL returns the AWS region a Lambda function URL names, or "".
func regionFromURL(target string) string {
	parsed, err := url.Parse(target)
	if err != nil {
		return ""
	}
	if match := functionURLHost.FindStringSubmatch(parsed.Hostname()); match != nil {
		return match[1]
	}
	return ""
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}
	return ""
}
