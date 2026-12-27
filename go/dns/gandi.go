package dns

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"time"

	"github.com/elaous/cloudgear/go/internal/cloudgeargandiv1"
)

const (
	gandiAPI    = "https://api.gandi.net/v5/livedns"
	gandiMinTTL = 300
	gandiMaxTTL = 2_592_000
)

type gandiDriver struct {
	zone   string
	token  string
	api    string
	client *http.Client
}

func newGandiDriver(_ context.Context, zone string, options DriverOptions) (Driver, error) {
	return &gandiDriver{zone: zone, token: options.Token, api: gandiAPI, client: &http.Client{Timeout: 30 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}, nil
}

func (g *gandiDriver) Upsert(ctx context.Context, record Record) error {
	ttl := record.TTL
	if ttl == 0 {
		ttl = DefaultTTL
	}
	values := make([]string, len(record.Values))
	for i, v := range record.Values {
		values[i] = gandiFormat(record.Type, v)
	}
	res, err := g.call(ctx, http.MethodPut, record.Name, record.Type, map[string]any{
		"rrset_values": values,
		"rrset_ttl":    min(gandiMaxTTL, max(gandiMinTTL, ttl)),
	}, nil)
	if err != nil {
		return err
	}
	_, _ = io.Copy(io.Discard, res.Body)
	return res.Body.Close()
}

func (g *gandiDriver) Remove(ctx context.Context, name string, recordType RecordType) error {
	res, err := g.call(ctx, http.MethodDelete, name, recordType, nil, []int{404})
	if err != nil {
		return err
	}
	_, _ = io.Copy(io.Discard, res.Body)
	return res.Body.Close()
}

func (g *gandiDriver) Get(ctx context.Context, name string, recordType RecordType) (*Record, error) {
	res, err := g.call(ctx, http.MethodGet, name, recordType, nil, []int{404})
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode == 404 {
		return nil, nil
	}
	var body struct {
		Values []string `json:"rrset_values"`
		TTL    int      `json:"rrset_ttl"`
	}
	if err := json.NewDecoder(res.Body).Decode(&body); err != nil {
		return nil, err
	}
	return &Record{Name: name, Type: recordType, Values: body.Values, TTL: body.TTL}, nil
}

func (g *gandiDriver) authorization() (string, error) {
	token := g.token
	if token == "" {
		token = os.Getenv("GANDI_TOKEN")
	}
	if token != "" {
		return "Bearer " + token, nil
	}
	if key := os.Getenv("GANDI_API_KEY"); key != "" {
		return "Apikey " + key, nil
	}
	return "", errors.New("Gandi credentials missing: set GANDI_TOKEN (personal access token) or GANDI_API_KEY")
}

func (g *gandiDriver) call(ctx context.Context, method, name string, recordType RecordType, body any, tolerate []int) (*http.Response, error) {
	relative, err := RelativeName(name, g.zone)
	if err != nil {
		return nil, err
	}
	auth, err := g.authorization()
	if err != nil {
		return nil, err
	}
	path := fmt.Sprintf("/domains/%s/records/%s/%s", g.zone, relative, recordType)
	var reader io.Reader
	if body != nil {
		data, _ := json.Marshal(body)
		reader = bytes.NewReader(data)
	}
	req, err := http.NewRequestWithContext(ctx, method, g.api+path, reader)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", auth)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	res, err := g.client.Do(req)
	if err != nil {
		return nil, err
	}
	if res.StatusCode >= 200 && res.StatusCode < 300 {
		return res, nil
	}
	for _, status := range tolerate {
		if res.StatusCode == status {
			return res, nil
		}
	}
	defer res.Body.Close()
	text, _ := io.ReadAll(io.LimitReader(res.Body, 300))
	return nil, fmt.Errorf("Gandi %s %s failed: %d %s", method, path, res.StatusCode, text)
}

func gandiFormat(recordType RecordType, value string) string {
	return cloudgeargandiv1.GandiValue(string(recordType), value)
}
