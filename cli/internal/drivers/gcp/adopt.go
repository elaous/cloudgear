package gcp

import (
	"context"
	"fmt"
	"net/http"

	"github.com/elaous/cloudgear/cli/internal/apply"
	"github.com/elaous/cloudgear/cli/internal/drivers/sitesync"
	"github.com/elaous/cloudgear/cli/internal/plan"
)

var (
	_ apply.Adopter = (*gcsDriver)(nil)
	_ apply.Adopter = (*functionDriver)(nil)
)

// Adopt is read only; the function is recorded without its spec, so the next plan updates it to match the config.
func (d *functionDriver) Adopt(ctx context.Context, entry plan.DesiredEntry, _ apply.DriverContext, _ apply.AdoptHint) (*apply.Adopted, error) {
	id := entry.PhysicalName
	project, err := d.projectFor(ctx, entry.Spec, id)
	if err != nil {
		return nil, err
	}
	name, err := d.nameOf(project, id)
	if err != nil {
		return nil, err
	}
	live, err := d.inspect(ctx, name)
	if err != nil || live == nil {
		return nil, err
	}
	if live.State != "ACTIVE" {
		detail := ""
		if live.Messages != "" {
			detail = ": " + live.Messages
		}
		return nil, fmt.Errorf("Function %s is %s%s", name, live.State, detail)
	}
	region, err := d.region()
	if err != nil {
		return nil, err
	}
	account := live.Email
	if account == "" {
		account = "(default)"
	}
	return &apply.Adopted{
		Outputs: apply.Out("name", name, "url", live.URL, "project", project, "region", region, "service_account", live.Email, "service_account_created", "false"),
		Notes:   []string{fmt.Sprintf("its code and settings are replaced by the config, and its environment variables not in the config are removed; it keeps its service account %s", account)},
	}, nil
}

// Adopt records an existing bucket; buckets are never changed.
func (d *gcsDriver) Adopt(ctx context.Context, entry plan.DesiredEntry, _ apply.DriverContext, _ apply.AdoptHint) (*apply.Adopted, error) {
	project, err := d.projectFor(ctx, entry.Spec, entry.PhysicalName)
	if err != nil {
		return nil, err
	}
	metadata, err := d.deps.Storage(project).Bucket(entry.PhysicalName).Metadata(ctx)
	switch statusOf(err) {
	case 0:
		if err != nil {
			return nil, err
		}
	case http.StatusNotFound:
		return nil, nil
	case http.StatusForbidden:
		return nil, fmt.Errorf(`bucket "%s" exists but these credentials cannot read it (it may belong to another project)`, entry.PhysicalName)
	default:
		return nil, err
	}
	options := optionsOf(entry.Spec)
	settings, err := sitesync.SettingsOf(options)
	if err != nil {
		return nil, err
	}
	var notes []string
	if settings.HasAny() {
		notes = append(notes, "its website and CORS settings are not applied: cloudgear never changes an imported bucket")
	}
	if options["site_dir"] != "" {
		notes = append(notes, "its site files are not uploaded: cloudgear never changes an imported bucket")
	}
	location, _ := metadata["location"].(string)
	return &apply.Adopted{Outputs: apply.Out("name", entry.PhysicalName, "location", location, "project", project), Notes: notes}, nil
}
