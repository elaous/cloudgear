package dns

import (
	"context"
	"slices"
	"sync"
)

var (
	memoryMu    sync.Mutex
	memoryZones = map[string]*memoryDriver{}
)

type memoryDriver struct {
	mu      sync.Mutex
	records map[string]Record
}

// NewMemoryDriver returns an in-memory driver; the same zone name shares records.
func NewMemoryDriver(zone string) Driver {
	memoryMu.Lock()
	defer memoryMu.Unlock()
	if d, ok := memoryZones[zone]; ok {
		return d
	}
	d := &memoryDriver{records: map[string]Record{}}
	memoryZones[zone] = d
	return d
}

// ResetMemory drops every in-memory zone.
func ResetMemory() {
	memoryMu.Lock()
	defer memoryMu.Unlock()
	memoryZones = map[string]*memoryDriver{}
}

func recordKey(name string, recordType RecordType) string { return string(recordType) + " " + name }

func (d *memoryDriver) Upsert(_ context.Context, record Record) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	record.Values = slices.Clone(record.Values)
	d.records[recordKey(record.Name, record.Type)] = record
	return nil
}

func (d *memoryDriver) Remove(_ context.Context, name string, recordType RecordType) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	delete(d.records, recordKey(name, recordType))
	return nil
}

func (d *memoryDriver) Get(_ context.Context, name string, recordType RecordType) (*Record, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	record, ok := d.records[recordKey(name, recordType)]
	if !ok {
		return nil, nil
	}
	record.Values = slices.Clone(record.Values)
	return &record, nil
}
