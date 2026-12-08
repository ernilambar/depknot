// Package registry fetches package metadata over HTTP with per-host rate
// limiting, request deduplication, and an optional disk cache.
package registry

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sync"
	"time"

	"golang.org/x/sync/singleflight"
	"golang.org/x/time/rate"
)

const (
	defaultRate    = 5
	defaultBurst   = 5
	defaultTimeout = 30 * time.Second
	maxBodyBytes   = 64 << 20
)

// Options configures a Client. Zero values select sensible defaults.
type Options struct {
	UserAgent string
	Transport http.RoundTripper
	Cache     Cache
	// Rate is the per-host request rate in requests per second.
	Rate    float64
	Burst   int
	Timeout time.Duration
}

// Client fetches registry documents. It is safe for concurrent use.
type Client struct {
	http      *http.Client
	userAgent string
	cache     Cache
	rate      float64
	burst     int
	group     singleflight.Group
	mu        sync.Mutex
	limiters  map[string]*rate.Limiter
}

// New returns a Client configured by opts.
func New(opts Options) *Client {
	if opts.Transport == nil {
		opts.Transport = http.DefaultTransport
	}
	if opts.Rate <= 0 {
		opts.Rate = defaultRate
	}
	if opts.Burst <= 0 {
		opts.Burst = defaultBurst
	}
	if opts.Timeout <= 0 {
		opts.Timeout = defaultTimeout
	}
	return &Client{
		http:      &http.Client{Transport: opts.Transport, Timeout: opts.Timeout},
		userAgent: opts.UserAgent,
		cache:     opts.Cache,
		rate:      opts.Rate,
		burst:     opts.Burst,
		limiters:  make(map[string]*rate.Limiter),
	}
}

// Get returns the body of rawURL. Concurrent requests for the same URL share
// one network call.
func (c *Client) Get(ctx context.Context, rawURL string) ([]byte, error) {
	return c.GetWithAuth(ctx, rawURL, "")
}

// GetWithAuth returns the body of rawURL, sending authorization when it is not
// empty. Authenticated responses are never cached, so one project's private
// metadata cannot leak into another project's cache.
func (c *Client) GetWithAuth(ctx context.Context, rawURL, authorization string) ([]byte, error) {
	u, err := url.Parse(rawURL)
	if err != nil {
		return nil, fmt.Errorf("invalid URL %q: %w", rawURL, err)
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return nil, fmt.Errorf("unsupported URL scheme %q", u.Scheme)
	}
	if u.Host == "" {
		return nil, fmt.Errorf("URL %q has no host", rawURL)
	}
	cacheable := authorization == ""
	if cacheable && c.cache != nil {
		if data, ok := c.cache.Get(rawURL); ok {
			return data, nil
		}
	}
	key := rawURL
	if !cacheable {
		key = rawURL + "\x00" + authorization
	}
	v, err, _ := c.group.Do(key, func() (any, error) {
		if cacheable && c.cache != nil {
			if data, ok := c.cache.Get(rawURL); ok {
				return data, nil
			}
		}
		data, fetchErr := c.fetch(ctx, u, authorization)
		if fetchErr != nil {
			return nil, fetchErr
		}
		if cacheable && c.cache != nil {
			_ = c.cache.Put(rawURL, data)
		}
		return data, nil
	})
	if err != nil {
		return nil, err
	}
	data, ok := v.([]byte)
	if !ok {
		return nil, fmt.Errorf("internal error: unexpected result type %T", v)
	}
	return data, nil
}

// GetJSON fetches rawURL and decodes its JSON body into dst.
func (c *Client) GetJSON(ctx context.Context, rawURL string, dst any) error {
	data, err := c.Get(ctx, rawURL)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(data, dst); err != nil {
		return fmt.Errorf("decode %s: %w", rawURL, err)
	}
	return nil
}

func (c *Client) fetch(ctx context.Context, u *url.URL, authorization string) ([]byte, error) {
	if err := c.limiter(u.Host).Wait(ctx); err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, err
	}
	if c.userAgent != "" {
		req.Header.Set("User-Agent", c.userAgent)
	}
	if authorization != "" {
		req.Header.Set("Authorization", authorization)
	}
	req.Header.Set("Accept", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("GET %s: %w", u, err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4<<10))
		return nil, &HTTPError{URL: u.String(), StatusCode: resp.StatusCode, Status: resp.Status}
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxBodyBytes+1))
	if err != nil {
		return nil, fmt.Errorf("GET %s: read body: %w", u, err)
	}
	if len(data) > maxBodyBytes {
		return nil, fmt.Errorf("GET %s: response exceeds %d bytes", u, maxBodyBytes)
	}
	return data, nil
}

func (c *Client) limiter(host string) *rate.Limiter {
	c.mu.Lock()
	defer c.mu.Unlock()
	limiter, ok := c.limiters[host]
	if !ok {
		limiter = rate.NewLimiter(rate.Limit(c.rate), c.burst)
		c.limiters[host] = limiter
	}
	return limiter
}

// HTTPError reports a non-200 registry response.
type HTTPError struct {
	URL        string
	StatusCode int
	Status     string
}

// Error implements error.
func (e *HTTPError) Error() string {
	return fmt.Sprintf("GET %s: %s", e.URL, e.Status)
}

// IsAuth reports whether err is an HTTP 401 or 403 response.
func IsAuth(err error) bool {
	var httpErr *HTTPError
	return errors.As(err, &httpErr) && (httpErr.StatusCode == http.StatusUnauthorized || httpErr.StatusCode == http.StatusForbidden)
}

// IsNotFound reports whether err is an HTTP 404 or 410 response. The Go
// module proxy uses 410 for a module path that no longer exists.
func IsNotFound(err error) bool {
	var httpErr *HTTPError
	return errors.As(err, &httpErr) &&
		(httpErr.StatusCode == http.StatusNotFound || httpErr.StatusCode == http.StatusGone)
}
