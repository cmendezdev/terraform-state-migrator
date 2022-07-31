// Package lock provides state locking primitives for zero-downtime migrations.
//
// The lock system uses DynamoDB with the same schema Terraform uses natively
// for its S3 state locking. This ensures compatibility: a migration lock
// blocks Terraform runs, and an active Terraform lock blocks migration.
package lock

import (
	"fmt"
	"time"
)

// Info describes a state lock that has been acquired.
type Info struct {
	// ID is a unique identifier for this lock instance.
	ID string
	// Operation describes what is holding the lock (e.g., "terraform-state-migrator").
	Operation string
	// AcquiredAt is the timestamp when the lock was obtained.
	AcquiredAt time.Time
}

// Locker defines the contract for acquiring and releasing state locks.
type Locker interface {
	// Lock acquires an exclusive lock on the state. It blocks until the lock
	// is acquired or the context is cancelled / max retries exhausted.
	Lock() (*Info, error)
	// Unlock releases a previously acquired lock.
	Unlock(info *Info) error
	// String returns a human-readable description of the lock target.
	String() string
}

// NewDynamoDBLocker creates a Locker backed by DynamoDB.
// The table must use the same schema Terraform expects:
//   - Partition key: LockID (String)
//   - The item has fields: Info (JSON blob with operation metadata)
func NewDynamoDBLocker(region, table, bucket, key string, maxRetries int, retryDelay time.Duration) (Locker, error) {
	return newDynamoDBLocker(region, table, bucket, key, maxRetries, retryDelay)
}

// LockID builds the canonical lock identifier that Terraform uses.
// Format: <bucket>/<key>-md5
func LockID(bucket, key string) string {
	return fmt.Sprintf("%s/%s-md5", bucket, key)
}

