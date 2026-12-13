// Package neon deploys @neon.Database resources through the Neon API.
package neon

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

	"github.com/elaous/cloudgear/cli/internal/apply"
	"github.com/elaous/cloudgear/cli/internal/jsonx"
	"github.com/elaous/cloudgear/cli/internal/plan"
	"github.com/elaous/cloudgear/cli/internal/state"
)

const (
	baseURL  = "https://console.neon.tech/api/v2"
	pageSize = 100
	maxPages = 100
	maxBody  = 8 << 20

	requestTimeout = 60 * time.Second
)

func init() {
	apply.Register("neon", func(_ context.Context, env apply.Env) (apply.Drivers, error) {
		key, err := APIKey(os.Getenv)
		if err != nil {
			return nil, err
		}
		return NewDrivers(Deps{APIKey: key, Log: env.Log}), nil
	})
}

// Deps configures the drivers; empty fields use the real API.
type Deps struct {
	APIKey     string
	HTTPClient *http.Client
	BaseURL    string
	Log        func(string)
}

// APIKey reads NEON_API_KEY through getenv.
func APIKey(getenv func(string) string) (string, error) {
	key := strings.TrimSpace(getenv("NEON_API_KEY"))
	if key == "" {
		return "", errors.New("Set NEON_API_KEY to deploy Neon databases (a personal API key from the Neon console); cloudgear does not store it")
	}
	return key, nil
}

type project struct {
	ID        string  `json:"id"`
	Name      string  `json:"name"`
	RegionID  string  `json:"region_id"`
	PgVersion float64 `json:"pg_version"`
}

func (p project) version() string { return strconv.FormatFloat(p.PgVersion, 'f', -1, 64) }

type apiError struct {
	status  int
	message string
}

func (e *apiError) Error() string { return e.message }

type client struct {
	deps Deps
	http *http.Client
}

// Only project fields are decoded; connection URIs stay unread.
func (c *client) request(ctx context.Context, method, path string, body any, out any) error {
	base := c.deps.BaseURL
	if base == "" {
		base = baseURL
	}
	var reader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return err
		}
		reader = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, base+path, reader)
	if err != nil {
		return err
	}
	req.Header.Set("authorization", "Bearer "+c.deps.APIKey)
	req.Header.Set("accept", "application/json")
	if body != nil {
		req.Header.Set("content-type", "application/json")
	}
	res, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	text, err := io.ReadAll(io.LimitReader(res.Body, maxBody+1))
	if err != nil {
		return err
	}
	if len(text) > maxBody {
		return fmt.Errorf("Neon API %s %s returned more than %d bytes", method, path, maxBody)
	}
	if res.StatusCode < 200 || res.StatusCode > 299 {
		var parsed struct {
			Message any `json:"message"`
		}
		_ = json.Unmarshal(text, &parsed)
		detail, ok := parsed.Message.(string)
		if !ok {
			detail = http.StatusText(res.StatusCode)
		}
		shown, _, _ := strings.Cut(path, "?")
		return &apiError{res.StatusCode, fmt.Sprintf("Neon API %s %s failed: %d %s", method, shown, res.StatusCode, detail)}
	}
	if out != nil && len(text) > 0 {
		if err := json.Unmarshal(text, out); err != nil {
			return fmt.Errorf("Neon API %s %s returned an unreadable body: %w", method, path, err)
		}
	}
	return nil
}

func (c *client) findByName(ctx context.Context, name string) (*project, error) {
	var matches []project
	cursor := ""
	seen := map[string]bool{}
	for pages := 0; ; pages++ {
		if pages == maxPages {
			return nil, fmt.Errorf("Neon project listing exceeded %d pages", maxPages)
		}
		path := fmt.Sprintf("/projects?limit=%d", pageSize)
		if cursor != "" {
			path += "&cursor=" + url.QueryEscape(cursor)
		}
		var page struct {
			Projects   []project `json:"projects"`
			Pagination struct {
				Cursor string `json:"cursor"`
			} `json:"pagination"`
		}
		if err := c.request(ctx, "GET", path, nil, &page); err != nil {
			return nil, err
		}
		for _, p := range page.Projects {
			if p.Name == name {
				matches = append(matches, p)
			}
		}
		cursor = ""
		if len(page.Projects) > 0 {
			cursor = page.Pagination.Cursor
		}
		if cursor == "" {
			break
		}
		if seen[cursor] {
			return nil, errors.New("Neon project listing repeated a page cursor")
		}
		seen[cursor] = true
	}
	if len(matches) > 1 {
		return nil, fmt.Errorf(`%d Neon projects are named "%s"; rename or delete the extras so cloudgear knows which one to manage`, len(matches), name)
	}
	if len(matches) == 0 {
		return nil, nil
	}
	return &matches[0], nil
}

func (c *client) get(ctx context.Context, id string) (*project, error) {
	var res struct {
		Project *project `json:"project"`
	}
	if err := c.request(ctx, "GET", "/projects/"+url.PathEscape(id), nil, &res); err != nil {
		var api *apiError
		if errors.As(err, &api) && api.status == 404 {
			return nil, nil
		}
		return nil, err
	}
	return res.Project, nil
}

