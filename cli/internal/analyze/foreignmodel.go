package analyze

import (
	"fmt"

	"github.com/elaous/cloudgear/cli/internal/analyze/callgraph"
)

// foreignSetup is what a front end for a language with prebuilt artifacts reads from the project; the shared
// derivation turns it into the model.
type foreignSetup struct {
	Provider   string
	Blobs      []*foreignBlob
	Secrets    []*foreignSecretStore
	Routes     []foreignRoute
	Uses       []*foreignBlobUse
	SecretUses []foreignSecretUse
	// Calls name a *foreignBlob as Subject.
	Calls    []callgraph.Call
	Warnings []string
	// RouterFile and RouterLine say where the router is declared.
	RouterFile string
	RouterLine int
	// NameHint names the option that sets a route name, for the message about a name used twice.
	NameHint string
}

type foreignBlob struct {
	At, File            string
	Line                int
	Provider, URI, Path string
	Region              string
	HasRegion           bool
}

type foreignSecretStore struct{ At, Provider, Service, Region, KMSKey string }

type foreignSchedule struct {
	At, Expression string
	Query          [][2]string
}

type foreignEvent struct{ At, Type string }

type foreignRoute struct {
	At, Method, Path, Name string
	Public                 bool
	Schedules              []foreignSchedule
	Events                 []foreignEvent
}

type foreignBlobUse struct {
	Blob                  *foreignBlob
	Accesses              []string
	WidenedAt, WidenedHow string
}

type foreignSecretUse struct {
	Store          *foreignSecretStore
	Path, At, Name string
}

func foreignStores(model *Model, setup *foreignSetup) (map[*foreignBlob]*Store, error) {
	out := map[*foreignBlob]*Store{}
	for _, b := range setup.Blobs {
		d := &BlobDecl{At: b.At, URI: b.URI, StorePath: b.Path, Provider: b.Provider, Region: b.Region, HasRegion: b.HasRegion}
		name, err := d.validate()
		if err != nil {
			return nil, fmt.Errorf("%s: %s", b.At, err)
		}
		if b.HasRegion {
			if err := checkRegion(b.At+": BlobStore", b.Provider, b.Region); err != nil {
				return nil, err
			}
		}
		path, err := normalizeBlobPath(b.Path)
		if err != nil {
			return nil, fmt.Errorf("%s: %s", b.At, err)
		}
		resource, err := model.addResource(b.At, &Resource{Name: name, Provider: b.Provider, Region: b.Region, HasRegion: b.HasRegion, File: b.File, Line: b.Line})
		if err != nil {
			return nil, err
		}
		out[b] = &Store{Resource: resource, Path: path}
	}
	return out, nil
}

func checkRegion(at, provider, region string) error {
	if envReferenceSyntax.MatchString(region) {
		return nil
	}
	if provider == "gcp" {
		if !gcpRegion.MatchString(region) {
			return fmt.Errorf(`%s: "%s" is not a GCP region such as "us-central1"`, at, region)
		}
	} else if !awsRegion.MatchString(region) {
		return fmt.Errorf(`%s: "%s" is not an AWS region such as "eu-west-1"`, at, region)
	}
	return nil
}

