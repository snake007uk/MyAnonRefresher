// Package ipinfo looks up this host's public IP and ASN from ipinfo.io.
package ipinfo

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/rs/zerolog"

	"MyAnonRefresher/internal/httpx"
)

const DefaultURL = "https://ipinfo.io/json"

type Client struct {
	HTTP     *http.Client
	URL      string
	Token    string // optional; raises ipinfo.io's rate limit
	Attempts int
	Backoff  time.Duration
	Log      zerolog.Logger
}

type Info struct {
	IP  string
	ASN int
	Org string
}

func (c *Client) Lookup(ctx context.Context) (Info, error) {
	var header http.Header
	if c.Token != "" {
		header = http.Header{"Authorization": {"Bearer " + c.Token}}
	}
	onRetry := func(attempt int, err error) {
		c.Log.Warn().Err(err).Msgf("ipinfo.io lookup attempt %d/%d failed, retrying", attempt, c.Attempts)
	}
	var out Info
	err := httpx.Retry(ctx, c.Attempts, c.Backoff, onRetry, func(ctx context.Context) error {
		var body struct {
			IP  string `json:"ip"`
			Org string `json:"org"`
		}
		if err := httpx.GetJSON(ctx, c.HTTP, c.URL, header, &body); err != nil {
			return err
		}
		if net.ParseIP(body.IP) == nil {
			return fmt.Errorf("%s returned no valid IP (got %q)", c.URL, body.IP)
		}
		asn, org := parseOrg(body.Org)
		out = Info{IP: body.IP, ASN: asn, Org: org}
		return nil
	})
	return out, err
}

// parseOrg splits ipinfo.io's "AS13335 Cloudflare, Inc." into 13335 and the name.
func parseOrg(org string) (int, string) {
	rest, ok := strings.CutPrefix(org, "AS")
	if !ok {
		return 0, org
	}
	num, name, _ := strings.Cut(rest, " ")
	asn, err := strconv.Atoi(num)
	if err != nil {
		return 0, org
	}
	return asn, name
}
