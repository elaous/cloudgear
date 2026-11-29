package statestore

import (
	"context"
	"fmt"
	"sync"
)

// fakeS3 is an in-memory bucket with S3's conditional writes.
type fakeS3 struct {
	mu      sync.Mutex
	objects map[string]string
	etags   map[string]string
	counter int
	// failPut returns an error for a put when set; it may be called repeatedly.
	failPut func(key string, attempt int) error
	puts    map[string]int
	getErr  func(key string) error
}

func newFake() *fakeS3 {
	return &fakeS3{objects: map[string]string{}, etags: map[string]string{}, puts: map[string]int{}}
}

func (f *fakeS3) set(key, text string) string {
	f.counter++
	f.objects[key] = text
	f.etags[key] = fmt.Sprintf("\"etag-%d\"", f.counter)
	return f.etags[key]
}

func (f *fakeS3) Get(_ context.Context, key string) (*Object, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.getErr != nil {
		if err := f.getErr(key); err != nil {
			return nil, err
		}
	}
	text, ok := f.objects[key]
	if !ok {
		return nil, ErrNotFound
	}
	return &Object{Text: text, ETag: f.etags[key]}, nil
}

func (f *fakeS3) Put(_ context.Context, key, text string, cond Condition) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.puts[key]++
	if f.failPut != nil {
		if err := f.failPut(key, f.puts[key]); err != nil {
			return "", err
		}
	}
	_, exists := f.objects[key]
	if cond.IfNoneMatch == "*" && exists {
		return "", ErrPreconditionFailed
	}
	if cond.IfMatch != "" {
		if !exists {
			return "", ErrNotFound
		}
		if f.etags[key] != cond.IfMatch {
			return "", ErrPreconditionFailed
		}
	}
	return f.set(key, text), nil
}

func (f *fakeS3) Delete(_ context.Context, key string, cond Condition) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	_, exists := f.objects[key]
	if cond.IfMatch != "" {
		if !exists {
			return ErrNotFound
		}
		if f.etags[key] != cond.IfMatch {
			return ErrPreconditionFailed
		}
	}
	delete(f.objects, key)
	delete(f.etags, key)
	return nil
}
