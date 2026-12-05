package table

import (
	"bytes"
	"context"
	"fmt"
	"sort"
	"strings"
	"sync"
)

var (
	memoryMu     sync.Mutex
	memoryTables = map[string]map[string]Item{}
)

// ResetMemory empties every in-memory table.
func ResetMemory() {
	memoryMu.Lock()
	defer memoryMu.Unlock()
	for _, items := range memoryTables {
		clear(items)
	}
}

type memoryDriver struct {
	options DriverOptions
	items   map[string]Item
}

func newMemoryDriver(options DriverOptions) *memoryDriver {
	memoryMu.Lock()
	defer memoryMu.Unlock()
	if memoryTables[options.TableName] == nil {
		memoryTables[options.TableName] = map[string]Item{}
	}
	return &memoryDriver{options: options, items: memoryTables[options.TableName]}
}

func keyText(value any) string {
	switch v := value.(type) {
	case []byte:
		return fmt.Sprintf("b:%x", v)
	case string:
		return "s:" + v
	default:
		return fmt.Sprintf("n:%v", v)
	}
}

func compareKeys(a, b any) int {
	if x, ok := toFloat(a); ok {
		if y, ok := toFloat(b); ok {
			switch {
			case x < y:
				return -1
			case x > y:
				return 1
			}
			return 0
		}
	}
	if x, ok := a.([]byte); ok {
		if y, ok := b.([]byte); ok {
			return bytes.Compare(x, y)
		}
	}
	return strings.Compare(keyText(a), keyText(b))
}

func toFloat(value any) (float64, bool) {
	switch v := value.(type) {
	case int:
		return float64(v), true
	case int8:
		return float64(v), true
	case int16:
		return float64(v), true
	case int32:
		return float64(v), true
	case int64:
		return float64(v), true
	case uint:
		return float64(v), true
	case uint8:
		return float64(v), true
	case uint16:
		return float64(v), true
	case uint32:
		return float64(v), true
	case uint64:
		return float64(v), true
	case float32:
		return float64(v), true
	case float64:
		return v, true
	}
	return 0, false
}

func (d *memoryDriver) id(key Key) string {
	if d.options.Schema.SortKey == "" {
		return keyText(key.Partition) + "|"
	}
	return keyText(key.Partition) + "|" + keyText(key.Sort)
}

func (d *memoryDriver) keyOf(item Item) Key {
	key := Key{Partition: item[d.options.Schema.PartitionKey]}
	if d.options.Schema.SortKey != "" {
		key.Sort = item[d.options.Schema.SortKey]
	}
	return key
}

func copyItem(item Item) Item { return deepCopy(item).(Item) }

func deepCopy(value any) any {
	switch v := value.(type) {
	case map[string]any:
		out := make(map[string]any, len(v))
		for k, e := range v {
			out[k] = deepCopy(e)
		}
		return out
	case []any:
		out := make([]any, len(v))
		for i, e := range v {
			out[i] = deepCopy(e)
		}
		return out
	case []byte:
		return append([]byte(nil), v...)
	}
	return value
}

func (d *memoryDriver) Get(_ context.Context, key Key) (Item, bool, error) {
	memoryMu.Lock()
	defer memoryMu.Unlock()
	item, ok := d.items[d.id(key)]
	if !ok {
		return nil, false, nil
	}
	return copyItem(item), true, nil
}

func (d *memoryDriver) Put(_ context.Context, item Item, ifNotExists bool) (bool, error) {
	memoryMu.Lock()
	defer memoryMu.Unlock()
	id := d.id(d.keyOf(item))
	if _, taken := d.items[id]; taken && ifNotExists {
		return false, nil
	}
	d.items[id] = copyItem(item)
	return true, nil
}

func (d *memoryDriver) Delete(_ context.Context, key Key) error {
	memoryMu.Lock()
	defer memoryMu.Unlock()
	delete(d.items, d.id(key))
	return nil
}

func (d *memoryDriver) Query(_ context.Context, input QueryInput) (QueryResult, error) {
	memoryMu.Lock()
	defer memoryMu.Unlock()
	schema := d.options.Schema
	var rows []Item
	for _, item := range d.items {
		if keyText(item[schema.PartitionKey]) != keyText(input.Partition) {
			continue
		}
		if input.SortBeginsWith != "" {
			if text, ok := item[schema.SortKey].(string); !ok || !strings.HasPrefix(text, input.SortBeginsWith) {
				continue
			}
		}
		rows = append(rows, item)
	}
	if schema.SortKey != "" {
		sort.Slice(rows, func(i, j int) bool {
			less := compareKeys(rows[i][schema.SortKey], rows[j][schema.SortKey]) < 0
			if input.Descending {
				return compareKeys(rows[i][schema.SortKey], rows[j][schema.SortKey]) > 0
			}
			return less
		})
	}
	if input.StartAfter != nil && schema.SortKey != "" {
		kept := rows[:0:0]
		for _, item := range rows {
			order := compareKeys(item[schema.SortKey], input.StartAfter.Sort)
			if (input.Descending && order < 0) || (!input.Descending && order > 0) {
				kept = append(kept, item)
			}
		}
		rows = kept
	}
	limit := len(rows)
	if input.Limit > 0 && input.Limit < limit {
		limit = input.Limit
	}
	result := QueryResult{Items: make([]Item, 0, limit)}
	for _, item := range rows[:limit] {
		result.Items = append(result.Items, copyItem(item))
	}
	if input.Limit > 0 && limit == input.Limit && limit > 0 {
		next := d.keyOf(rows[limit-1])
		result.Next = &next
	}
	return result, nil
}