func foreignRoutes(model *Model, fn *Function, setup *foreignSetup) error {
	names := map[string]string{}
	var defaultBus *Bus
	for _, r := range setup.Routes {
		key := r.Method + " " + r.Path
		for _, existing := range fn.Routes {
			if existing.Method == r.Method && existing.Path == r.Path {
				return fmt.Errorf(`%s: route "%s" is registered twice`, r.At, key)
			}
		}
		name := r.Name
		if name == "" {
			name = key
		}
		if clash, ok := names[name]; ok {
			return fmt.Errorf(`%s: route name "%s" is already used by %s; pass %s to tell them apart`, r.At, name, clash, setup.NameHint)
		}
		names[name] = key
		if _, seen := model.publicOf[key]; !seen {
			model.publicOrder = append(model.publicOrder, key)
		}
		model.publicOf[key] = r.Public
		fn.Routes = append(fn.Routes, Route{r.Method, r.Path, name})
		for _, s := range r.Schedules {
			schedule, err := foreignScheduleOf(s)
			if err != nil {
				return err
			}
			addSchedules(fn, []Schedule{schedule})
		}
		for _, e := range r.Events {
			d := &TriggerDecl{At: e.At, Type: e.Type}
			if err := d.validate(); err != nil {
				return err
			}
			if defaultBus == nil {
				defaultBus = &Bus{Name: "default", File: setup.RouterFile, Line: setup.RouterLine}
				model.Buses = append(model.Buses, defaultBus)
			}
			addEvents(fn, []EventTrigger{{Bus: "default", Type: e.Type}})
		}
	}
	return nil
}

func foreignScheduleOf(s foreignSchedule) (Schedule, error) {
	d := &ScheduleDecl{Cron: &CronDecl{At: s.At, Text: s.Expression}}
	for _, kv := range s.Query {
		name, value := kv[0], kv[1]
		if name == "" || !queryName.MatchString(name) || !queryValue.MatchString(value) || name == "__proto__" {
			return Schedule{}, fmt.Errorf("%s: query %s=%s may only use letters, digits and _ . : / -", s.At, name, value)
		}
		for _, existing := range d.Query {
			if existing.Key == name {
				return Schedule{}, fmt.Errorf("%s: query %s is given twice", s.At, name)
			}
		}
		d.Query = append(d.Query, Option{name, value})
	}
	return d.validate()
}

func foreignUses(model *Model, fn *Function, setup *foreignSetup, stores map[*foreignBlob]*Store) error {
	for _, u := range setup.Uses {
		store := stores[u.Blob]
		accesses := append([]string{}, u.Accesses...)
		if u.WidenedAt != "" {
			accesses = append([]string{}, allAccess...)
			model.Warnings = append(model.Warnings, fmt.Sprintf(`%s: BlobStore "%s" %s; granting every operation on it`, u.WidenedAt, store.Resource.Name, u.WidenedHow))
			model.Notices = append(model.Notices, fmt.Sprintf(`%s: BlobStore "%s" %s; calls made through it are not counted`, u.WidenedAt, store.Resource.Name, u.WidenedHow))
		}
		fn.Uses = append(fn.Uses, Use{Resource: store.Resource.Name, Path: store.Path, Accesses: accesses})
	}
	for _, s := range setup.Secrets {
		d := &SecretDecl{At: s.At, Provider: s.Provider, Service: s.Service}
		if d.Service == "" {
			d.Service = "ssm"
		}
		if err := d.checkProvider(); err != nil {
			return err
		}
		if err := d.checkService(); err != nil {
			return err
		}
		if s.Region != "" {
			if err := checkRegion(s.At+": SecretStore", s.Provider, s.Region); err != nil {
				return err
			}
		}
	}
	var bindings []SecretBinding
	for _, u := range setup.SecretUses {
		prefix, _, err := parseSecretPath(u.Path)
		if err != nil {
			return fmt.Errorf("%s: %s", u.At, err)
		}
		if !secretSegment.MatchString(u.Name) {
			return fmt.Errorf(`%s: Invalid secret name "%s": use letters, digits, "_", "." and "-"`, u.At, u.Name)
		}
		service := u.Store.Service
		if service == "" {
			service = "ssm"
		}
		bindings = append(bindings, SecretBinding{Provider: "aws", Service: service, Region: u.Store.Region, KMSKey: u.Store.KMSKey, Path: prefix, Name: u.Name})
	}
	fn.Secrets = uniqueSecrets(bindings)
	fn.Calls = storeCalls(setup.Calls, func(c callgraph.Call) string {
		if b, ok := c.Subject.(*foreignBlob); ok && stores[b] != nil {
			return stores[b].Resource.Name
		}
		return ""
	})
	return nil
}
