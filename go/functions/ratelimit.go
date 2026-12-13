package functions

import (
	"container/list"
	"errors"
	"net"
	"net/http"
	"net/netip"
	"strconv"
	"strings"
	"sync"
	"time"
)

const maxTrackedClients = 10_000

// RateLimit allows Limit requests per key in each Window, counted per process.
type RateLimit struct {
	Limit  int
	Window time.Duration
	// Required unless TrustProxy is set.
	Key func(*http.Request) string
	// Enable only behind a proxy that overwrites X-Forwarded-For.
	TrustProxy bool
	// Nth X-Forwarded-For entry from the right; implies TrustProxy.
	// A missing or empty entry falls back to the peer address (RemoteAddr), else one shared "unknown" key.
	TrustedHops *int
}

type window struct {
	key   string
	start time.Time
	count int
}

type limiter struct {
	config  RateLimit
	now     func() time.Time
	mu      sync.Mutex
	windows map[string]*list.Element
	order   *list.List
}

func newLimiter(config RateLimit) (*limiter, error) {
	if config.TrustedHops != nil && *config.TrustedHops < 1 {
		return nil, errors.New("rateLimit TrustedHops must be a positive integer")
	}
	if config.Key == nil && !config.TrustProxy && config.TrustedHops == nil {
		return nil, errors.New("rateLimit needs a Key function, or TrustProxy to use X-Forwarded-For")
	}
	if config.Limit < 1 || config.Window <= 0 {
		return nil, errors.New("rateLimit needs a positive Limit and Window")
	}
	return &limiter{config: config, now: time.Now, windows: map[string]*list.Element{}, order: list.New()}, nil
}

func (l *limiter) key(r *http.Request) string {
	if l.config.Key != nil {
		return l.config.Key(r)
	}
	entries := strings.Split(r.Header.Get("X-Forwarded-For"), ",")
	chosen := entries[0]
	if hops := l.config.TrustedHops; hops != nil {
		chosen = ""
		if len(entries) >= *hops {
			chosen = entries[len(entries)-*hops]
		}
	}
	if chosen = strings.TrimSpace(chosen); chosen != "" {
		return chosen
	}
	if peer := peerHost(r.RemoteAddr); peer != "" {
		return peer
	}
	return "unknown"
}

// peerHost drops the port and brackets, any zone ID and the IPv4-mapped form of an address.
func peerHost(remoteAddr string) string {
	host := strings.TrimSpace(remoteAddr)
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	host = strings.TrimSuffix(strings.TrimPrefix(host, "["), "]")
	if addr, err := netip.ParseAddr(host); err == nil {
		return addr.WithZone("").Unmap().String()
	}
	return strings.ToLower(host)
}

// check returns a 429 result when the caller is over the limit.
func (l *limiter) check(r *http.Request) *Result {
	key := l.key(r)
	now := l.now()
	l.mu.Lock()
	defer l.mu.Unlock()
	element, found := l.windows[key]
	if found && now.Sub(element.Value.(*window).start) >= l.config.Window {
		l.order.Remove(element)
		delete(l.windows, key)
		found = false
	}
	if !found {
		if len(l.windows) >= maxTrackedClients {
			oldest := l.order.Front()
			l.order.Remove(oldest)
			delete(l.windows, oldest.Value.(*window).key)
		}
		element = l.order.PushBack(&window{key: key, start: now})
		l.windows[key] = element
	}
	w := element.Value.(*window)
	w.count++
	if w.count <= l.config.Limit {
		return nil
	}
	remaining := w.start.Add(l.config.Window).Sub(now)
	seconds := max(1, int((remaining+time.Second-1)/time.Second))
	result := errorResult(429, "Too many requests")
	result.Headers["retry-after"] = strconv.Itoa(seconds)
	return &result
}
