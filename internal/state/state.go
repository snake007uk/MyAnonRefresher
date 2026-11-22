// Package state reads and writes the JSON state file kept between runs.
package state

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"time"
)

const currentVersion = 1

// Update is the outcome of the last dynamic seedbox update.
type Update struct {
	At         time.Time `json:"at"`
	HTTPStatus int       `json:"http_status,omitempty"`
	Success    bool      `json:"success"`
	Msg        string    `json:"msg,omitempty"`
	Error      string    `json:"error,omitempty"`
}

type State struct {
	Version int `json:"version"`

	// MAMID is the latest mam_id MAM rotated to. Empty until MAM rotates it.
	MAMID string `json:"mam_id,omitempty"`
	// ConfiguredMAMIDSHA256 is the hash of the configured mam_id at the last
	// run. It shows when the user changes their configured mam_id.
	ConfiguredMAMIDSHA256 string `json:"configured_mam_id_sha256,omitempty"`

	// IP, ASN and AS are what MAM last saw (ipinfo.io only if MAM was unreachable).
	IP  string `json:"ip,omitempty"`
	ASN int    `json:"asn,omitempty"`
	AS  string `json:"as,omitempty"`

	IPInfoIP  string `json:"ipinfo_ip,omitempty"`
	IPInfoASN int    `json:"ipinfo_asn,omitempty"`

	LastRunAt     time.Time  `json:"last_run_at"`
	LastUpdate    *Update    `json:"last_update,omitempty"`
	LastSuccessAt *time.Time `json:"last_success_at,omitempty"`
}

// Load reads the state file. A missing file gives an empty State. A corrupt
// file is an error, so a rotated cookie is never silently thrown away.
func Load(path string) (State, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return State{}, nil
	}
	if err != nil {
		return State{}, fmt.Errorf("reading state file: %w", err)
	}
	var s State
	if err := json.Unmarshal(data, &s); err != nil {
		return State{}, fmt.Errorf("state file %s is corrupt (fix or delete it): %w", path, err)
	}
	return s, nil
}

// Save writes the state to a temp file in the same folder (mode 0600), then
// renames it over path, so a crash never leaves a half-written file.
func Save(path string, s State) error {
	s.Version = currentVersion
	data, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("creating state folder: %w", err)
	}
	tmp, err := os.CreateTemp(dir, filepath.Base(path)+".*.tmp")
	if err != nil {
		return fmt.Errorf("creating temp state file: %w", err)
	}
	defer os.Remove(tmp.Name())

	if err := tmp.Chmod(0o600); err != nil {
		tmp.Close()
		return fmt.Errorf("setting state file permissions: %w", err)
	}
	if _, err := tmp.Write(append(data, '\n')); err != nil {
		tmp.Close()
		return fmt.Errorf("writing state file: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return fmt.Errorf("syncing state file: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("closing state file: %w", err)
	}
	if err := os.Rename(tmp.Name(), path); err != nil {
		return fmt.Errorf("replacing state file: %w", err)
	}
	return nil
}
