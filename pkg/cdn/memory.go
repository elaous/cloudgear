package cdn

import (
	"context"
	"sync"
)

var (
	memoryMu    sync.Mutex
	memoryCerts = map[string]CertInfo{}
	memorySites = map[string]Info{}
)

// MemoryCertDriver keeps certificates in a process-wide map, for tests.
type MemoryCertDriver struct{}

func NewMemoryCertDriver() *MemoryCertDriver { return &MemoryCertDriver{} }

func (*MemoryCertDriver) Describe(_ context.Context, domain string) (CertInfo, error) {
	memoryMu.Lock()
	defer memoryMu.Unlock()
	if info, ok := memoryCerts[domain]; ok {
		return info, nil
	}
	return CertInfo{State: CertNone}, nil
}

// Set records the certificate state of a domain.
func (*MemoryCertDriver) Set(domain string, info CertInfo) {
	memoryMu.Lock()
	defer memoryMu.Unlock()
	memoryCerts[domain] = info
}

// MemoryDriver keeps distributions in a process-wide map, for tests.
type MemoryDriver struct{}

func NewMemoryDriver() *MemoryDriver { return &MemoryDriver{} }

func (*MemoryDriver) Describe(_ context.Context, domain string) (Info, error) {
	memoryMu.Lock()
	defer memoryMu.Unlock()
	if info, ok := memorySites[domain]; ok {
		return info, nil
	}
	return Info{State: StateNone}, nil
}

// Set records the state of the CDN of a domain.
func (*MemoryDriver) Set(domain string, info Info) {
	memoryMu.Lock()
	defer memoryMu.Unlock()
	memorySites[domain] = info
}

// ResetMemory clears the in-memory certificates and distributions.
func ResetMemory() {
	memoryMu.Lock()
	defer memoryMu.Unlock()
	memoryCerts = map[string]CertInfo{}
	memorySites = map[string]Info{}
}
