package server

import (
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"os"
	"path/filepath"

	"github.com/BurntSushi/toml"
)

type Config struct {
	AutosaveInterval  uint64 `toml:"autosave_interval"` // seconds
	Username          string `toml:"username"`
	Password          string `toml:"password"`
	MaxConns          int    `toml:"max_conns"`
	MaxMessageSize    int    `toml:"max_message_size"`
	CompressThreshold int    `toml:"compress_threshold"`

	Conn ConnConfig `toml:"conn"`
	TLS  TLSConfig  `toml:"tls"`
}

type ConnConfig struct {
	Enabled bool   `toml:"enabled"`
	Address string `toml:"address"`
	Port    uint16 `toml:"port"`
	TLS     bool   `toml:"tls"`
}

// conn.tls
type TLSConfig struct {
	Cert string `toml:"cert"`
	Key  string `toml:"key"`
}

func DefaultConfig() Config {
	b := make([]byte, 15)
	_, err := rand.Read(b)
	if err != nil {
		panic("can't get reliable source of entropy, bailing")
	}
	return Config{
		AutosaveInterval:  60,
		Username:          "insecure",
		Password:          "insecure_change_me" + base64.StdEncoding.EncodeToString(b),
		MaxConns:          10000,
		MaxMessageSize:    8 * 1024 * 1024,
		CompressThreshold: 128 * 1024,
		Conn: ConnConfig{
			Enabled: true,
			Address: "0.0.0.0",
			Port:    6380,
			TLS:     false, // ideally enable this
		},
	}
}

func (c Config) Address() string {
	return fmt.Sprintf("%s:%d", c.Conn.Address, c.Conn.Port)
}

// this writes a file if it doesnt exist yet fyi
func LoadConfig(path string) (Config, error) {
	config := DefaultConfig()

	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return config, writeConfig(path, config)
	}
	if err != nil {
		return config, err
	}
	if err := toml.Unmarshal(data, &config); err != nil {
		return config, fmt.Errorf("failed to parse config: %w", err)
	}
	return config, nil
}

func writeConfig(path string, config Config) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	file, err := os.Create(path)
	if err != nil {
		return err
	}
	defer file.Close()
	return toml.NewEncoder(file).Encode(config)
}
