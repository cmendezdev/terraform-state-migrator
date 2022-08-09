// Package backend defines the interface for Terraform state backends.
//
// Each backend implementation is responsible for reading and writing state files
// to a specific storage system (S3, GCS, Azure Blob, etc.). The interface is
// intentionally minimal: we only need Get and Put for a migration.
package backend

import (
	"fmt"

	"github.com/cmendezdev/terraform-state-migrator/internal/config"
)

// StateData holds the raw Terraform state JSON along with its metadata.
type StateData struct {
	// RawJSON is the complete, unmodified state file content.
	RawJSON []byte
	// ContentHash is an MD5 or similar hash used for integrity checks.
	ContentHash string
	// Serial is the monotonically increasing state serial number.
	Serial int
	// Lineage is the unique identifier for this state's lineage.
	Lineage string
}

// Backend is the contract that all state storage backends must fulfill.
type Backend interface {
	// Get retrieves the current state from the backend.
	Get() (*StateData, error)
	// Put uploads state data to the backend.
	// Implementations must ensure the write is atomic or returns an error.
	Put(data *StateData) error
	// Delete removes the state from the backend.
	// This is used for cleanup after a successful migration.
	Delete() error
	// String returns a human-readable identifier for this backend (e.g., "s3://bucket/key").
	String() string
}

// New creates a Backend from the provided configuration.
func New(cfg config.BackendConfig) (Backend, error) {
	switch cfg.Type {
	case "s3":
		return newS3Backend(cfg)
	default:
		return nil, fmt.Errorf("unknown backend type: %q", cfg.Type)
	}
}

