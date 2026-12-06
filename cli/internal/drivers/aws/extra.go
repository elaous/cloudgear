package aws

import "github.com/elaous/cloudgear/cli/internal/apply"

// extra lists driver providers; a type provided twice keeps the last.
var extra []func(*clients) apply.Drivers
