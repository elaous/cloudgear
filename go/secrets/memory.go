package secrets

import (
	"context"
	"sort"
	"strings"
	"sync"
)

var (
	memoryMu     sync.Mutex
	memoryValues = map[string]string{}
)

type memoryDriver struct{}

// NewMemoryDriver keeps secrets in process, for tests.
func NewMemoryDriver() Driver { return memoryDriver{} }

func isDirectChild(name, prefix string) bool {
	return strings.HasPrefix(name, prefix+"/") && !strings.Contains(name[len(prefix)+1:], "/")
}

func (memoryDriver) Get(_ context.Context, name string) (string, bool, error) {
	memoryMu.Lock()
	defer memoryMu.Unlock()
	value, ok := memoryValues[name]
	return value, ok, nil
}

func (memoryDriver) GetMany(_ context.Context, names []string) (map[string]string, error) {
	memoryMu.Lock()
	defer memoryMu.Unlock()
	out := map[string]string{}
	for _, name := range names {
		if value, ok := memoryValues[name]; ok {
			out[name] = value
		}
	}
	return out, nil
}

func (memoryDriver) List(_ context.Context, prefix string) (map[string]string, error) {
	memoryMu.Lock()
	defer memoryMu.Unlock()
	out := map[string]string{}
	for name, value := range memoryValues {
		if isDirectChild(name, prefix) {
			out[name] = value
		}
	}
	return out, nil
}

func (memoryDriver) Names(_ context.Context, prefix string) ([]string, error) {
	memoryMu.Lock()
	defer memoryMu.Unlock()
	var out []string
	for name := range memoryValues {
		if isDirectChild(name, prefix) {
			out = append(out, name)
		}
	}
	sort.Strings(out)
	return out, nil
}

func (memoryDriver) Put(_ context.Context, name, value string) error {
	memoryMu.Lock()
	defer memoryMu.Unlock()
	memoryValues[name] = value
	return nil
}

// ResetMemory forgets the secrets the memory driver holds.
func ResetMemory() {
	memoryMu.Lock()
	defer memoryMu.Unlock()
	memoryValues = map[string]string{}
}
