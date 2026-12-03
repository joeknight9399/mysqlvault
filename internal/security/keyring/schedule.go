package keyring

import (
	"sync"

	gokeyring "github.com/zalando/go-keyring"
)

type SchedulePassphraseStore interface {
	SetSchedulePassphrase(scheduleID, passphrase string) error
	GetSchedulePassphrase(scheduleID string) (string, error)
	DeleteSchedulePassphrase(scheduleID string) error
}

type OSKeyringScheduleStore struct{}

func NewOSKeyringScheduleStore() *OSKeyringScheduleStore {
	return &OSKeyringScheduleStore{}
}

func (s *OSKeyringScheduleStore) SetSchedulePassphrase(scheduleID, passphrase string) error {
	return gokeyring.Set("mysqlvault", "schedule:"+scheduleID, passphrase)
}

func (s *OSKeyringScheduleStore) GetSchedulePassphrase(scheduleID string) (string, error) {
	return gokeyring.Get("mysqlvault", "schedule:"+scheduleID)
}

func (s *OSKeyringScheduleStore) DeleteSchedulePassphrase(scheduleID string) error {
	return gokeyring.Delete("mysqlvault", "schedule:"+scheduleID)
}

type MemoryScheduleStore struct {
	mu   sync.RWMutex
	data map[string]string
}

func NewMemoryScheduleStore() *MemoryScheduleStore {
	return &MemoryScheduleStore{data: make(map[string]string)}
}

func (m *MemoryScheduleStore) SetSchedulePassphrase(scheduleID, passphrase string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.data[scheduleID] = passphrase
	return nil
}

func (m *MemoryScheduleStore) GetSchedulePassphrase(scheduleID string) (string, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.data[scheduleID], nil
}

func (m *MemoryScheduleStore) DeleteSchedulePassphrase(scheduleID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.data, scheduleID)
	return nil
}