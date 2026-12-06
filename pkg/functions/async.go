package functions

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"os"
)

type asyncEvent struct {
	Source     string          `json:"source"`
	DetailType *string         `json:"detail-type"`
	ID         string          `json:"id"`
	Time       string          `json:"time"`
	Resources  []string        `json:"resources"`
	Detail     json.RawMessage `json:"detail"`
	Cloudgear  *struct {
		Query map[string]string `json:"query"`
	} `json:"cloudgear"`
	RequestContext json.RawMessage `json:"requestContext"`
}

// serveAsync runs scheduled and bus events; a failing run returns an error so Lambda retries.
func (rt *Router) serveAsync(ctx context.Context, raw json.RawMessage, config lambdaConfig) (*LambdaResponse, error) {
	var event asyncEvent
	if err := json.Unmarshal(raw, &event); err != nil || len(event.RequestContext) > 0 {
		return nil, errors.New("unsupported event: expected a Lambda function URL request, a scheduled event or a bus event")
	}
	switch {
	case event.Source == "aws.events" && (event.DetailType == nil || *event.DetailType == "Scheduled Event"):
		return rt.runSchedule(ctx, &event, config)
	case event.DetailType != nil && event.Source != "":
		return rt.runBusEvent(ctx, &event, config)
	}
	return nil, errors.New("unsupported event: expected a Lambda function URL request, a scheduled event or a bus event")
}

func (rt *Router) runSchedule(ctx context.Context, event *asyncEvent, config lambdaConfig) (*LambdaResponse, error) {
	target, err := rt.asyncRoute(config, func(r *route) bool { return len(r.schedules) > 0 }, "schedule")
	if err != nil {
		return nil, err
	}
	input := map[string]any{"scheduledTime": nilIfEmpty(event.Time)}
	if len(event.Resources) > 0 {
		input["rule"] = event.Resources[0]
	} else {
		input["rule"] = nil
	}
	var query map[string]string
	if event.Cloudgear != nil && len(event.Cloudgear.Query) > 0 {
		query = event.Cloudgear.Query
		input["query"] = query
	}
	request := &Request{Input: input}
	if target.wantRequest {
		request.HTTP, request.Body = syntheticRequest(ctx, "schedule", query, input)
	}
	return runAsync(ctx, target, request, "Scheduled", 400)
}

func (rt *Router) runBusEvent(ctx context.Context, event *asyncEvent, config lambdaConfig) (*LambdaResponse, error) {
	target, err := rt.asyncRoute(config, func(r *route) bool {
		for _, t := range r.events {
			if t == *event.DetailType {
				return true
			}
		}
		return false
	}, "event")
	if err != nil {
		return nil, err
	}
	var input map[string]any
	if json.Unmarshal(event.Detail, &input) != nil || input == nil {
		var detail any
		_ = json.Unmarshal(event.Detail, &detail)
		input = map[string]any{"detail": detail}
	}
	request := &Request{Input: input, Event: &EventInfo{ID: event.ID, Type: *event.DetailType, Source: event.Source, Time: event.Time}}
	if target.wantRequest {
		request.HTTP, request.Body = syntheticRequest(ctx, "event", nil, input)
	}
	return runAsync(ctx, target, request, "Event", 500)
}

func (rt *Router) asyncRoute(config lambdaConfig, declares func(*route) bool, kind string) (*route, error) {
	if config.routeName != "" {
		for _, r := range rt.routes {
			if r.name == config.routeName {
				return r, nil
			}
		}
		return nil, fmt.Errorf("No route named %q for the %s event", config.routeName, kind)
	}
	var found *route
	for _, r := range rt.routes {
		if declares(r) {
			if found != nil && kind == "schedule" {
				return nil, errors.New("Several routes declare a schedule; pass LambdaRoute to pick the one this function runs")
			}
			if found == nil {
				found = r
			}
		}
	}
	if found == nil {
		return nil, fmt.Errorf("No route handles the %s event", kind)
	}
	return found, nil
}

func runAsync(ctx context.Context, target *route, request *Request, label string, failsAt int) (*LambdaResponse, error) {
	result := invoke(ctx, target.handler, request)
	if result.Status >= failsAt {
		return nil, fmt.Errorf("%s run failed with status %d", label, result.Status)
	}
	if result.Status >= 400 {
		log.Printf("cloudgear: %s run answered %d; not retried", label, result.Status)
	}
	return toLambda(result), nil
}

// syntheticRequest is the request a handler declared WithRequest sees for a non-HTTP trigger.
func syntheticRequest(ctx context.Context, host string, query map[string]string, input map[string]any) (*http.Request, []byte) {
	target := "https://" + host + ".invalid/"
	if len(query) > 0 {
		values := url.Values{}
		for k, v := range query {
			values.Set(k, v)
		}
		target += "?" + values.Encode()
	}
	body, _ := marshal(input)
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, target, bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	if len(query) > 0 {
		req.Header.Set("User-Agent", "vercel-cron/1.0")
		if secret := os.Getenv("CRON_SECRET"); secret != "" {
			req.Header.Set("Authorization", "Bearer "+secret)
		}
	}
	return req, body
}

func nilIfEmpty(s string) any {
	if s == "" {
		return nil
	}
	return s
}
