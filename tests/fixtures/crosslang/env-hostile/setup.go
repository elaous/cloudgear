package main

import (
	"context"
	"net/http"
	"os"
	"syscall"

	_ "example.com/crosslang/env-hostile/internal/initenv"
	"github.com/acme/ext"
	"github.com/elaous/cloudgear/go/functions"
)

var rt, _ = functions.New("aws", functions.WithArtifact("build/app.zip"))

type server struct{ callback func() }

func (s *server) Serve(w http.ResponseWriter, r *http.Request) { _ = os.Getenv("METHOD_VALUE_VAR") }

var srv = &server{}

func init() { _ = rt.URL("GET", "/x", handler) }

func handler(ctx context.Context, req *functions.Request) (any, error) {
	http.HandleFunc("/", srv.Serve)
	_, _ = syscall.Getenv("SYSCALL_VAR")
	_ = os.Environ()
	ext.Do()
	srv.callback()
	return nil, nil
}
