package statestore

import (
	"context"
	"fmt"
	"sync"
)

// MemoryAPI is an in-memory bucket with S3's conditional writes, for tests of code that uses the store.
type MemoryAPI struct {
	mu      sync.Mutex
	objects map[string]Object
	counter int
}

func NewMemoryAPI() *MemoryAPI { return &MemoryAPI{objects: map[string]Object{}} }

// Set stores an object and returns its ETag.
func (m *MemoryAPI) Set(key, text string) string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.set(key, text)
}

func (m *MemoryAPI) set(key, text string) string {
	m.counter++
	etag := fmt.Sprintf("\"memory-%d\"", m.counter)
	m.objects[key] = Object{Text: text, ETag: etag}
	return etag
}

// Text returns an object's text and whether it exists.
func (m *MemoryAPI) Text(key string) (string, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	o, ok := m.objects[key]
	return o.Text, ok
}

func (m *MemoryAPI) Get(_ context.Context, key string) (*Object, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	o, ok := m.objects[key]
	if !ok {
		return nil, ErrNotFound
	}
	return &o, nil
}

func (m *MemoryAPI) Put(_ context.Context, key, text string, cond Condition) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	o, exists := m.objects[key]
	if cond.IfNoneMatch == "*" && exists {
		return "", ErrPreconditionFailed
	}
	if cond.IfMatch != "" && (!exists || o.ETag != cond.IfMatch) {
		if !exists {
			return "", ErrNotFound
		}
		return "", ErrPreconditionFailed
	}
	return m.set(key, text), nil
}

func (m *MemoryAPI) Delete(_ context.Context, key string, cond Condition) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	o, exists := m.objects[key]
	if !exists {
		return ErrNotFound
	}
	if cond.IfMatch != "" && o.ETag != cond.IfMatch {
		return ErrPreconditionFailed
	}
	delete(m.objects, key)
	return nil
}
