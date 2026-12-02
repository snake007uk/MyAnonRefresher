// Package app runs one refresh: check the IP, update MAM, save the state.
package app

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/rs/zerolog"

	"MyAnonRefresher/internal/config"
	"MyAnonRefresher/internal/httpx"
	"MyAnonRefresher/internal/ipinfo"
	"MyAnonRefresher/internal/mam"
	"MyAnonRefresher/internal/state"
)

type Options struct {
	Config     config.Config
	Log        zerolog.Logger
	HTTP       *http.Client
	MAMBaseURL string
	IPInfoURL  string
	Attempts   int
	Backoff    time.Duration
	Now        func() time.Time
}

// Run does one refresh. It returns an error if MAM did not accept the update
// or the state could not be read or saved.
func Run(ctx context.Context, o Options) error {
	log := o.Log
	now := o.Now().UTC()

	prev, err := state.Load(o.Config.StateFile)
	if err != nil {
		return err
	}
	next := prev
	next.LastRunAt = now

	mamClient := &mam.Client{HTTP: o.HTTP, BaseURL: o.MAMBaseURL, Attempts: o.Attempts, Backoff: o.Backoff, Log: log}
	ipClient := &ipinfo.Client{HTTP: o.HTTP, URL: o.IPInfoURL, Token: o.Config.IPInfoToken, Attempts: o.Attempts, Backoff: o.Backoff, Log: log}

	host, haveHost := lookupIP(ctx, log, mamClient, ipClient, &next)

	cookie := chooseCookie(log, o.Config.MAMID, &next)
	res, upErr := mamClient.Update(ctx, cookie)

	if res.RotatedCookie != "" {
		log.Info().Msgf("The mam_id cookie has changed: MAM replaced %s with %s; saved to the state file and used from now on",
			preview(cookie), preview(res.RotatedCookie))
		next.MAMID = res.RotatedCookie
	}

	if res.IP != "" {
		if haveHost && res.IP != host.IP {
			log.Warn().Msgf("MAM update saw IP %s but jsonIp.php saw %s; using the update's IP", res.IP, host.IP)
		}
		host, haveHost = mam.HostInfo{IP: res.IP, ASN: res.ASN, AS: res.AS}, true
	}
	if haveHost {
		logNetworkChange(log, prev, host)
		next.IP, next.ASN, next.AS = host.IP, host.ASN, host.AS
	}

	upd := &state.Update{At: now, HTTPStatus: res.HTTPStatus, Success: res.Success, Msg: res.Msg}
	if upErr != nil {
		upd.Error = upErr.Error()
	}
	next.LastUpdate = upd
	logUpdate(log, res, upErr)
	if upErr == nil && res.OK() {
		next.LastSuccessAt = &now
	}

	if err := state.Save(o.Config.StateFile, next); err != nil {
		return err
	}
	log.Debug().Str("path", o.Config.StateFile).Msg("State file saved")

	if upErr != nil {
		return fmt.Errorf("MAM update failed: %w", upErr)
	}
	if !res.OK() {
		return fmt.Errorf("MAM did not accept the update (HTTP %d): %s", res.HTTPStatus, res.Msg)
	}
	return nil
}

// lookupIP asks MAM and ipinfo.io for this host's IP. If both answer and
// differ, it logs a warning and MAM's answer wins.
func lookupIP(ctx context.Context, log zerolog.Logger, m *mam.Client, ip *ipinfo.Client, next *state.State) (mam.HostInfo, bool) {
	mamHost, mamErr := m.HostInfo(ctx)
	if mamErr != nil {
		log.Warn().Err(mamErr).Msg("Could not get the IP from MAM (jsonIp.php)")
	} else {
		log.Info().Msgf("MAM sees IP %s (AS%d %s)", mamHost.IP, mamHost.ASN, mamHost.AS)
	}

	info, ipErr := ip.Lookup(ctx)
	var statusErr *httpx.StatusError
	if errors.As(ipErr, &statusErr) && statusErr.Code == http.StatusTooManyRequests {
		hint := "set ipinfo_token (IPINFO_TOKEN) to raise the limit"
		if ip.Token != "" {
			hint = "the configured ipinfo_token has used up its quota"
		}
		log.Warn().Int("http_status", statusErr.Code).
			Msgf("ipinfo.io rate-limited this IP (429 Too Many Requests; common on shared VPN IPs); %s. Skipping the cross-check", hint)
		next.IPInfoIP, next.IPInfoASN = "", 0
	} else if ipErr != nil {
		log.Warn().Err(ipErr).Msg("Could not get the IP from ipinfo.io")
		next.IPInfoIP, next.IPInfoASN = "", 0
	} else {
		log.Info().Msgf("ipinfo.io sees IP %s (AS%d %s)", info.IP, info.ASN, info.Org)
		next.IPInfoIP, next.IPInfoASN = info.IP, info.ASN
	}

	switch {
	case mamErr == nil && ipErr == nil:
		if mamHost.IP != info.IP || (info.ASN != 0 && mamHost.ASN != info.ASN) {
			log.Warn().Msgf("IP mismatch: MAM sees %s (AS%d), ipinfo.io sees %s (AS%d); using MAM's (check VPN or split tunnel)",
				mamHost.IP, mamHost.ASN, info.IP, info.ASN)
		}
		return mamHost, true
	case mamErr == nil:
		return mamHost, true
	case ipErr == nil:
		log.Warn().Msg("Using ipinfo.io's IP because MAM's IP lookup failed")
		return mam.HostInfo{IP: info.IP, ASN: info.ASN, AS: info.Org}, true
	default:
		return mam.HostInfo{}, false
	}
}

