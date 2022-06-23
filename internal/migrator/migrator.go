// Package migrator orchestrates the zero-downtime state migration between backends.
//
// The migration follows this sequence:
//  1. Acquire a lock on the source state to prevent concurrent modifications.
//  2. Download the state from the source backend.
//  3. Validate state integrity and structure.
//  4. Upload the state to the destination backend.
//  5. Verify the destination state matches what was written.
//  6. Release the source lock.
//  7. Optionally delete the source state (cleanup).
//
// If any step after locking fails, the lock is released before returning
// the error to avoid leaving the state permanently locked.
package migrator

import (
	"fmt"
	"time"

	"github.com/cmendezdev/terraform-state-migrator/internal/backend"
	"github.com/cmendezdev/terraform-state-migrator/internal/config"
	"github.com/cmendezdev/terraform-state-migrator/internal/lock"
)

// Migrator holds the runtime dependencies for performing a migration.
type Migrator struct {
	cfg    *config.Config
	src    backend.Backend
	dst    backend.Backend
	locker lock.Locker
}

// New creates a Migrator from the provided configuration.
func New(cfg *config.Config) (*Migrator, error) {
	src, err := backend.New(cfg.Source)
	if err != nil {
		return nil, fmt.Errorf("initializing source backend: %w", err)
	}

	dst, err := backend.New(cfg.Destination)
	if err != nil {
		return nil, fmt.Errorf("initializing destination backend: %w", err)
	}

	var lk lock.Locker
	if cfg.Source.LockTable != "" {
		lk, err = lock.NewDynamoDBLocker(
			cfg.Source.Region,
			cfg.Source.LockTable,
			cfg.Source.Bucket,
			cfg.Source.Key,
			cfg.Options.LockRetries,
			time.Duration(cfg.Options.LockRetryDelay)*time.Second,
		)
		if err != nil {
			return nil, fmt.Errorf("initializing lock: %w", err)
		}
	}

	return &Migrator{
		cfg:    cfg,
		src:    src,
		dst:    dst,
		locker: lk,
	}, nil
}

// Run executes the migration. It returns nil on success.
func (m *Migrator) Run() error {
	fmt.Println("=== terraform-state-migrator ===")
	fmt.Printf("Source:      %s\n", m.src)
	fmt.Printf("Destination: %s\n", m.dst)
	fmt.Println()

	// Step 1: Acquire lock on source.
	var lockInfo *lock.Info
	if m.locker != nil {
		fmt.Printf("Acquiring state lock via %s...\n", m.locker)
		var err error
		lockInfo, err = m.locker.Lock()
		if err != nil {
			return fmt.Errorf("step 1 (acquire lock): %w", err)
		}
		fmt.Println("Lock acquired successfully.")
	} else {
		fmt.Println("No lock table configured, proceeding without locking (NOT recommended for production).")
	}

	// Ensure lock is released on any error after this point.
	defer m.releaseLock(lockInfo)

	// Step 2: Download state from source.
	fmt.Println("Downloading state from source backend...")
	state, err := m.src.Get()
	if err != nil {
		return fmt.Errorf("step 2 (download source): %w", err)
	}
	fmt.Printf("Downloaded state: serial=%d, lineage=%s, size=%d bytes, md5=%s\n",
		state.Serial, state.Lineage, len(state.RawJSON), state.ContentHash)

	// Step 3: Validate state.
	if err := validateState(state); err != nil {
		return fmt.Errorf("step 3 (validate): %w", err)
	}
	fmt.Println("State validation passed.")

	// Step 4: Upload state to destination.
	fmt.Println("Uploading state to destination backend...")
	if err := m.dst.Put(state); err != nil {
		return fmt.Errorf("step 4 (upload to destination): %w", err)
	}
	fmt.Println("Upload complete.")

	// Step 5: Verify destination.
	fmt.Println("Verifying destination state...")
	dstState, err := m.dst.Get()
	if err != nil {
		return fmt.Errorf("step 5 (verify destination): %w", err)
	}
	if dstState.ContentHash != state.ContentHash {
		return fmt.Errorf("step 5 (verify destination): content hash mismatch (src=%s, dst=%s)",
			state.ContentHash, dstState.ContentHash)
	}
	if dstState.Serial != state.Serial {
		return fmt.Errorf("step 5 (verify destination): serial mismatch (src=%d, dst=%d)",
			state.Serial, dstState.Serial)
	}
	if dstState.Lineage != state.Lineage {
		return fmt.Errorf("step 5 (verify destination): lineage mismatch (src=%s, dst=%s)",
			state.Lineage, dstState.Lineage)
	}
	fmt.Println("Destination verification passed - state matches.")

	// Step 6: Release lock (via defer). But we do it explicitly here
	// so we can clean up source if the user requested it.
	if m.locker != nil && lockInfo != nil {
		fmt.Println("Releasing source lock...")
		if err := m.locker.Unlock(lockInfo); err != nil {
			return fmt.Errorf("step 6 (release lock): %w", err)
		}
		lockInfo = nil // Mark as released so defer doesn't double-unlock.
	}

	// Step 7: Optional source cleanup.
	if m.cfg.Options.CleanupSource {
		fmt.Println("Cleaning up source state (cleanup_source is enabled)...")
		if err := m.src.Delete(); err != nil {
			return fmt.Errorf("step 7 (cleanup source): %w", err)
		}
		fmt.Println("Source state deleted.")
	}

	fmt.Println("\n=== Migration complete ===")
	return nil
}

// releaseLock is a deferred helper that releases the lock if it hasn't been
// explicitly released yet. This is a safety net for error paths.
func (m *Migrator) releaseLock(info *lock.Info) {
	if m.locker == nil || info == nil {
		return
	}
	fmt.Println("Releasing lock (deferred cleanup)...")
	if err := m.locker.Unlock(info); err != nil {
		fmt.Printf("WARNING: failed to release lock during cleanup: %v\n", err)
	}
}

// validateState performs basic sanity checks on the downloaded state.
func validateState(state *backend.StateData) error {
	if len(state.RawJSON) == 0 {
		return fmt.Errorf("state file is empty")
	}
	if state.Serial < 0 {
		return fmt.Errorf("state serial is negative: %d", state.Serial)
	}
	if state.Lineage == "" {
		return fmt.Errorf("state lineage is empty")
	}
	if state.ContentHash == "" {
		return fmt.Errorf("state content hash is empty")
	}
	// Sanity check: a valid Terraform state is at least a few dozen bytes.
	if len(state.RawJSON) < 50 {
		return fmt.Errorf("state file is suspiciously small (%d bytes), refusing to migrate", len(state.RawJSON))
	}
	return nil
}

