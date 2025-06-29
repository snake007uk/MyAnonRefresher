package main

import (
	"MyAnonRefresher/Logging"
	"crypto/md5"
	"encoding/hex"
	"encoding/json"
	"gopkg.in/yaml.v3"
	"io"
	"net/http"
	"os"
	"time"
)

type MAMResponse struct {
	Success bool   `json:"Success"`
	Msg     string `json:"msg"`
	IP      string `json:"ip"`
	ASN     int    `json:"ASN"`
	AS      string `json:"AS"`
}

const (
	CFG_DIR     = "/config"
	STATE_DIR   = "/tmp"
	CACHE_FILE  = STATE_DIR + "/networkip"
	CONFIG_FILE = CFG_DIR + "/config.yaml"
	MAM_URL     = "https://t.myanonamouse.net/json/dynamicSeedbox.php"
	MAX_RETRIES = 3
)

type Config struct {
	MAMID string `yaml:"mam_id"`
}

var mamID string

func main() {
	Logging.SetupLogging()
	Logging.Logger.Info().Msgf("=== Starting IP check: %s", time.Now().Format(time.RFC3339))

	config, err := loadConfig(CONFIG_FILE)
	if err != nil {
		Logging.Logger.Fatal().Msgf("Failed to load config: %v", err)
	}
	mamID = config.MAMID

	oldHash := readHash(CACHE_FILE)

	newIP := getExternalIP()
	if newIP == "" {
		Logging.Logger.Error().Msg("Failed to retrieve external IP.")
		return
	}

	newHash := hash(newIP)

	// If oldHash is empty, we treat as if IP changed and proceed
	if oldHash != "" && oldHash == newHash {
		Logging.Logger.Info().Msg("No IP change detected. Exiting.")
		return
	}

	Logging.Logger.Info().Msgf("New IP detected: %s (Hash: %s)", newIP, newHash)
	err = writeHash(CACHE_FILE, newHash)
	if err != nil {
		Logging.Logger.Error().Msgf("Failed to write IP hash cache file: %v", err)
		return
	} else {
		Logging.Logger.Info().Msg("IP hash cache updated.")
	}

	result := updateMAM()

	if result {
		Logging.Logger.Info().Msg("IP updated successfully with MAM.")
	} else {
		Logging.Logger.Error().Msg("Failed to update IP with MAM.")
	}
}

func loadConfig(path string) (Config, error) {
	var cfg Config
	data, err := os.ReadFile(path)
	if err != nil {
		return cfg, err
	}
	return cfg, yaml.Unmarshal(data, &cfg)
}

func readHash(path string) string {
	Logging.Logger.Info().Msgf("Reading hash from: %s", path)
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			Logging.Logger.Warn().Msgf("Hash file does not exist, creating new.")

			err = os.WriteFile(path, []byte(""), 0644)
			if err != nil {
				Logging.Logger.Error().Msgf("Failed to create hash file: %v", err)
			}
			return ""
		}
		Logging.Logger.Error().Msgf("Error reading hash file: %v", err)
		return ""
	}
	Logging.Logger.Info().Msgf("Hash read successfully: %s", string(data))
	return string(data)
}

func writeHash(path, hash string) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0766)
	if err != nil {
		//Logging.Logger.Error().Msgf("Failed to open hash file for writing: %v", err)
		return err
	}
	defer f.Close()

	n, err := f.WriteString(hash)
	if err != nil {
		Logging.Logger.Error().Msgf("Failed to write to hash file: %v", err)
		return err
	}
	if n != len(hash) {
		Logging.Logger.Warn().Msgf("Warning: wrote only %d of %d bytes", n, len(hash))
	}

	err = f.Sync()
	if err != nil {
		Logging.Logger.Error().Msgf("Failed to sync file to disk: %v", err)
		return err
	}

	return nil
}

func getExternalIP() string {
	for i := 0; i < MAX_RETRIES; i++ {
		resp, err := http.Get("https://ifconfig.me/all.json")
		if err != nil {
			Logging.Logger.Error().Msgf("Attempt %d: Failed to get IP: %v", i+1, err)
			time.Sleep(2 * time.Second)
			continue
		}
		defer resp.Body.Close()

		if resp.StatusCode == http.StatusOK {
			var data struct {
				IP string `json:"ip_addr"`
			}
			if err := json.NewDecoder(resp.Body).Decode(&data); err != nil {
				Logging.Logger.Error().Msgf("Failed to decode JSON response: %v", err)
				return ""
			}
			if data.IP != "" {
				return data.IP
			}
		}

		time.Sleep(2 * time.Second)
	}
	return ""
}

func hash(text string) string {
	sum := md5.Sum([]byte(text))
	return hex.EncodeToString(sum[:])
}

func updateMAM() bool {
	client := &http.Client{Timeout: 10 * time.Second}

	req, err := http.NewRequest("GET", MAM_URL, nil)
	if err != nil {
		Logging.Logger.Error().Msgf("Failed to create request: %v", err)
		return false
	}
	req.AddCookie(&http.Cookie{Name: "mam_id", Value: mamID})

	resp, err := client.Do(req)
	if err != nil {
		Logging.Logger.Error().Msgf("Request to MAM failed: %v", err)
		return false
	}
	defer resp.Body.Close()

	body, _ := io.ReadAll(resp.Body)
	var mamResp MAMResponse
	if err := json.Unmarshal(body, &mamResp); err != nil {
		Logging.Logger.Error().Msgf("Failed to parse MAM response: %v", err)
		return false
	}

	Logging.Logger.Info().Interface("response", mamResp).Msg("MAM update response")

	if mamResp.Success && (mamResp.Msg == "Completed" || mamResp.Msg == "No Change") {
		Logging.Logger.Info().Msgf("MAM Response: %s", mamResp.Msg)
		return true
	}

	Logging.Logger.Warn().Msgf("MAM update failed: %s", mamResp.Msg)
	return false
}
