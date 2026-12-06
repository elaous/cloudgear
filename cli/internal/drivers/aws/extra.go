package aws

import "github.com/elaous/cloudgear/cli/internal/apply"

// extra is the one list other files add their drivers to: from an init function, append a function that returns the
// drivers it provides, keyed by resource type, built on the shared clients:
//
//	func init() { extra = append(extra, edgeDrivers) }
//
// Every function runs when the AWS drivers are built; a type provided twice keeps the last one.
var extra []func(*clients) apply.Drivers
