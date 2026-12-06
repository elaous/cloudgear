package aws

import "fmt"

// owned checks the managed-by and project tags; no tagger, no check.
func (c *clients) owned(have map[string]string) bool {
	if c.tagger == nil {
		return true
	}
	want := c.tagger("").Map()
	return have[TagPrefix+"managed-by"] == "cloudgear" && have[TagPrefix+"project"] == want[TagPrefix+"project"]
}

func notOwned(kind, name string) error {
	return fmt.Errorf(`%s "%s" already exists but cloudgear did not create it for this project; run cloudgear import to manage it`, kind, name)
}
