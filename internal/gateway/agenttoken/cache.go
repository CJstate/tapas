package agenttoken

import (
	"sync"
	"time"
)

// cacheMargin is how long before its exp a cached token stops being handed
// out. A minted token with no more than this left is handed out and not
// cached.
const cacheMargin = 30 * time.Second

// cache holds minted tokens per person and service, under the gen of the
// row they were minted from (Q47): a rotation keeps gen, so a token minted
// before it stays good; a new collection changes gen, so nothing minted
// from an earlier sign-in is handed out. The agent token's scope is in no
// key (Q67).
type cache struct {
	mu sync.Mutex
	m  map[string]map[string]cached // person, then service
}

type cached struct {
	gen    string
	issued Issued
}

// get answers the person's token for service when it was minted from gen
// and has more than cacheMargin left at now.
func (c *cache) get(person, service, gen string, now time.Time) (Issued, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	e, ok := c.m[person][service]
	if !ok || e.gen != gen || e.issued.Expires.Sub(now) <= cacheMargin {
		return Issued{}, false
	}
	return e.issued, true
}

// put keeps a token minted from gen, unless it has no more than cacheMargin
// left at now.
func (c *cache) put(person, service, gen string, iss Issued, now time.Time) {
	if iss.Expires.Sub(now) <= cacheMargin {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.m == nil {
		c.m = map[string]map[string]cached{}
	}
	if c.m[person] == nil {
		c.m[person] = map[string]cached{}
	}
	c.m[person][service] = cached{gen: gen, issued: iss}
}

// drop forgets every token of the person.
func (c *cache) drop(person string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.m, person)
}

// keyedLock serialises work per key. Entries exist only while held or
// waited on. A copy of authn's keyedLock (internal/gateway/authn/revalidate.go),
// which is unexported there.
type keyedLock struct {
	mu sync.Mutex
	m  map[string]*keyedEntry
}

type keyedEntry struct {
	mu   sync.Mutex
	refs int
}

// lock blocks until key is free and returns the function that frees it.
func (k *keyedLock) lock(key string) (unlock func()) {
	k.mu.Lock()
	if k.m == nil {
		k.m = map[string]*keyedEntry{}
	}
	e := k.m[key]
	if e == nil {
		e = &keyedEntry{}
		k.m[key] = e
	}
	e.refs++
	k.mu.Unlock()
	e.mu.Lock()
	return func() {
		e.mu.Unlock()
		k.mu.Lock()
		if e.refs--; e.refs == 0 {
			delete(k.m, key)
		}
		k.mu.Unlock()
	}
}
