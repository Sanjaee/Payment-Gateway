package provider

import (
	"fmt"
	"strings"
	"sync"
)

// Registry enables modular registration of additional Bitcoin provider adapters
// without altering core wallet, payment, or manager logic.
type Registry struct {
	mu        sync.RWMutex
	factories map[string]ProviderFactory
}

func NewDefaultRegistry() *Registry {
	r := &Registry{
		factories: make(map[string]ProviderFactory),
	}
	esploraFactory := func(cfg ProviderEntryConfig) (BitcoinProvider, error) {
		return NewEsploraAdapter(cfg)
	}
	jsonrpcFactory := func(cfg ProviderEntryConfig) (BitcoinProvider, error) {
		return NewExternalJSONRPCAdapter(cfg)
	}
	r.Register("mempool", esploraFactory)
	r.Register("esplora", esploraFactory)
	r.Register("quicknode", jsonrpcFactory)
	r.Register("nownodes", jsonrpcFactory)
	r.Register("jsonrpc", jsonrpcFactory)
	return r
}

func (r *Registry) Register(kind string, factory ProviderFactory) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.factories[strings.ToLower(strings.TrimSpace(kind))] = factory
}

func (r *Registry) Build(cfg ProviderEntryConfig) (BitcoinProvider, error) {
	r.mu.RLock()
	factory, ok := r.factories[strings.ToLower(strings.TrimSpace(cfg.Kind))]
	r.mu.RUnlock()
	if !ok {
		return nil, fmt.Errorf("unknown bitcoin provider kind %q", cfg.Kind)
	}
	return factory(cfg)
}
