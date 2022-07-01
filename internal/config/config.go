// Package config handles parsing and validation of the migration configuration file.
package config

import (
	"fmt"
	"os"

	"gopkg.in/yaml.v3"
)

// BackendConfig holds the connection details for a Terraform state backend.
type BackendConfig struct {
	Type      string `yaml:"type"`
	Bucket    string `yaml:"bucket"`
	Key       string `yaml:"key"`
	Region    string `yaml:"region"`
	LockTable string `yaml:"lock_table"`
	Profile   string `yaml:"profile"`
}

// Options holds migration-specific behavioral settings.
type Options struct {
	CleanupSource  bool `yaml:"cleanup_source"`
	LockRetries    int  `yaml:"lock_retries"`
	LockRetryDelay int  `yaml:"lock_retry_delay"`
}

// Config is the top-level configuration for the migration.
type Config struct {
	Source      BackendConfig `yaml:"source"`
	Destination BackendConfig `yaml:"destination"`
	Options     Options       `yaml:"options"`
}

// Load reads and parses a YAML config file from the given path.
func Load(path string) (*Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("reading config file %q: %w", path, err)
	}

	cfg := &Config{}
	if err := yaml.Unmarshal(data, cfg); err != nil {
		return nil, fmt.Errorf("parsing config file %q: %w", path, err)
	}

	if err := cfg.validate(); err != nil {
		return nil, fmt.Errorf("invalid config: %w", err)
	}

	cfg.setDefaults()
	return cfg, nil
}

// validate ensures required fields are present and values are sensible.
func (c *Config) validate() error {
	if c.Source.Type == "" {
		return fmt.Errorf("source.type is required")
	}
	if c.Source.Bucket == "" {
		return fmt.Errorf("source.bucket is required")
	}
	if c.Source.Key == "" {
		return fmt.Errorf("source.key is required")
	}
	if c.Source.Region == "" {
		return fmt.Errorf("source.region is required")
	}
	if c.Destination.Type == "" {
		return fmt.Errorf("destination.type is required")
	}
	if c.Destination.Bucket == "" {
		return fmt.Errorf("destination.bucket is required")
	}
	if c.Destination.Key == "" {
		return fmt.Errorf("destination.key is required")
	}
	if c.Destination.Region == "" {
		return fmt.Errorf("destination.region is required")
	}
	if c.Source.Type != "s3" {
		return fmt.Errorf("unsupported source backend type: %q (only s3 is supported)", c.Source.Type)
	}
	if c.Destination.Type != "s3" {
		return fmt.Errorf("unsupported destination backend type: %q (only s3 is supported)", c.Destination.Type)
	}
	return nil
}

// setDefaults fills in sensible zero-value defaults.
func (c *Config) setDefaults() {
	if c.Options.LockRetries == 0 {
		c.Options.LockRetries = 10
	}
	if c.Options.LockRetryDelay == 0 {
		c.Options.LockRetryDelay = 5
	}
}

