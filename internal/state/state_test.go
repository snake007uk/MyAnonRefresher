package state

import (
	"os"
	"path/filepath"
	"testing"
)

func TestSaveIsPrivateAndRoundTrips(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sub", "state.json")
	if err := Save(path, State{MAMID: "abc", IP: "1.1.1.1", ASN: 64500}); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if perm := info.Mode().Perm(); perm != 0o600 {
		t.Errorf("perm = %o, want 600", perm)
	}
	got, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if got.MAMID != "abc" || got.IP != "1.1.1.1" || got.Version != currentVersion {
		t.Errorf("got %+v", got)
	}
	entries, _ := os.ReadDir(filepath.Dir(path))
	if len(entries) != 1 {
		t.Errorf("temp files left behind: %v", entries)
	}
}

func TestLoadCorruptFails(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	os.WriteFile(path, []byte("{nope"), 0o600)
	if _, err := Load(path); err == nil {
		t.Fatal("expected an error for a corrupt state file")
	}
}
