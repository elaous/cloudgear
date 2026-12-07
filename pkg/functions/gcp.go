package functions

import (
	"context"
	"fmt"
	"io"
	"log"
	"net/http"
	"strings"
)

// GcpHandler serves Cloud Functions HTTP requests through the router's routes. Pass it to
// functions.HTTP from github.com/GoogleCloudPlatform/functions-framework-go/functions. The
// request context is never trusted, so TrustContext has no effect.
func (rt *Router) GcpHandler(options ...LambdaOption) http.HandlerFunc {
	var config lambdaConfig
	for _, option := range options {
		option(&config)
	}
	config.trustContext = false
	var prepared preparation
	return func(w http.ResponseWriter, r *http.Request) {
		write(w, rt.serveGcp(r, config, &prepared))
	}
}

func (rt *Router) serveGcp(r *http.Request, config lambdaConfig, prepared *preparation) (result Result) {
	defer func() {
		if recovered := recover(); recovered != nil {
			log.Printf("cloudgear: handler panic: %v", recovered)
			result = errorResult(500, "Internal Server Error")
		}
	}()
	if err := prepared.run(r.Context(), config.prepare); err != nil {
		log.Printf("cloudgear: preparation failed: %v", err)
		return errorResult(500, "Function initialization failed")
	}
	event, err := gcpEvent(r)
	if err != nil {
		return errorResult(400, "Malformed request body")
	}
	return rt.serveEvent(r.Context(), event, config)
}

// gcpEvent normalizes a Cloud Functions request into the function URL event shape.
func gcpEvent(r *http.Request) (*functionURLEvent, error) {
	target := r.RequestURI
	if target == "" && r.URL != nil {
		target = r.URL.RequestURI()
	}
	path, query, _ := strings.Cut(target, "?")
	if path == "" {
		path = "/"
	}
	headers := make(map[string]string, len(r.Header)+1)
	for name, values := range r.Header {
		headers[strings.ToLower(name)] = strings.Join(values, ", ")
	}
	if _, ok := headers["host"]; !ok && r.Host != "" {
		headers["host"] = r.Host
	}
	var body []byte
	if r.Body != nil {
		var err error
		if body, err = io.ReadAll(r.Body); err != nil {
			return nil, err
		}
	}
	event := &functionURLEvent{RawPath: path, RawQueryString: query, Headers: headers, Body: lossyUTF8(body)}
	event.RequestContext.HTTP.Method = r.Method
	return event, nil
}

// ForeignHandler declares a handler built elsewhere and uploaded as a zip; only the Go CLI reads it.
type ForeignHandler struct {
	// Zip is the archive path, relative to the project root.
	Zip string
	// Handler is the Lambda handler; it defaults to "bootstrap".
	Handler string
	// Architecture is "x86_64" or "arm64".
	Architecture string
	// Name defaults to the zip's file name.
	Name string
}

// Foreign registers a route whose handler runs only when deployed; in process it answers 500.
func (rt *Router) Foreign(method, path string, handler ForeignHandler, options ...RouteOption) error {
	if handler.Zip == "" {
		return fmt.Errorf("Route %q: a foreign handler needs a zip", method+" "+path)
	}
	return rt.URL(method, path, func(context.Context, *Request) (any, error) {
		return nil, fmt.Errorf("The foreign handler %q runs only when deployed", handler.Zip)
	}, options...)
}
