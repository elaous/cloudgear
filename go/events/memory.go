package events

import (
	"context"
	"fmt"
	"sync"
)

// Published is an event the memory driver took.
type Published struct {
	ID string
	Event
}

var (
	memoryMu        sync.Mutex
	memoryPublished []Published
)

type memoryDriver struct{}

// NewMemoryDriver keeps events in process, for tests.
func NewMemoryDriver() Driver { return memoryDriver{} }

func (memoryDriver) Publish(_ context.Context, event Event) (string, error) {
	memoryMu.Lock()
	defer memoryMu.Unlock()
	id := fmt.Sprintf("memory-%d", len(memoryPublished)+1)
	memoryPublished = append(memoryPublished, Published{ID: id, Event: event})
	return id, nil
}

// MemoryPublished lists the events the memory driver took.
func MemoryPublished() []Published {
	memoryMu.Lock()
	defer memoryMu.Unlock()
	return append([]Published{}, memoryPublished...)
}

// ResetMemory forgets the events the memory driver took.
func ResetMemory() {
	memoryMu.Lock()
	defer memoryMu.Unlock()
	memoryPublished = nil
}
