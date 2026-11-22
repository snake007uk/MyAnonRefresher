package config

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func envMap(m map[string]string) func(string) string {
	return func(k string) string { return m[k] }
}

func writeFile(t *testing.T, name, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestPrecedence(t *testing.T) {
	yamlPath := writeFile(t, "config.yaml", "mam_id: from-yaml\nstate_file: /yaml/state.json\nlog_file: /yaml/app.log\ntimeout: 20s\nlog_level: warn\n")
	c, err := Load(
		[]string{"-config", yamlPath, "-state-file", "/flag/state.json"},
		envMap(map[string]string{"MAR_STATE_FILE": "/env/state.json", "MAR_LOG_FILE": "/env/app.log", "MAM_ID": "from-env"}),
		io.Discard,
	)
	if err != nil {
		t.Fatal(err)
	}
	if c.StateFile != "/flag/state.json" || c.LogFile != "/env/app.log" || c.Timeout != 20*time.Second ||
		c.LogLevel != "warn" || c.MAMID != "from-env" {
		t.Errorf("got %+v", c)
	}
}

func TestDefaultsAndMAMIDFile(t *testing.T) {
	secret := writeFile(t, "mam_id", "  from-file\n")
	emptyConfig := writeFile(t, "config.yaml", "")
	c, err := Load(nil, envMap(map[string]string{
		"MAR_CONFIG_FILE": emptyConfig,
		"MAM_ID_FILE":     secret,
		"MAM_ID":          "ignored",
	}), io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	if c.MAMID != "from-file" || c.StateFile != DefaultStateFile || c.LogFile != DefaultLogFile || c.Timeout != DefaultTimeout {
		t.Errorf("got %+v", c)
	}
}

func TestErrors(t *testing.T) {
	tests := []struct {
		name string
		args []string
		env  map[string]string
		want string
	}{
		{"empty mam_id", nil, map[string]string{"MAM_ID": "  "}, "mam_id is not set"},
		{"missing named config", []string{"-config", "/nope/config.yaml"}, map[string]string{"MAM_ID": "x"}, "reading config file"},
		{"bad timeout", []string{"-timeout", "soon"}, map[string]string{"MAM_ID": "x"}, "invalid timeout"},
		{"unreadable MAM_ID_FILE", nil, map[string]string{"MAM_ID_FILE": "/nope/secret"}, "reading MAM_ID_FILE"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := Load(tt.args, envMap(tt.env), io.Discard)
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Errorf("err = %v, want %q", err, tt.want)
			}
		})
	}
}