func (c *client) create(ctx context.Context, name string, w wanted) (project, error) {
	spec := map[string]any{"name": name}
	if w.region != "" {
		spec["region_id"] = w.region
	}
	if w.version != "" {
		if n, err := strconv.ParseFloat(w.version, 64); err == nil {
			spec["pg_version"] = n
		} else {
			spec["pg_version"] = nil
		}
	}
	var res struct {
		Project project `json:"project"`
	}
	err := c.request(ctx, "POST", "/projects", map[string]any{"project": spec}, &res)
	return res.Project, err
}

func (c *client) remove(ctx context.Context, id string) error {
	err := c.request(ctx, "DELETE", "/projects/"+url.PathEscape(id), nil, nil)
	var api *apiError
	if errors.As(err, &api) && api.status == 404 {
		return nil
	}
	return err
}

type wanted struct{ region, version string }

func optionString(obj jsonx.Object, key string) string {
	options, _ := obj.MustGet("options").(jsonx.Object)
	s, _ := options.MustGet(key).(jsonx.String)
	return string(s)
}

func wantedOf(entry plan.DesiredEntry) wanted {
	return wanted{region: optionString(entry.Spec, "region"), version: optionString(entry.Spec, "pg_version")}
}

func outputsOf(p project) apply.Outputs {
	return apply.Out("project_id", p.ID, "region", p.RegionID, "pg_version", p.version())
}

// differences lists mismatches Neon cannot fix in place.
func differences(p project, w wanted) []string {
	var found []string
	if w.region != "" && p.RegionID != w.region {
		found = append(found, fmt.Sprintf("region is %s, not %s", p.RegionID, w.region))
	}
	if w.version != "" && p.version() != w.version {
		found = append(found, fmt.Sprintf("Postgres is %s, not %s", p.version(), w.version))
	}
	return found
}

type database struct {
	api *client
	log func(string)
}

// NewDrivers returns the drivers of the neon provider.
func NewDrivers(deps Deps) apply.Drivers {
	httpClient := deps.HTTPClient
	if httpClient == nil {
		httpClient = &http.Client{Timeout: requestTimeout}
	}
	log := deps.Log
	if log == nil {
		log = func(string) {}
	}
	return apply.Drivers{"@neon.Database": &database{api: &client{deps: deps, http: httpClient}, log: log}}
}

// Create refuses a same-named project; cloudgear import adopts it.
func (d *database) Create(ctx context.Context, entry plan.DesiredEntry, _ apply.DriverContext) (apply.Outputs, error) {
	want := wantedOf(entry)
	existing, err := d.api.findByName(ctx, entry.PhysicalName)
	if err != nil {
		return nil, err
	}
	if existing != nil {
		return nil, fmt.Errorf("A Neon project named \"%s\" exists that cloudgear did not create (or whose create response was lost); run `cloudgear import` to adopt it, or use another name", entry.PhysicalName)
	}
	created, err := d.api.create(ctx, entry.PhysicalName, want)
	if err != nil {
		return nil, err
	}
	d.log("created Neon project " + entry.PhysicalName)
	return outputsOf(created), nil
}

func outputString(o jsonx.Object, key string) string {
	s, _ := o.MustGet(key).(jsonx.String)
	return string(s)
}

func (d *database) Update(ctx context.Context, entry plan.DesiredEntry, current state.Entry, _ []string, _ apply.DriverContext) (apply.Outputs, error) {
	var live *project
	if id := outputString(current.Outputs, "project_id"); id != "" {
		var err error
		if live, err = d.api.get(ctx, id); err != nil {
			return nil, err
		}
	}
	if live == nil {
		var err error
		if live, err = d.api.findByName(ctx, entry.PhysicalName); err != nil {
			return nil, err
		}
	}
	if live == nil {
		return nil, fmt.Errorf(`Neon project "%s" no longer exists; remove it from the state or re-create it`, entry.PhysicalName)
	}
	if problems := differences(*live, wantedOf(entry)); len(problems) > 0 {
		return nil, fmt.Errorf(`Neon project "%s": %s; Neon cannot change that in place, so migrate the data by hand and use a new name`, entry.PhysicalName, strings.Join(problems, " and "))
	}
	return outputsOf(*live), nil
}

// Protect refuses deletes unless allow_destroy is set.
func (d *database) Protect(current state.Entry) string {
	if optionString(current.Spec, "allow_destroy") == "true" {
		return ""
	}
	return fmt.Sprintf(`Refusing to delete Neon project "%s": it holds data. Declare it with allowDestroy: true, apply, then remove it.`, current.PhysicalName)
}

func (d *database) Delete(ctx context.Context, current state.Entry, _ apply.DriverContext) error {
	if reason := d.Protect(current); reason != "" {
		return errors.New(reason)
	}
	id := outputString(current.Outputs, "project_id")
	if id == "" {
		found, err := d.api.findByName(ctx, current.PhysicalName)
		if err != nil {
			return err
		}
		if found != nil {
			id = found.ID
		}
	}
	if id != "" {
		if err := d.api.remove(ctx, id); err != nil {
			return err
		}
	}
	d.log("deleted Neon project " + current.PhysicalName)
	return nil
}
