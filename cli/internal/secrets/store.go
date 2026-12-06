// Package secrets stores and checks the secrets a config declares (src/secrets/index.ts, src/envcheck.ts).
package secrets

import (
	"context"
	"fmt"
	"os"
	"sort"
	"strings"
	"sync"

	awsconfig "github.com/aws/aws-sdk-go-v2/config"
)

// Store is one secret service; a missing secret is not an error.
type Store interface {
	Get(ctx context.Context, name string) (value string, ok bool, err error)
	// Names lists the full names of the direct children of prefix, sorted.
	Names(ctx context.Context, prefix string) ([]string, error)
	Put(ctx context.Context, name, value string) error
}

// Connect opens the AWS store for a service; tests replace it.
var Connect = func(ctx context.Context, service, region, kmsKey string) (Store, error) {
	var loaders []func(*awsconfig.LoadOptions) error
	if region != "" {
		loaders = append(loaders, awsconfig.WithRegion(region))
	}
	cfg, err := awsconfig.LoadDefaultConfig(ctx, loaders...)
	if err != nil {
		return nil, err
	}
	switch service {
	case "ssm":
		return newSSMStore(cfg, kmsKey), nil
	case "secretsmanager":
		return newSecretsManagerStore(cfg, kmsKey), nil
	}
	return nil, fmt.Errorf(`No secret driver for "aws/%s"`, service)
}

// Open honours CLOUDGEAR_SECRETS_DRIVER=memory before it contacts AWS.
func Open(ctx context.Context, service, region, kmsKey string) (Store, error) {
	if os.Getenv("CLOUDGEAR_SECRETS_DRIVER") == "memory" {
		return Memory{}, nil
	}
	return Connect(ctx, service, region, kmsKey)
}

var (
	memoryMu     sync.Mutex
	memoryValues = map[string]string{}
)

// Memory keeps secrets for the life of the process, shared by every instance.
type Memory struct{}

func (Memory) Get(_ context.Context, name string) (string, bool, error) {
	memoryMu.Lock()
	defer memoryMu.Unlock()
	value, ok := memoryValues[name]
	return value, ok, nil
}

func (Memory) Names(_ context.Context, prefix string) ([]string, error) {
	memoryMu.Lock()
	defer memoryMu.Unlock()
	var found []string
	for name := range memoryValues {
		if isDirectChild(name, prefix) {
			found = append(found, name)
		}
	}
	sort.Strings(found)
	return found, nil
}

func (Memory) Put(_ context.Context, name, value string) error {
	memoryMu.Lock()
	defer memoryMu.Unlock()
	memoryValues[name] = value
	return nil
}

// ResetMemory empties the shared in-memory store.
func ResetMemory() {
	memoryMu.Lock()
	defer memoryMu.Unlock()
	memoryValues = map[string]string{}
}

func isDirectChild(name, prefix string) bool {
	rest, ok := strings.CutPrefix(name, prefix+"/")
	return ok && !strings.Contains(rest, "/")
}
