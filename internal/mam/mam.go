// Package mam talks to MyAnonamouse's IP lookup and dynamic seedbox endpoints.
package mam

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"time"

	"github.com/rs/zerolog"

	"MyAnonRefresher/internal/httpx"
)

const (
	DefaultBaseURL = "https://t.myanonamouse.net"
	CookieName     = "mam_id"
	jsonIPPath     = "/json/jsonIp.php"
	updatePath     = "/json/dynamicSeedbox.php"
)

type Client struct {
	HTTP     *http.Client
	BaseURL  string
	Attempts int
	Backoff  time.Duration
	Log      zerolog.Logger
}

// HostInfo is the IP and ASN that MAM sees for this host.
type HostInfo struct {
	IP  string
	ASN int
	AS  string
}

// UpdateResult is MAM's reply to a dynamic seedbox update. MAM sends a JSON
// body for 200, 403 and 429 replies.
type UpdateResult struct {
	HTTPStatus int
	Success    bool
	Msg        string
	IP         string
	ASN        int
	AS         string
	// RotatedCookie is a new mam_id that MAM sent back, or "" if none.
	RotatedCookie string
}

// OK reports whether MAM accepted the update.
func (r UpdateResult) OK() bool {
	return r.HTTPStatus == http.StatusOK && r.Success
}

type responseBody struct {
	Success bool   `json:"Success"`
	Msg     string `json:"msg"`
	IP      string `json:"ip"`
	ASN     int    `json:"ASN"`
	AS      string `json:"AS"`
}

func (c *Client) onRetry(op string) func(int, error) {
	return func(attempt int, err error) {
		c.Log.Warn().Err(err).Msgf("MAM %s attempt %d/%d failed, retrying", op, attempt, c.Attempts)
	}
}

// HostInfo asks MAM which IP and ASN it sees for this host.
func (c *Client) HostInfo(ctx context.Context) (HostInfo, error) {
	url := c.BaseURL + jsonIPPath
	var out HostInfo
	err := httpx.Retry(ctx, c.Attempts, c.Backoff, c.onRetry("IP lookup"), func(ctx context.Context) error {
		var body responseBody
		if err := httpx.GetJSON(ctx, c.HTTP, url, nil, &body); err != nil {
			return err
		}
		if net.ParseIP(body.IP) == nil {
			return fmt.Errorf("%s returned no valid IP (got %q)", url, body.IP)
		}
		out = HostInfo{IP: body.IP, ASN: body.ASN, AS: body.AS}
		return nil
	})
	return out, err
}

// Update tells MAM to register the IP this request comes from for cookie.
// It retries only network errors, 408, 5xx and bad JSON in a 200 reply.
// A 403 or 429 reply is returned as a result, not an error. If MAM sends a
// new mam_id during a retry, later attempts and the result use the new one.
func (c *Client) Update(ctx context.Context, cookie string) (UpdateResult, error) {
	url := c.BaseURL + updatePath
	current := cookie
	rotated := ""
	var out UpdateResult
	err := httpx.Retry(ctx, c.Attempts, c.Backoff, c.onRetry("update"), func(ctx context.Context) error {
		out = UpdateResult{}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
		if err != nil {
			return httpx.Permanent(err)
		}
		req.AddCookie(&http.Cookie{Name: CookieName, Value: current})

		resp, err := c.HTTP.Do(req)
		if err != nil {
			return err
		}
		defer resp.Body.Close()

		if v := rotatedCookie(resp, current); v != "" {
			rotated, current = v, v
		}
		out.HTTPStatus = resp.StatusCode

		body, err := httpx.ReadBody(resp)
		if err != nil {
			return fmt.Errorf("reading reply from %s: %w", url, err)
		}
		switch resp.StatusCode {
		case http.StatusOK, http.StatusForbidden, http.StatusTooManyRequests:
		default:
			return httpx.CheckStatus(url, resp, body)
		}

		var b responseBody
		if err := json.Unmarshal(body, &b); err != nil {
			err = fmt.Errorf("invalid JSON from %s (HTTP %d): %w (body: %q)", url, resp.StatusCode, err, httpx.Snippet(body))
			if resp.StatusCode != http.StatusOK {
				return httpx.Permanent(err)
			}
			return err
		}
		out.Success, out.Msg, out.IP, out.ASN, out.AS = b.Success, b.Msg, b.IP, b.ASN, b.AS
		return nil
	})
	out.RotatedCookie = rotated
	return out, err
}

func rotatedCookie(resp *http.Response, current string) string {
	for _, ck := range resp.Cookies() {
		if ck.Name == CookieName && ck.Value != "" && ck.Value != current && ck.MaxAge >= 0 {
			return ck.Value
		}
	}
	return ""
}
