package mail

import (
	"context"
	"fmt"
	"sync"
)

// Sent is a message the memory driver took.
type Sent struct {
	ID string
	Checked
}

var (
	memoryMu   sync.Mutex
	memorySent []Sent
)

type memoryDriver struct{}

// NewMemoryDriver keeps messages in process, for tests.
func NewMemoryDriver() Driver { return memoryDriver{} }

func (memoryDriver) Send(_ context.Context, message Checked) (string, error) {
	memoryMu.Lock()
	defer memoryMu.Unlock()
	id := fmt.Sprintf("memory-%d", len(memorySent)+1)
	memorySent = append(memorySent, Sent{ID: id, Checked: message})
	return id, nil
}

// MemorySent lists the messages the memory driver took.
func MemorySent() []Sent {
	memoryMu.Lock()
	defer memoryMu.Unlock()
	return append([]Sent{}, memorySent...)
}

// ResetMemory forgets the messages the memory driver took.
func ResetMemory() {
	memoryMu.Lock()
	defer memoryMu.Unlock()
	memorySent = nil
}
