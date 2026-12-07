package keyring

import (
	"fmt"
	"sort"
	"strings"
	"sync"
)

// Router sends each token to the store that holds it, so tokens in the OS
// keychain and in 1Password can coexist (and be migrated one by one).
type Router struct {
	// NewName is where new tokens go (settings), Legacy where tokens with no
	// recorded store live (the platform keychain).
	NewName, Legacy string
	byToken         map[string]string
	open            func(name string) (Backend, error)
	cache           map[string]Backend
	mu              sync.Mutex // the MCP server uses the router from many goroutines
}

// NewRouter builds a router. byToken maps token name -> store name.
func NewRouter(newName, legacy string, byToken map[string]string, open func(string) (Backend, error)) *Router {
	return &Router{NewName: newName, Legacy: legacy, byToken: byToken, open: open, cache: map[string]Backend{}}
}

// StoreName returns the store a token lives in (or would be created in).
func (r *Router) StoreName(token string) string {
	r.mu.Lock()
	defer r.mu.Unlock()
	if s, ok := r.byToken[token]; ok {
		if s == "" {
			return r.Legacy
		}
		return s
	}
	return r.NewName
}

// Backend opens the named store.
func (r *Router) Backend(name string) (Backend, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if b, ok := r.cache[name]; ok {
		return b, nil
	}
	b, err := r.open(name)
	if err != nil {
		return nil, err
	}
	r.cache[name] = b
	return b, nil
}

// Assign records that token lives (or will live) in store.
func (r *Router) Assign(token, store string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.byToken[token] = store
}

func (r *Router) For(token string) (Backend, error) { return r.Backend(r.StoreName(token)) }

func (r *Router) Set(name, value string) error {
	b, err := r.For(name)
	if err != nil {
		return err
	}
	return b.Set(name, value)
}

func (r *Router) Get(name string) (string, error) {
	b, err := r.For(name)
	if err != nil {
		return "", err
	}
	return b.Get(name)
}

func (r *Router) Delete(name string) error {
	b, err := r.For(name)
	if err != nil {
		return err
	}
	return b.Delete(name)
}

// Description lists the stores in use.
func (r *Router) Description() string {
	set := map[string]bool{r.NewName: true}
	r.mu.Lock()
	byToken := make(map[string]string, len(r.byToken))
	for k, v := range r.byToken {
		byToken[k] = v
	}
	r.mu.Unlock()
	for _, s := range byToken {
		if s == "" {
			s = r.Legacy
		}
		set[s] = true
	}
	var parts []string
	for n := range set {
		if b, err := r.Backend(n); err == nil {
			parts = append(parts, b.Description())
		} else {
			parts = append(parts, fmt.Sprintf("%s (unavailable)", n))
		}
	}
	sort.Strings(parts)
	return strings.Join(parts, " + ")
}
