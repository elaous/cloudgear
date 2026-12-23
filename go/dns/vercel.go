package dns

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

const (
	vercelAPI      = "https://api.vercel.com"
	vercelMinTTL   = 60
	vercelMaxTTL   = 2_147_483_647
	vercelPageSize = 100
	vercelMaxPages = 100
	vercelMaxBody  = 4 << 20
	vercelTimeout  = 30 * time.Second
)

type vercelDriver struct {
	zone   string
	token  string
	api    string
	client *http.Client
}

type vercelRecord struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Type  string `json:"type"`
	Value string `json:"value"`
	TTL   *int   `json:"ttl"`
}

func newVercelDriver(_ context.Context, zone string, options DriverOptions) (Driver, error) {
	return &vercelDriver{zone: zone, token: options.Token, api: vercelAPI, client: &http.Client{
		Timeout:       vercelTimeout,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}, nil
}

// One record per value; reconcile by id.
func (v *vercelDriver) Upsert(ctx context.Context, record Record) error {
	wanted, err := vercelDistinct(record.Type, record.Values)
	if err != nil {
		return err
	}
	if len(wanted) == 0 {
		return fmt.Errorf("Vercel needs at least one value for %s %s", record.Type, record.Name)
	}
	ttl := record.TTL
	if ttl == 0 {
		ttl = DefaultTTL
	}
	ttl = min(vercelMaxTTL, max(vercelMinTTL, ttl))
	name, err := vercelRecordName(record.Name, v.zone)
	if err != nil {
		return err
	}
	spare, err := v.matching(ctx, name, record.Type)
	if err != nil {
		return err
	}
	var unmatched []string
	for _, value := range wanted {
		at := -1
		for i, r := range spare {
			if vercelKey(record.Type, r.Value) == vercelKey(record.Type, value) {
				at = i
				break
			}
		}
		if at < 0 {
			unmatched = append(unmatched, value)
			continue
		}
		found := spare[at]
		spare = append(spare[:at], spare[at+1:]...)
		if found.TTL != nil && *found.TTL != ttl {
			if err := v.send(ctx, http.MethodPatch, "/v1/domains/records/"+url.PathEscape(found.ID), nil, map[string]any{"value": found.Value, "ttl": ttl}, nil, nil); err != nil {
				return err
			}
		}
	}
	for _, value := range unmatched {
		if len(spare) > 0 {
			reused := spare[0]
			spare = spare[1:]
			if err := v.send(ctx, http.MethodPatch, "/v1/domains/records/"+url.PathEscape(reused.ID), nil, map[string]any{"value": value, "ttl": ttl}, nil, nil); err != nil {
				return err
			}
			continue
		}
		body := map[string]any{"type": string(record.Type), "name": name, "value": value, "ttl": ttl}
		if err := v.send(ctx, http.MethodPost, "/v2/domains/"+url.PathEscape(v.zone)+"/records", nil, body, nil, nil); err != nil {
			return err
		}
	}
	for _, extra := range spare {
		if err := v.delete(ctx, extra.ID); err != nil {
			return err
		}
	}
	return nil
}

func (v *vercelDriver) Remove(ctx context.Context, name string, recordType RecordType) error {
	target, err := vercelRecordName(name, v.zone)
	if err != nil {
		return err
	}
	found, err := v.matching(ctx, target, recordType)
	if err != nil {
		return err
	}
	for _, r := range found {
		if err := v.delete(ctx, r.ID); err != nil {
			return err
		}
	}
	return nil
}

func (v *vercelDriver) Get(ctx context.Context, name string, recordType RecordType) (*Record, error) {
	target, err := vercelRecordName(name, v.zone)
	if err != nil {
		return nil, err
	}
	found, err := v.matching(ctx, target, recordType)
	if err != nil || len(found) == 0 {
		return nil, err
	}
	record := &Record{Name: name, Type: recordType}
	for _, r := range found {
		record.Values = append(record.Values, r.Value)
	}
	if found[0].TTL != nil {
		record.TTL = *found[0].TTL
	}
	return record, nil
}

func (v *vercelDriver) delete(ctx context.Context, id string) error {
	return v.send(ctx, http.MethodDelete, "/v2/domains/"+url.PathEscape(v.zone)+"/records/"+url.PathEscape(id), nil, nil, []int{404}, nil)
}

func (v *vercelDriver) matching(ctx context.Context, name string, recordType RecordType) ([]vercelRecord, error) {
	all, err := v.list(ctx)
	if err != nil {
		return nil, err
	}
	var found []vercelRecord
	for _, r := range all {
		if r.Type == string(recordType) && r.Name == name {
			found = append(found, r)
		}
	}
	return found, nil
}

func (v *vercelDriver) list(ctx context.Context) ([]vercelRecord, error) {
	path := "/v5/domains/" + url.PathEscape(v.zone) + "/records"
	var all []vercelRecord
	until := ""
	for page := 0; page < vercelMaxPages; page++ {
		query := url.Values{"limit": {strconv.Itoa(vercelPageSize)}}
		if until != "" {
			query.Set("until", until)
		}
		var body struct {
			Records    *[]vercelRecord `json:"records"`
			Pagination struct {
				Next *json.Number `json:"next"`
			} `json:"pagination"`
		}
		if err := v.send(ctx, http.MethodGet, path, query, nil, nil, &body); err != nil {
			return nil, err
		}
		if body.Records == nil {
			return nil, fmt.Errorf("Vercel GET %s failed: unexpected response", path)
		}
		for _, r := range *body.Records {
			if r.Name == "@" {
				r.Name = ""
			}
			r.Name = strings.ToLower(r.Name)
			all = append(all, r)
		}
		if body.Pagination.Next == nil {
			return all, nil
		}
		next := body.Pagination.Next.String()
		if next == until {
			return nil, fmt.Errorf("Vercel GET %s failed: pagination did not advance", path)
		}
		until = next
	}
	return nil, fmt.Errorf("Vercel GET %s failed: more than %d pages of records", path, vercelMaxPages)
}

func (v *vercelDriver) authorization() (string, error) {
	token := v.token
	if token == "" {
		token = os.Getenv("VERCEL_TOKEN")
	}
	if token == "" {
		return "", errors.New("Vercel credentials missing: set VERCEL_TOKEN (access token)")
	}
	return "Bearer " + token, nil
}

func (v *vercelDriver) send(ctx context.Context, method, path string, query url.Values, body any, tolerate []int, out any) error {
	if query == nil {
		query = url.Values{}
	}
	if teamID := os.Getenv("VERCEL_TEAM_ID"); teamID != "" {
		query.Set("teamId", teamID)
	} else if slug := os.Getenv("VERCEL_TEAM_SLUG"); slug != "" {
		query.Set("slug", slug)
	}
	auth, err := v.authorization()
	if err != nil {
		return err
	}
	target := v.api + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	var reader io.Reader
	if body != nil {
		data, _ := json.Marshal(body)
		reader = bytes.NewReader(data)
	}
	req, err := http.NewRequestWithContext(ctx, method, target, reader)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", auth)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	res, err := v.client.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	ok := res.StatusCode >= 200 && res.StatusCode < 300
	for _, status := range tolerate {
		if res.StatusCode == status {
			ok = true
		}
	}
	if !ok {
		text, _ := io.ReadAll(io.LimitReader(res.Body, 300))
		return fmt.Errorf("Vercel %s %s failed: %d %s", method, path, res.StatusCode, text)
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, vercelMaxBody+1))
	if err != nil {
		return err
	}
	if len(data) > vercelMaxBody {
		return errors.New("Vercel response is too large")
	}
	if out != nil && res.StatusCode < 300 {
		if err := json.Unmarshal(data, out); err != nil {
			return fmt.Errorf("Vercel %s %s failed: unexpected response", method, path)
		}
	}
	return nil
}

