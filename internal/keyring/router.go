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
	// Fetched, if set, is told each value read from another secret manager.
	Fetched func(name, value string)
	// Seen, if set, is told of every value that was read for use or stored, and
	// of every read for use that failed.
	Seen func(name, value string, use bool, err error)
	// Allow, if set, is asked before Fetch reads a value, and can refuse.
	Allow func(name string) error
	// NewName is where new tokens go (settings), Legacy where tokens with no
	// recorded store live (the platform keychain).
	NewName, Legacy string
	byToken         map[string]string
	open            func(name string) (Backend, error)
	cache           map[string]Backend
	// Background is set when nobody is waiting: then only Quiet stores are
	// read, by Get and Fetch alike.
	Background bool
	mu         sync.Mutex // the MCP server uses the router from many goroutines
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
	err = b.Set(name, value)
	if err == nil && r.Seen != nil {
		r.Seen(name, value, false, nil)
	}
	return err
}

// external is a store that belongs to another secret manager. Reading it can
// ask the user to approve or sign in.
type external interface{ External() string }

// asks is a store of ours that prompts for every single read.
type asks interface{ Asks() string }

// IsExternal returns the name of the secret manager behind b, or "".
func IsExternal(b Backend) string {
	if x, ok := b.(external); ok {
		return x.External()
	}
	return ""
}

// ErrNotRead means a value was left alone because reading it could have
// prompted the user.
type ErrNotRead struct {
	Store string
	Why   string // if set, the whole message
}

func (e ErrNotRead) Error() string {
	if e.Why != "" {
		return e.Why
	}
	return "kept in " + e.Store + ", which is not read in the background (nobody may be there to approve it)"
}

// Get reads a value to compare or look something up. It never bothers the
// user: for a token kept in another secret manager it returns ErrNotRead.
func (r *Router) Get(name string) (string, error) {
	b, err := r.For(name)
	if err != nil {
		return "", err
	}
	if s := IsExternal(b); s != "" {
		return "", ErrNotRead{Store: s}
	}
	if x, ok := b.(asks); ok { // even with the user there: comparing is not worth a prompt
		return "", ErrNotRead{Store: x.Asks(), Why: "needs " + x.Asks() + " each time, so it was not read"}
	}
	if r.Background && !Quiet(r.StoreName(name)) {
		return "", ErrNotRead{Store: b.Description()}
	}
	return b.Get(name)
}

// Fetch reads a value because a command, or the user, needs it now.
func (r *Router) Fetch(name string) (string, error) {
	if r.Allow != nil {
		if err := r.Allow(name); err != nil {
			return "", err
		}
	}
	if r.Background {
		return r.Get(name)
	}
	b, err := r.For(name)
	v := ""
	if err == nil {
		v, err = b.Get(name)
	}
	if r.Seen != nil {
		r.Seen(name, v, true, err)
	}
	if err == nil && r.Fetched != nil && (IsExternal(b) != "" || r.StoreName(name) == OnePasswordName) {
		r.Fetched(name, v)
	}
	return v, err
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
		if b, err := r.Backend(n); err == nil && IsExternal(b) != "" {
			continue // holds nothing of ours
		} else if err == nil {
			parts = append(parts, b.Description())
		} else {
			parts = append(parts, fmt.Sprintf("%s (unavailable)", n))
		}
	}
	sort.Strings(parts)
	return strings.Join(parts, " + ")
}
