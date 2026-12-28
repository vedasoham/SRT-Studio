// Package keyring keeps a few small secrets in the OS keyring: GNOME Keyring (Secret Service) on
// Ubuntu, Credential Manager on Windows. SRT Studio keeps four items there: the device secret,
// the seal state, the sign-in token and, once the reset email is set up, the mail account's password.
package keyring

import (
	"encoding/base64"
	"errors"
	"sync"

	gokeyring "github.com/zalando/go-keyring"
)

// ErrNotFound means the item isn't in the keyring.
var ErrNotFound = errors.New("keyring: item not found")

// Keyring stores named byte strings.
type Keyring interface {
	Get(name string) ([]byte, error)
	Set(name string, value []byte) error
	Delete(name string) error
}

// System is the OS keyring. Items are filed under Service.
type System struct{ Service string }

// DefaultService is the keyring service name of the app.
const DefaultService = "srt-studio"

func (s System) Get(name string) ([]byte, error) {
	v, err := gokeyring.Get(s.Service, name)
	if errors.Is(err, gokeyring.ErrNotFound) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return base64.StdEncoding.DecodeString(v)
}

func (s System) Set(name string, value []byte) error {
	return gokeyring.Set(s.Service, name, base64.StdEncoding.EncodeToString(value))
}

func (s System) Delete(name string) error {
	err := gokeyring.Delete(s.Service, name)
	if errors.Is(err, gokeyring.ErrNotFound) {
		return nil
	}
	return err
}

// Memory is an in-memory keyring for tests.
type Memory struct {
	mu sync.Mutex
	m  map[string][]byte
}

func NewMemory() *Memory { return &Memory{m: map[string][]byte{}} }

func (k *Memory) Get(name string) ([]byte, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	v, ok := k.m[name]
	if !ok {
		return nil, ErrNotFound
	}
	return append([]byte(nil), v...), nil
}

func (k *Memory) Set(name string, value []byte) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.m[name] = append([]byte(nil), value...)
	return nil
}

func (k *Memory) Delete(name string) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	delete(k.m, name)
	return nil
}