// Apex is "", otherwise relative to the zone.
func vercelRecordName(name, zone string) (string, error) {
	relative, err := RelativeName(name, zone)
	if relative == "@" {
		return "", err
	}
	return relative, err
}

func vercelDistinct(recordType RecordType, values []string) ([]string, error) {
	seen := map[string]bool{}
	var out []string
	for _, raw := range values {
		if recordType == TXT {
			if err := vercelRefuseSegments(raw); err != nil {
				return nil, err
			}
		}
		value := vercelFormat(recordType, raw)
		key := vercelKey(recordType, value)
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, value)
	}
	return out, nil
}

// A TXT value of several quoted segments cannot be joined reliably.
func vercelRefuseSegments(value string) error {
	if len(value) < 2 || !strings.HasPrefix(value, `"`) || !strings.HasSuffix(value, `"`) {
		return nil
	}
	inner := value[1 : len(value)-1]
	for i := 0; i < len(inner); i++ {
		if inner[i] == '\\' {
			i++
		} else if inner[i] == '"' {
			return errors.New("Vercel cannot store a TXT value of several quoted segments; give one string")
		}
	}
	return nil
}

func vercelFormat(recordType RecordType, value string) string {
	switch recordType {
	case CNAME:
		return withTrailingDot(value)
	case TXT:
		return vercelUnquoteTXT(value)
	}
	return value
}

func vercelKey(recordType RecordType, value string) string {
	if recordType == TXT {
		return vercelUnquoteTXT(value)
	}
	return strings.TrimSuffix(strings.ToLower(strings.TrimSpace(value)), ".")
}

// Vercel stores TXT text unquoted.
func vercelUnquoteTXT(value string) string {
	if len(value) >= 2 && strings.HasPrefix(value, `"`) && strings.HasSuffix(value, `"`) {
		return strings.ReplaceAll(value[1:len(value)-1], `\"`, `"`)
	}
	return value
}
