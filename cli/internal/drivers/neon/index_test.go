package neon

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/elaous/cloudgear/cli/internal/apply"
	"github.com/elaous/cloudgear/cli/internal/jsonx"
	"github.com/elaous/cloudgear/cli/internal/plan"
	"github.com/elaous/cloudgear/cli/internal/state"
)

const secretURI = "postgres://owner:s3cr3t-password@ep-1.neon.tech/neondb"

type fakeProject struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	RegionID  string `json:"region_id"`
	PgVersion int    `json:"pg_version"`
}

type fakeNeon struct {
	mu       sync.Mutex
	projects []fakeProject
	calls    []string
	logs     []string
	pageSize int
	drivers  apply.Drivers
}

func newFake(t *testing.T, initial ...fakeProject) *fakeNeon {
	f := &fakeNeon{projects: initial, pageSize: 100}
	server := httptest.NewServer(http.HandlerFunc(f.handle))
	t.Cleanup(server.Close)
	f.drivers = NewDrivers(Deps{APIKey: "key-123", BaseURL: server.URL + "/api/v2", Log: func(m string) { f.logs = append(f.logs, m) }})
	return f
}

func (f *fakeNeon) handle(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, r.Method+" "+r.URL.RequestURI())
	reply := func(status int, body any) {
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(body)
	}
	if r.Header.Get("authorization") != "Bearer key-123" {
		reply(401, map[string]string{"message": "invalid token"})
		return
	}
	conn := []map[string]string{{"connection_uri": secretURI}}
	if r.URL.Path == "/api/v2/projects" && r.Method == "GET" {
		start, _ := strconv.Atoi(r.URL.Query().Get("cursor"))
		page := []fakeProject{}
		if start < len(f.projects) {
			page = f.projects[start:min(start+f.pageSize, len(f.projects))]
		}
		reply(200, map[string]any{"projects": page, "pagination": map[string]string{"cursor": strconv.Itoa(start + f.pageSize)}, "connection_uris": conn})
		return
	}
	if r.URL.Path == "/api/v2/projects" && r.Method == "POST" {
		var body struct {
			Project struct {
				Name      string `json:"name"`
				RegionID  string `json:"region_id"`
				PgVersion int    `json:"pg_version"`
			} `json:"project"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		p := fakeProject{ID: fmt.Sprintf("p-%d", len(f.projects)+1), Name: body.Project.Name, RegionID: "aws-us-east-2", PgVersion: 17}
		if body.Project.RegionID != "" {
			p.RegionID = body.Project.RegionID
		}
		if body.Project.PgVersion != 0 {
			p.PgVersion = body.Project.PgVersion
		}
		f.projects = append(f.projects, p)
		reply(201, map[string]any{"project": p, "connection_uris": conn})
		return
	}
	id := r.URL.Path[strings.LastIndex(r.URL.Path, "/")+1:]
	idx := -1
	for i, p := range f.projects {
		if p.ID == id {
			idx = i
		}
	}
	switch {
	case idx < 0:
		reply(404, map[string]string{"message": "project not found"})
	case r.Method == "GET":
		reply(200, map[string]any{"project": f.projects[idx], "connection_uris": conn})
	case r.Method == "DELETE":
		gone := f.projects[idx]
		f.projects = append(f.projects[:idx:idx], f.projects[idx+1:]...)
		reply(200, map[string]any{"project": gone})
	default:
		reply(500, map[string]string{"message": "unexpected"})
	}
}

func (f *fakeNeon) driver() apply.Driver { return f.drivers["@neon.Database"] }

func (f *fakeNeon) posted() bool {
	for _, c := range f.calls {
		if strings.HasPrefix(c, "POST") {
			return true
		}
	}
	return false
}

func desired(options map[string]string) plan.DesiredEntry {
	spec := jsonx.Object{}.Set("physical_name", jsonx.String("app")).Set("region", jsonx.String(""))
	if options != nil {
		var o jsonx.Object
		for _, k := range []string{"region", "pg_version", "allow_destroy"} {
			if v, ok := options[k]; ok {
				o = o.Set(k, jsonx.String(v))
			}
		}
		spec = spec.Set("options", o)
	}
	return plan.DesiredEntry{Kind: "resource", Type: "@neon.Database", Name: "db.app", PhysicalName: "app", Spec: spec}
}

func stored(d plan.DesiredEntry, out apply.Outputs) state.Entry {
	return state.Entry{Key: state.Key(d.Type, d.Name), Kind: d.Kind, Type: d.Type, Name: d.Name, PhysicalName: d.PhysicalName, Spec: d.Spec, Outputs: out}
}

func outputsMap(o apply.Outputs) map[string]string {
	m := map[string]string{}
	for _, member := range o {
		m[member.Key] = string(member.Value.(jsonx.String))
	}
	return m
}

func TestCreatesMissingProjectWithRegionAndVersion(t *testing.T) {
	f := newFake(t)
	out, err := f.driver().Create(context.Background(), desired(map[string]string{"region": "aws-eu-central-1", "pg_version": "16"}), nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(f.projects) != 1 || f.projects[0] != (fakeProject{"p-1", "app", "aws-eu-central-1", 16}) {
		t.Fatalf("projects = %+v", f.projects)
	}
	if len(out) != 3 || out[0].Key != "project_id" || out[1].Key != "region" || out[2].Key != "pg_version" {
		t.Fatalf("outputs = %v", out)
	}
	got := outputsMap(out)
	if got["project_id"] != "p-1" || got["region"] != "aws-eu-central-1" || got["pg_version"] != "16" {
		t.Fatalf("outputs = %v", got)
	}
	if len(f.logs) != 1 || f.logs[0] != "created Neon project app" {
		t.Fatalf("logs = %v", f.logs)
	}
}

func TestAdoptsExistingProject(t *testing.T) {
	f := newFake(t, fakeProject{"old", "app", "aws-us-east-1", 17})
	out, err := f.driver().Create(context.Background(), desired(map[string]string{"region": "aws-us-east-1"}), nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(f.projects) != 1 || f.posted() {
		t.Fatalf("created a second project: %v", f.calls)
	}
	if outputsMap(out)["project_id"] != "old" {
		t.Fatalf("outputs = %v", out)
	}
	if len(f.logs) != 1 || f.logs[0] != "adopted existing Neon project app" {
		t.Fatalf("logs = %v", f.logs)
	}
}

func TestRefusesToAdoptDifferentRegionOrVersion(t *testing.T) {
	f := newFake(t, fakeProject{"old", "app", "aws-us-east-1", 15})
	_, err := f.driver().Create(context.Background(), desired(map[string]string{"pg_version": "17"}), nil)
	if err == nil || !strings.Contains(err.Error(), "Postgres is 15, not 17") {
		t.Fatalf("err = %v", err)
	}
	_, err = f.driver().Create(context.Background(), desired(map[string]string{"region": "aws-eu-central-1"}), nil)
	if err == nil || !strings.Contains(err.Error(), "region is aws-us-east-1, not aws-eu-central-1") {
		t.Fatalf("err = %v", err)
	}
}

func TestDuplicateNamesRefusedAndPagedLookup(t *testing.T) {
	dupes := newFake(t, fakeProject{"a", "app", "aws-us-east-1", 17}, fakeProject{"b", "app", "aws-us-east-1", 17})
	_, err := dupes.driver().Create(context.Background(), desired(nil), nil)
	if err == nil || !strings.Contains(err.Error(), `2 Neon projects are named "app"`) {
		t.Fatalf("err = %v", err)
	}

	var many []fakeProject
	for i := 0; i < 5; i++ {
		name := fmt.Sprintf("other-%d", i)
		if i == 4 {
			name = "app"
		}
		many = append(many, fakeProject{fmt.Sprintf("p%d", i), name, "aws-us-east-1", 17})
	}
	paged := newFake(t, many...)
	paged.pageSize = 2
	out, err := paged.driver().Create(context.Background(), desired(nil), nil)
	if err != nil {
		t.Fatal(err)
	}
	if outputsMap(out)["project_id"] != "p4" || len(paged.projects) != 5 {
		t.Fatalf("outputs = %v, projects = %d", out, len(paged.projects))
	}
}

func TestUpdateRejectsImmutableChange(t *testing.T) {
	f := newFake(t)
	d := desired(map[string]string{"pg_version": "16"})
	out, err := f.driver().Create(context.Background(), d, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.driver().Update(context.Background(), d, stored(d, out), nil, nil); err != nil {
		t.Fatal(err)
	}
	changed := desired(map[string]string{"pg_version": "17"})
	_, err = f.driver().Update(context.Background(), changed, stored(d, out), nil, nil)
	if err == nil || !strings.Contains(err.Error(), "Postgres is 16, not 17; Neon cannot change that in place") {
		t.Fatalf("err = %v", err)
	}
	if len(f.projects) != 1 {
		t.Fatalf("projects = %v", f.projects)
	}
}

func TestUpdateFallsBackToNameWhenIDIsGone(t *testing.T) {
	f := newFake(t, fakeProject{"new-id", "app", "aws-us-east-1", 17})
	d := desired(nil)
	out, err := f.driver().Update(context.Background(), d, stored(d, apply.Out("project_id", "stale")), nil, nil)
	if err != nil || outputsMap(out)["project_id"] != "new-id" {
		t.Fatalf("out = %v, err = %v", out, err)
	}
	empty := newFake(t)
	_, err = empty.driver().Update(context.Background(), d, stored(d, apply.Out("project_id", "stale")), nil, nil)
	if err == nil || !strings.Contains(err.Error(), `Neon project "app" no longer exists`) {
		t.Fatalf("err = %v", err)
	}
}

func TestNeverLogsOrStoresConnectionURI(t *testing.T) {
	f := newFake(t)
	out, err := f.driver().Create(context.Background(), desired(nil), nil)
	if err != nil {
		t.Fatal(err)
	}
	all := jsonx.Marshal(out) + strings.Join(f.logs, "\n")
	if strings.Contains(all, "s3cr3t") || strings.Contains(all, "postgres://") {
		t.Fatalf("leaked: %s", all)
	}
}

func TestProtectAndDelete(t *testing.T) {
	f := newFake(t)
	guarded := desired(nil)
	out, _ := f.driver().Create(context.Background(), guarded, nil)
	protector := f.driver().(apply.Protector)
	reason := protector.Protect(stored(guarded, out))
	if !strings.Contains(reason, `Refusing to delete Neon project "app"`) {
		t.Fatalf("reason = %q", reason)
	}
	if err := f.driver().Delete(context.Background(), stored(guarded, out), nil); err == nil || err.Error() != reason {
		t.Fatalf("err = %v", err)
	}
	if len(f.projects) != 1 {
		t.Fatal("deleted a protected project")
	}

	open := desired(map[string]string{"allow_destroy": "true"})
	if protector.Protect(stored(open, out)) != "" {
		t.Fatal("allow_destroy should lift the refusal")
	}
	if err := f.driver().Delete(context.Background(), stored(open, out), nil); err != nil {
		t.Fatal(err)
	}
	if len(f.projects) != 0 || f.logs[len(f.logs)-1] != "deleted Neon project app" {
		t.Fatalf("projects = %v, logs = %v", f.projects, f.logs)
	}
}

func TestDeleteToleratesMissingProjectAndLooksUpByName(t *testing.T) {
	f := newFake(t)
	open := desired(map[string]string{"allow_destroy": "true"})
	if err := f.driver().Delete(context.Background(), stored(open, apply.Out("project_id", "gone")), nil); err != nil {
		t.Fatal(err)
	}
	f.projects = []fakeProject{{"x", "app", "aws-us-east-1", 17}}
	if err := f.driver().Delete(context.Background(), stored(open, nil), nil); err != nil {
		t.Fatal(err)
	}
	if len(f.projects) != 0 {
		t.Fatalf("projects = %v", f.projects)
	}
}

func TestAPIErrorsNameCallAndStatusButNotKey(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(401)
		_, _ = w.Write([]byte(`{"message":"invalid token"}`))
	}))
	defer server.Close()
	drivers := NewDrivers(Deps{APIKey: "key-123", BaseURL: server.URL})
	_, err := drivers["@neon.Database"].Create(context.Background(), desired(nil), nil)
	if err == nil || err.Error() != "Neon API GET /projects failed: 401 invalid token" {
		t.Fatalf("err = %v", err)
	}
}

func TestAPIKey(t *testing.T) {
	env := func(v string) func(string) string { return func(string) string { return v } }
	for _, v := range []string{"", "  "} {
		if _, err := APIKey(env(v)); err == nil || !strings.Contains(err.Error(), "Set NEON_API_KEY") {
			t.Fatalf("%q: err = %v", v, err)
		}
	}
	if key, err := APIKey(env(" abc ")); err != nil || key != "abc" {
		t.Fatalf("key = %q, err = %v", key, err)
	}
}

func TestCreateRejectsUnreadableBody(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			_, _ = w.Write([]byte(`{"projects":[]}`))
			return
		}
		_, _ = w.Write([]byte("<html>"))
	}))
	defer server.Close()
	drivers := NewDrivers(Deps{APIKey: "k", BaseURL: server.URL, HTTPClient: server.Client(), Log: func(string) {}})
	_, err := drivers["@neon.Database"].Create(context.Background(), desired(nil), nil)
	if err == nil || !strings.Contains(err.Error(), "unreadable body") {
		t.Fatalf("err = %v", err)
	}
}
