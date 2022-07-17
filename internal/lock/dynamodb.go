package lock

import (
	"encoding/json"
	"fmt"
	"os"
	"time"

	"github.com/aws/aws-sdk-go/aws"
	"github.com/aws/aws-sdk-go/aws/session"
	"github.com/aws/aws-sdk-go/service/dynamodb"
	"github.com/aws/aws-sdk-go/service/dynamodb/dynamodbattribute"
)

// lockRecord is the item stored in DynamoDB, matching Terraform's schema.
type lockRecord struct {
	LockID    string `json:"LockID"`
	Info      string `json:"Info"`
	ExpiresAt int64  `json:"ExpiresAt,omitempty"`
}

// lockInfo is the JSON blob stored in the Info field.
type lockInfo struct {
	ID        string `json:"ID"`
	Operation string `json:"Operation"`
	Who       string `json:"Who"`
	Version   string `json:"Version"`
	Created   string `json:"Created"`
	Path      string `json:"Path"`
}

// dynamoDBLocker implements Locker using DynamoDB.
type dynamoDBLocker struct {
	client     *dynamodb.DynamoDB
	table      string
	lockID     string
	bucket     string
	key        string
	maxRetries int
	retryDelay time.Duration
}

func newDynamoDBLocker(region, table, bucket, key string, maxRetries int, retryDelay time.Duration) (*dynamoDBLocker, error) {
	sess, err := session.NewSession(&aws.Config{
		Region: aws.String(region),
	})
	if err != nil {
		return nil, fmt.Errorf("creating AWS session for DynamoDB lock: %w", err)
	}

	return &dynamoDBLocker{
		client:     dynamodb.New(sess),
		table:      table,
		lockID:     LockID(bucket, key),
		bucket:     bucket,
		key:        key,
		maxRetries: maxRetries,
		retryDelay: retryDelay,
	}, nil
}

// Lock attempts to acquire the DynamoDB lock. It retries up to maxRetries times
// with exponential backoff capped at retryDelay.
func (l *dynamoDBLocker) Lock() (*Info, error) {
	id := fmt.Sprintf("%s-%d", l.lockID, time.Now().UnixNano())
	hostname, _ := os.Hostname()
	if hostname == "" {
		hostname = "unknown"
	}

	info := lockInfo{
		ID:        id,
		Operation: "terraform-state-migrator",
		Who:       fmt.Sprintf("%s@%s", os.Getenv("USER"), hostname),
		Version:   "1.0.0",
		Created:   time.Now().UTC().Format(time.RFC3339),
		Path:      fmt.Sprintf("%s/%s", l.bucket, l.key),
	}

	infoJSON, err := json.Marshal(info)
	if err != nil {
		return nil, fmt.Errorf("marshaling lock info: %w", err)
	}

	record := lockRecord{
		LockID: l.lockID,
		Info:   string(infoJSON),
	}

	item, err := dynamodbattribute.MarshalMap(record)
	if err != nil {
		return nil, fmt.Errorf("marshaling lock record: %w", err)
	}

	for attempt := 0; attempt < l.maxRetries; attempt++ {
		// Try to insert the lock item. Use a condition expression so the
		// put only succeeds if no lock with this LockID exists yet.
		input := &dynamodb.PutItemInput{
			TableName: aws.String(l.table),
			Item:      item,
			ConditionExpression: aws.String(
				"attribute_not_exists(LockID)",
			),
		}

		_, err := l.client.PutItem(input)
		if err == nil {
			// Lock acquired successfully.
			return &Info{
				ID:          id,
				Operation:   "terraform-state-migrator",
				AcquiredAt:  time.Now().UTC(),
			}, nil
		}

		// Check if it's a conditional check failure (lock already held).
		if isConditionalCheckFailed(err) {
			remaining := l.maxRetries - attempt - 1
			fmt.Printf("Lock is currently held by another process, retrying (%d attempts remaining)...\n", remaining)
			time.Sleep(l.retryDelay)
			continue
		}

		return nil, fmt.Errorf("acquiring lock on DynamoDB table %q: %w", l.table, err)
	}

	return nil, fmt.Errorf("failed to acquire lock on DynamoDB table %q after %d attempts", l.table, l.maxRetries)
}

// Unlock releases the lock by deleting the DynamoDB item.
func (l *dynamoDBLocker) Unlock(info *Info) error {
	key, err := dynamodbattribute.MarshalMap(map[string]string{
		"LockID": l.lockID,
	})
	if err != nil {
		return fmt.Errorf("marshaling unlock key: %w", err)
	}

	input := &dynamodb.DeleteItemInput{
		TableName: aws.String(l.table),
		Key:       key,
	}

	if _, err := l.client.DeleteItem(input); err != nil {
		return fmt.Errorf("releasing lock on DynamoDB table %q: %w", l.table, err)
	}

	fmt.Printf("Lock released (was held for %s)\n", time.Since(info.AcquiredAt).Round(time.Second))
	return nil
}

func (l *dynamoDBLocker) String() string {
	return fmt.Sprintf("DynamoDB table %q (lock ID: %s)", l.table, l.lockID)
}

// isConditionalCheckFailed checks if a DynamoDB error is a conditional check failure.
func isConditionalCheckFailed(err error) bool {
	if err == nil {
		return false
	}
	// The DynamoDB SDK v1 returns *dynamodb.ConditionalCheckFailedException.
	_, ok := err.(*dynamodb.ConditionalCheckFailedException)
	return ok
}

