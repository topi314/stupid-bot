package config

import (
	"fmt"
	"os"

	"github.com/pelletier/go-toml/v2"
)

// Load decodes the TOML file at path into cfg. Fields the file leaves out keep the values cfg already has.
func Load(path string, cfg any) error {
	file, err := os.Open(path)
	if err != nil {
		return fmt.Errorf("failed to open config file: %w", err)
	}
	defer func() {
		_ = file.Close()
	}()

	if err = toml.NewDecoder(file).Decode(cfg); err != nil {
		return fmt.Errorf("failed to decode config file: %w", err)
	}
	return nil
}
