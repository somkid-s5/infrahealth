// Package credential abstracts authentication storage from application
// persistence. Implementations receive secret material only in memory and
// never expose it through the domain or SQLite repository interfaces.
package credential

import (
	"context"
	"errors"
	"sync"
)

var ErrNotFound = errors.New("credential reference not found")

type Material struct {
	Username   string
	Password   string
	Token      string
	PrivateKey string
}

func (m Material) Empty() bool {
	return m.Username == "" && m.Password == "" && m.Token == "" && m.PrivateKey == ""
}

type Provider interface {
	Put(context.Context, string, Material) error
	Get(context.Context, string) (Material, error)
	Delete(context.Context, string) error
}

type MemoryProvider struct {
	mu    sync.RWMutex
	items map[string]Material
}

func NewMemoryProvider() *MemoryProvider {
	return &MemoryProvider{items: make(map[string]Material)}
}

func (p *MemoryProvider) Put(_ context.Context, reference string, material Material) error {
	if reference == "" {
		return errors.New("credential reference is required")
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.items[reference] = material
	return nil
}

func (p *MemoryProvider) Get(_ context.Context, reference string) (Material, error) {
	p.mu.RLock()
	defer p.mu.RUnlock()
	material, ok := p.items[reference]
	if !ok {
		return Material{}, ErrNotFound
	}
	return material, nil
}

func (p *MemoryProvider) Delete(_ context.Context, reference string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if _, ok := p.items[reference]; !ok {
		return ErrNotFound
	}
	delete(p.items, reference)
	return nil
}
