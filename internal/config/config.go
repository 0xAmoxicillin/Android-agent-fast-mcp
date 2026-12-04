package config

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
)

type File struct {
	A11yMode string `json:"a11y_mode,omitempty"`
	A11yPort int    `json:"a11y_port,omitempty"`
}

func Path() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".aam", "config.json")
}

func Load() (File, error) {
	path := Path()
	if path == "" {
		return File{}, errors.New("home directory unavailable")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return File{}, nil
		}
		return File{}, err
	}
	var cfg File
	if err := json.Unmarshal(data, &cfg); err != nil {
		return File{}, err
	}
	return cfg, nil
}

func Save(cfg File) error {
	path := Path()
	if path == "" {
		return errors.New("home directory unavailable")
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, append(data, '\n'), 0o600)
}
