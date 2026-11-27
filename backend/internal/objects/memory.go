package objects

import (
	"context"
	"sync"
)

// Memory is the test/development store: no files, no network, no persistence.
type Memory struct {
	mu    sync.RWMutex
	items map[string]memoryItem
}

type memoryItem struct {
	contentType string
	data        []byte
}

func NewMemory() *Memory {
	return &Memory{items: map[string]memoryItem{}}
}

func memoryKey(schoolID, key string) string { return schoolID + "\x00" + key }

func (m *Memory) Put(_ context.Context, schoolID, key, contentType string, data []byte) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.items[memoryKey(schoolID, key)] = memoryItem{
		contentType: contentType,
		data:        append([]byte(nil), data...),
	}
	return nil
}

func (m *Memory) Get(_ context.Context, schoolID, key string) (string, []byte, bool, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	it, ok := m.items[memoryKey(schoolID, key)]
	if !ok {
		return "", nil, false, nil
	}
	return it.contentType, append([]byte(nil), it.data...), true, nil
}

func (m *Memory) DeleteSchool(_ context.Context, schoolID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	prefix := schoolID + "\x00"
	for k := range m.items {
		if len(k) >= len(prefix) && k[:len(prefix)] == prefix {
			delete(m.items, k)
		}
	}
	return nil
}
