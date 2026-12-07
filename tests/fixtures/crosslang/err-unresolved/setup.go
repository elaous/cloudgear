package main

import (
	"github.com/elaous/cloudgear/go/functions"
)

var rt, _ = functions.New("aws", functions.WithArtifact("build/app.zip"))

func init() {
	_ = rt.URL("GET", "/health", missingHandler)
}
