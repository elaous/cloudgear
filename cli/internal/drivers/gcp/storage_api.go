package gcp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"net/url"
	"time"
)

const storageAPI = "https://storage.googleapis.com"

type Condition struct {
	Title       string `json:"title,omitempty"`
	Description string `json:"description,omitempty"`
	Expression  string `json:"expression"`
	Location    string `json:"location,omitempty"`
}

type Binding struct {
	Role      string     `json:"role"`
	Members   []string   `json:"members"`
	Condition *Condition `json:"condition,omitempty"`
}

// Unknown policy fields (etag, audit configs) are kept as read.
type Policy struct {
	Bindings []Binding
	Version  int
	Extra    map[string]json.RawMessage
}

func (p *Policy) UnmarshalJSON(data []byte) error {
	var all map[string]json.RawMessage
	if err := json.Unmarshal(data, &all); err != nil {
		return err
	}
	p.Extra = map[string]json.RawMessage{}
	for key, raw := range all {
		switch key {
		case "bindings":
			if err := json.Unmarshal(raw, &p.Bindings); err != nil {
				return err
			}
		case "version":
			if err := json.Unmarshal(raw, &p.Version); err != nil {
				return err
			}
		default:
			p.Extra[key] = raw
		}
	}
	return nil
}

func (p Policy) MarshalJSON() ([]byte, error) {
	out := map[string]any{}
	for key, raw := range p.Extra {
		out[key] = raw
	}
	bindings := p.Bindings
	if bindings == nil {
		bindings = []Binding{}
	}
	out["bindings"] = bindings
	if p.Version != 0 {
		out["version"] = p.Version
	}
	return json.Marshal(out)
}

type Storage interface {
	CreateBucket(ctx context.Context, name string, metadata map[string]any) error
	Bucket(name string) Bucket
}

type Bucket interface {
	PutObject(ctx context.Context, key string, data []byte, contentType, cacheControl, sha256 string) error
	DeleteObject(ctx context.Context, key string, ignoreNotFound bool) error
	GetPolicy(ctx context.Context) (*Policy, error)
	SetPolicy(ctx context.Context, policy *Policy) error
	Metadata(ctx context.Context) (map[string]any, error)
	SetMetadata(ctx context.Context, patch map[string]any) error
	Delete(ctx context.Context) error
}

const storageRetries = 3

type restStorage struct {
	http    HTTP
	project string
	sleep   func(ctx context.Context, d time.Duration) error
}

func NewStorage(h HTTP, project string) Storage {
	return &restStorage{http: h, project: project, sleep: sleepContext}
}

func retryable(ctx context.Context, err error) bool {
	var api *APIError
	if !errors.As(err, &api) || ctx.Err() != nil {
		return false
	}
	return api.Status == 0 || api.Status == http.StatusRequestTimeout || api.Status == http.StatusTooManyRequests || api.Status >= 500
}

func (s *restStorage) send(ctx context.Context, method, target, contentType string, data []byte, out any) error {
	for attempt := 0; ; attempt++ {
		err := s.http.Send(ctx, method, target, contentType, data, out)
		if err == nil || attempt >= storageRetries || !retryable(ctx, err) {
			return err
		}
		if sleepErr := s.sleep(ctx, time.Duration(1<<attempt)*time.Second); sleepErr != nil {
			return sleepErr
		}
	}
}

func (s *restStorage) do(ctx context.Context, method, target string, body, out any) error {
	if body == nil {
		return s.send(ctx, method, target, "", nil, out)
	}
	data, err := json.Marshal(body)
	if err != nil {
		return err
	}
	return s.send(ctx, method, target, "application/json", data, out)
}

func (s *restStorage) CreateBucket(ctx context.Context, name string, metadata map[string]any) error {
	body := map[string]any{"name": name}
	for key, value := range metadata {
		body[key] = value
	}
	return s.do(ctx, http.MethodPost, storageAPI+"/storage/v1/b?project="+url.QueryEscape(s.project), body, nil)
}

func (s *restStorage) Bucket(name string) Bucket { return &restBucket{s: s, name: name} }

type restBucket struct {
	s    *restStorage
	name string
}

func (b *restBucket) url(suffix string) string {
	return storageAPI + "/storage/v1/b/" + url.PathEscape(b.name) + suffix
}

func (b *restBucket) PutObject(ctx context.Context, key string, data []byte, contentType, cacheControl, sha256 string) error {
	metadata := map[string]any{"name": key, "contentType": contentType, "metadata": map[string]string{"sha256": sha256}}
	if cacheControl != "" {
		metadata["cacheControl"] = cacheControl
	}
	head, err := json.Marshal(metadata)
	if err != nil {
		return err
	}
	var body bytes.Buffer
	w := multipart.NewWriter(&body)
	part, _ := w.CreatePart(textproto.MIMEHeader{"Content-Type": {"application/json; charset=utf-8"}})
	_, _ = part.Write(head)
	part, _ = w.CreatePart(textproto.MIMEHeader{"Content-Type": {contentType}})
	_, _ = part.Write(data)
	if err := w.Close(); err != nil {
		return err
	}
	target := storageAPI + "/upload/storage/v1/b/" + url.PathEscape(b.name) + "/o?uploadType=multipart"
	return b.s.send(ctx, http.MethodPost, target, "multipart/related; boundary="+w.Boundary(), body.Bytes(), nil)
}

func (b *restBucket) DeleteObject(ctx context.Context, key string, ignoreNotFound bool) error {
	err := b.s.send(ctx, http.MethodDelete, b.url("/o/"+url.PathEscape(key)), "", nil, nil)
	if ignoreNotFound && statusOf(err) == http.StatusNotFound {
		return nil
	}
	return err
}

func (b *restBucket) GetPolicy(ctx context.Context) (*Policy, error) {
	var policy Policy
	if err := b.s.send(ctx, http.MethodGet, b.url("/iam?optionsRequestedPolicyVersion=3"), "", nil, &policy); err != nil {
		return nil, err
	}
	return &policy, nil
}

func (b *restBucket) SetPolicy(ctx context.Context, policy *Policy) error {
	return b.s.do(ctx, http.MethodPut, b.url("/iam"), policy, nil)
}

func (b *restBucket) Metadata(ctx context.Context) (map[string]any, error) {
	var metadata map[string]any
	if err := b.s.send(ctx, http.MethodGet, b.url(""), "", nil, &metadata); err != nil {
		return nil, err
	}
	return metadata, nil
}

func (b *restBucket) SetMetadata(ctx context.Context, patch map[string]any) error {
	return b.s.do(ctx, http.MethodPatch, b.url(""), patch, nil)
}

func (b *restBucket) Delete(ctx context.Context) error {
	return b.s.send(ctx, http.MethodDelete, b.url(""), "", nil, nil)
}