// chooseCookie returns the cookie to send. A rotated cookie from the state
// file wins, unless the configured mam_id changed since the last run.
func chooseCookie(log zerolog.Logger, configured string, next *state.State) string {
	sum := sha256.Sum256([]byte(configured))
	hash := hex.EncodeToString(sum[:])
	defer func() { next.ConfiguredMAMIDSHA256 = hash }()

	switch {
	case next.MAMID == "":
		log.Debug().Msg("Using the configured mam_id")
		return configured
	case next.ConfiguredMAMIDSHA256 != hash:
		log.Info().Msg("The configured mam_id has changed since the last run; using it instead of the saved rotated cookie")
		next.MAMID = ""
		return configured
	default:
		log.Debug().Msgf("Using the rotated mam_id from the state file (%s)", preview(next.MAMID))
		return next.MAMID
	}
}

func logNetworkChange(log zerolog.Logger, prev state.State, host mam.HostInfo) {
	if prev.IP == "" {
		log.Info().Msgf("First recorded IP: %s (AS%d)", host.IP, host.ASN)
		return
	}
	var changes []string
	if prev.IP != host.IP {
		changes = append(changes, fmt.Sprintf("IP %s → %s", prev.IP, host.IP))
	}
	if prev.ASN != host.ASN {
		changes = append(changes, fmt.Sprintf("ASN %d → %d", prev.ASN, host.ASN))
	}
	if len(changes) == 0 {
		log.Info().Msgf("No IP change (%s, AS%d)", host.IP, host.ASN)
		return
	}
	log.Info().Msg("Network change: " + strings.Join(changes, ", "))
}

func logUpdate(log zerolog.Logger, res mam.UpdateResult, err error) {
	var redirect *httpx.RedirectError
	switch {
	case errors.As(err, &redirect):
		log.Error().Int("http_status", redirect.Code).Str("location", redirect.Location).
			Msg("MAM redirected the update instead of answering; the mam_id cookie is probably invalid or expired")
	case err != nil:
		log.Error().Err(err).Msg("MAM update request failed")
	case res.OK():
		log.Info().Int("http_status", res.HTTPStatus).Str("msg", res.Msg).Msgf("MAM accepted the update: %s", res.Msg)
	case res.HTTPStatus == http.StatusTooManyRequests:
		log.Warn().Int("http_status", res.HTTPStatus).Str("msg", res.Msg).
			Msgf("MAM throttled the update (429 Too Many Requests): %s; it will be retried next run", res.Msg)
	case res.HTTPStatus == http.StatusForbidden:
		log.Error().Int("http_status", res.HTTPStatus).Str("msg", res.Msg).
			Msgf("MAM rejected the update (403 Forbidden): %s; check the mam_id is a dynamic seedbox session that allows this IP/ASN", res.Msg)
	default:
		log.Error().Int("http_status", res.HTTPStatus).Str("msg", res.Msg).Msgf("MAM did not apply the update: %s", res.Msg)
	}
}

// preview identifies a cookie in logs without revealing it: its first 8
// characters (at most half of a short one). The tail is not used because MAM
// cookies often end in the same URL-encoded base64 padding ("%3D%3D").
func preview(cookie string) string {
	if cookie == "" {
		return "(empty)"
	}
	return cookie[:min(8, len(cookie)/2)] + "…"
}
