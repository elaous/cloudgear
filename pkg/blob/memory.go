package blob

import (
	"context"
	"sort"
	"strings"
	"sync"
)

var (
	memoryMu     sync.Mutex
	memoryStores = map[string]map[string][]byte{}
)

type memoryDriver struct{ objects map[string][]byte }

// NewMemoryDriver keeps objects in process, shared by every driver of the same location.
func NewMemoryDriver(location string) Driver {
	memoryMu.Lock()
	defer memoryMu.Unlock()
	objects, ok := memoryStores[location]
	if !ok {
		objects = map[string][]byte{}
		memoryStores[location] = objects
	}
	return memoryDriver{objects: objects}
}

func (d memoryDriver) Get(_ context.Context, key string) ([]byte, bool, error) {
	memoryMu.Lock()
	defer memoryMu.Unlock()
	data, ok := d.objects[key]
	return append([]byte(nil), data...), ok, nil
}

func (d memoryDriver) Put(_ context.Context, key string, data []byte, _ string) error {
	memoryMu.Lock()
	defer memoryMu.Unlock()
	d.objects[key] = append([]byte(nil), data...)
	return nil
}

func (d memoryDriver) Delete(_ context.Context, key string) error {
	memoryMu.Lock()
	defer memoryMu.Unlock()
	delete(d.objects, key)
	return nil
}

func (d memoryDriver) List(_ context.Context, prefix string) ([]string, error) {
	memoryMu.Lock()
	defer memoryMu.Unlock()
	var keys []string
	for key := range d.objects {
		if strings.HasPrefix(key, prefix) {
			keys = append(keys, key)
		}
	}
	sort.Strings(keys)
	return keys, nil
}

func (d memoryDriver) Exists(_ context.Context, key string) (bool, error) {
	memoryMu.Lock()
	defer memoryMu.Unlock()
	_, ok := d.objects[key]
	return ok, nil
}

// ResetMemory forgets every object the memory drivers hold.
func ResetMemory() {
	memoryMu.Lock()
	defer memoryMu.Unlock()
	for _, objects := range memoryStores {
		clear(objects)
	}
}
