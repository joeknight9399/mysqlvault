package keyring

import (
	"fmt"

	gokeyring "github.com/zalando/go-keyring"
)

const ServiceNamespace = "com.mysqlvault.app"

type SecretStore interface {
	SetConnectionPassword(connectionID, password string) error
	GetConnectionPassword(connectionID string) (string, error)
	DeleteConnectionPassword(connectionID string) error
}

type OSKeyringStore struct{}

func NewOSKeyringStore() *OSKeyringStore {
	return &OSKeyringStore{}
}

func connPasswordKey(connectionID string) string {
	return fmt.Sprintf("conn:%s:password", connectionID)
}

func (s *OSKeyringStore) SetConnectionPassword(connectionID, password string) error {
	return gokeyring.Set(ServiceNamespace, connPasswordKey(connectionID), password)
}

func (s *OSKeyringStore) GetConnectionPassword(connectionID string) (string, error) {
	return gokeyring.Get(ServiceNamespace, connPasswordKey(connectionID))
}

func (s *OSKeyringStore) DeleteConnectionPassword(connectionID string) error {
	return gokeyring.Delete(ServiceNamespace, connPasswordKey(connectionID))
}