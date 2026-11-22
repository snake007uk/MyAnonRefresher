// Package config resolves settings from flags, environment variables,
// config.yaml and defaults, in that order of precedence.
package config

import (
	"bytes"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"strings"
	"time"

	"github.com/rs/zerolog"
	"go.yaml.in/yaml/v3"
)

const (
	DefaultConfigFile = "/config/config.yaml"
	DefaultStateFile  = "/config/myanonrefresher-state.json"
	DefaultLogFile    = "/tmp/app.log"
	DefaultLogLevel   = "info"
	DefaultTimeout    = 10 * time.Second
)

type Config struct {
	MAMID       string
	ConfigFile  string
	StateFile   string
	LogFile     string
	LogLevel    string
	Timeout     time.Duration
	IPInfoToken string
}

type fileConfig struct {
	MAMID       string `yaml:"mam_id"`
	StateFile   string `yaml:"state_file"`
	LogFile     string `yaml:"log_file"`
	LogLevel    string `yaml:"log_level"`
	Timeout     string `yaml:"timeout"`
	IPInfoToken string `yaml:"ipinfo_token"`
}

// Load builds the Config. args are the command-line arguments without the
// program name. getenv is usually os.Getenv. The mam_id has no flag, so it
// never shows up in `ps` output.
func Load(args []string, getenv func(string) string, usageOut io.Writer) (Config, error) {
	env := func(name string) string { return strings.TrimSpace(getenv(name)) }

	fset := flag.NewFlagSet("myanonrefresher", flag.ContinueOnError)
	fset.SetOutput(usageOut)
	configFlag := fset.String("config", "", "config.yaml path (env MAR_CONFIG_FILE, default "+DefaultConfigFile+")")
	stateFlag := fset.String("state-file", "", "state file path (env MAR_STATE_FILE, default "+DefaultStateFile+")")
	logFileFlag := fset.String("log-file", "", "log file path (env MAR_LOG_FILE, default "+DefaultLogFile+")")
	logLevelFlag := fset.String("log-level", "", "debug, info, warn or error (env MAR_LOG_LEVEL, default "+DefaultLogLevel+")")
	timeoutFlag := fset.String("timeout", "", "timeout per HTTP request, e.g. 10s (env MAR_TIMEOUT, default "+DefaultTimeout.String()+")")
	if err := fset.Parse(args); err != nil {
		return Config{}, err
	}
	if fset.NArg() > 0 {
		return Config{}, fmt.Errorf("unexpected arguments: %v", fset.Args())
	}

	var c Config
	c.ConfigFile = first(*configFlag, env("MAR_CONFIG_FILE"))
	explicitConfig := c.ConfigFile != ""
	if !explicitConfig {
		c.ConfigFile = DefaultConfigFile
	}
	fc, err := readFile(c.ConfigFile, explicitConfig)
	if err != nil {
		return Config{}, err
	}

	c.StateFile = first(*stateFlag, env("MAR_STATE_FILE"), fc.StateFile, DefaultStateFile)
	c.LogFile = first(*logFileFlag, env("MAR_LOG_FILE"), fc.LogFile, DefaultLogFile)
	c.LogLevel = strings.ToLower(first(*logLevelFlag, env("MAR_LOG_LEVEL"), fc.LogLevel, DefaultLogLevel))
	if lvl, err := zerolog.ParseLevel(c.LogLevel); err != nil || lvl == zerolog.NoLevel {
		return Config{}, fmt.Errorf("invalid log level %q: use debug, info, warn or error", c.LogLevel)
	}

	c.Timeout = DefaultTimeout
	if raw := first(*timeoutFlag, env("MAR_TIMEOUT"), fc.Timeout); raw != "" {
		d, err := time.ParseDuration(raw)
		if err != nil || d <= 0 {
			return Config{}, fmt.Errorf("invalid timeout %q: use a positive duration such as 10s", raw)
		}
		c.Timeout = d
	}

	c.IPInfoToken = first(env("IPINFO_TOKEN"), fc.IPInfoToken)

	if path := env("MAM_ID_FILE"); path != "" {
		data, err := os.ReadFile(path)
		if err != nil {
			return Config{}, fmt.Errorf("reading MAM_ID_FILE: %w", err)
		}
		c.MAMID = strings.TrimSpace(string(data))
	} else {
		c.MAMID = first(env("MAM_ID"), strings.TrimSpace(fc.MAMID))
	}
	if c.MAMID == "" {
		return Config{}, fmt.Errorf("mam_id is not set: set MAM_ID_FILE, MAM_ID, or mam_id in %s", c.ConfigFile)
	}
	return c, nil
}

// readFile parses config.yaml. A missing file is fine unless the user named it.
func readFile(path string, mustExist bool) (fileConfig, error) {
	var fc fileConfig
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) && !mustExist {
		return fc, nil
	}
	if err != nil {
		return fc, fmt.Errorf("reading config file: %w", err)
	}
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	if err := dec.Decode(&fc); err != nil && !errors.Is(err, io.EOF) {
		return fc, fmt.Errorf("parsing config file %s: %w", path, err)
	}
	return fc, nil
}

func first(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}
	return ""
}
