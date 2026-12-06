package gcp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
)

type APIError struct {
	Status  int
	Message string
}

func (e *APIError) Error() string { return e.Message }

func statusOf(err error) int {
	var api *APIError
	if errors.As(err, &api) {
		return api.Status
	}
	return 0
}

type HTTP interface {
	Do(ctx context.Context, method, url string, body, out any) error
	Send(ctx context.Context, method, url, contentType string, data []byte, out any) error
	Upload(ctx context.Context, url string, data []byte, headers map[string]string) error
}

type restHTTP struct {
	authorized *http.Client
	plain      *http.Client
}

func NewHTTP(authorized, plain *http.Client) HTTP {
	return &restHTTP{authorized: authorized, plain: plain}
}

// The request holds credentials, so it is dropped from the error.
func withoutRequest(err error) string {
	var urlErr *url.Error
	if errors.As(err, &urlErr) {
		return urlErr.Err.Error()
	}
	return err.Error()
}

func apiErrorFrom(status int, body []byte) *APIError {
	var parsed struct {
		Error struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	detail := fmt.Sprintf("Request failed with status code %d", status)
	if json.Unmarshal(body, &parsed) == nil && parsed.Error.Message != "" {
		detail = parsed.Error.Message
	}
	return &APIError{Status: status, Message: fmt.Sprintf("%s (HTTP %d)", detail, status)}
}

func (h *restHTTP) Do(ctx context.Context, method, target string, body, out any) error {
	if body == nil {
		return h.Send(ctx, method, target, "", nil, out)
	}
	data, err := json.Marshal(body)
	if err != nil {
		return err
	}
	return h.Send(ctx, method, target, "application/json", data, out)
}

func (h *restHTTP) Send(ctx context.Context, method, target, contentType string, data []byte, out any) error {
	var reader io.Reader
	if data != nil {
		reader = bytes.NewReader(data)
	}
	req, err := http.NewRequestWithContext(ctx, method, target, reader)
	if err != nil {
		return err
	}
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	res, err := h.authorized.Do(req)
	if err != nil {
		return &APIError{Message: withoutRequest(err)}
	}
	defer res.Body.Close()
	payload, err := io.ReadAll(res.Body)
	if err != nil {
		return &APIError{Message: withoutRequest(err)}
	}
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return apiErrorFrom(res.StatusCode, payload)
	}
	if out != nil && len(bytes.TrimSpace(payload)) > 0 {
		return json.Unmarshal(payload, out)
	}
	return nil
}

func (h *restHTTP) Upload(ctx context.Context, target string, data []byte, headers map[string]string) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPut, target, bytes.NewReader(data))
	if err != nil {
		return &APIError{Message: "uploading the function's code failed: the connection failed"}
	}
	for key, value := range headers {
		req.Header.Set(key, value)
	}
	res, err := h.plain.Do(req)
	if err != nil {
		return &APIError{Message: "uploading the function's code failed: the connection failed"}
	}
	defer res.Body.Close()
	_, _ = io.Copy(io.Discard, res.Body)
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return &APIError{Status: res.StatusCode, Message: fmt.Sprintf("uploading the function's code failed (HTTP %d)", res.StatusCode)}
	}
	return nil
}
