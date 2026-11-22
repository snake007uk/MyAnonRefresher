// Package httpx holds the shared HTTP client, retry loop and response checks
// used to talk to MAM and ipinfo.io.
package httpx

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"
)

const maxBodyBytes = 1 << 20

type userAgentTransport struct {
	base      http.RoundTripper
	userAgent string
}

func (t userAgentTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Header.Set("User-Agent", t.userAgent)
	return t.base.RoundTrip(r)
}

// NewClient returns a client that times out every request, never follows
// redirects (a redirect from MAM means the cookie is bad) and sends userAgent.
func NewClient(timeout time.Duration, userAgent string) *http.Client {
	return &http.Client{
		Timeout:   timeout,
		Transport: userAgentTransport{base: http.DefaultTransport, userAgent: userAgent},
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
}

// StatusError is a non-200 reply.
type StatusError struct {
	URL  string
	Code int
	Body string
}

func (e *StatusError) Error() string {
	return fmt.Sprintf("%s returned HTTP %d %s: %s", e.URL, e.Code, http.StatusText(e.Code), e.Body)
}

// RedirectError is a 3xx reply, which is never followed.
type RedirectError struct {
	URL      string
	Code     int
	Location string
}

func (e *RedirectError) Error() string {
	return fmt.Sprintf("%s redirected (HTTP %d) to %q", e.URL, e.Code, e.Location)
}

type permanentError struct{ err error }

func (p permanentError) Error() string { return p.err.Error() }
func (p permanentError) Unwrap() error { return p.err }

// Permanent marks err as not worth retrying.
func Permanent(err error) error {
	if err == nil {
		return nil
	}
	return permanentError{err}
}

// Retry calls fn up to attempts times, waiting backoff*attempt between tries.
// It stops early on success, on a Permanent error or when ctx is done.
// onFailure (optional) is called after each failed attempt that will be retried.
func Retry(ctx context.Context, attempts int, backoff time.Duration, onFailure func(attempt int, err error), fn func(context.Context) error) error {
	if attempts < 1 {
		attempts = 1
	}
	var err error
	for attempt := 1; attempt <= attempts; attempt++ {
		err = fn(ctx)
		if err == nil {
			return nil
		}
		var p permanentError
		if errors.As(err, &p) {
			return p.err
		}
		if attempt == attempts {
			break
		}
		if onFailure != nil {
			onFailure(attempt, err)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(backoff * time.Duration(attempt)):
		}
	}
	return fmt.Errorf("gave up after %d attempts: %w", attempts, err)
}

// ReadBody reads at most 1 MiB of the response body.
func ReadBody(resp *http.Response) ([]byte, error) {
	return io.ReadAll(io.LimitReader(resp.Body, maxBodyBytes))
}

// Snippet shortens a body for log and error messages.
func Snippet(body []byte) string {
	const max = 200
	if len(body) > max {
		return string(body[:max]) + "…"
	}
	return string(body)
}

// CheckStatus returns nil for 200, a Permanent error for redirects, 429 and
// other 4xx replies, and a retryable error for 408 and 5xx replies.
func CheckStatus(url string, resp *http.Response, body []byte) error {
	code := resp.StatusCode
	switch {
	case code == http.StatusOK:
		return nil
	case code >= 300 && code < 400:
		return Permanent(&RedirectError{URL: url, Code: code, Location: resp.Header.Get("Location")})
	case code == http.StatusRequestTimeout || code >= 500:
		return &StatusError{URL: url, Code: code, Body: Snippet(body)}
	default:
		return Permanent(&StatusError{URL: url, Code: code, Body: Snippet(body)})
	}
}

// GetJSON makes one GET request and decodes a 200 JSON reply into dst.
// Bad JSON is returned as a retryable error.
func GetJSON(ctx context.Context, client *http.Client, url string, header http.Header, dst any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return Permanent(err)
	}
	for k, v := range header {
		req.Header[k] = v
	}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	body, err := ReadBody(resp)
	if err != nil {
		return fmt.Errorf("reading reply from %s: %w", url, err)
	}
	if err := CheckStatus(url, resp, body); err != nil {
		return err
	}
	if err := json.Unmarshal(body, dst); err != nil {
		return fmt.Errorf("invalid JSON from %s: %w (body: %q)", url, err, Snippet(body))
	}
	return nil
}
