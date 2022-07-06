package backend

import (
	"bytes"
	"crypto/md5"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"

	"github.com/aws/aws-sdk-go/aws"
	"github.com/aws/aws-sdk-go/aws/credentials"
	"github.com/aws/aws-sdk-go/aws/session"
	"github.com/aws/aws-sdk-go/service/s3"
	"github.com/cmendezdev/terraform-state-migrator/internal/config"
)

// s3Backend implements the Backend interface for S3-stored Terraform state.
type s3Backend struct {
	client   *s3.S3
	bucket   string
	key      string
	region   string
}

// newS3Backend creates an S3 backend from configuration.
func newS3Backend(cfg config.BackendConfig) (*s3Backend, error) {
	awsCfg := &aws.Config{
		Region: aws.String(cfg.Region),
	}

	if cfg.Profile != "" {
		awsCfg.Credentials = credentials.NewSharedCredentials("", cfg.Profile)
	}

	sess, err := session.NewSession(awsCfg)
	if err != nil {
		return nil, fmt.Errorf("creating AWS session for s3://%s/%s: %w", cfg.Bucket, cfg.Key, err)
	}

	return &s3Backend{
		client: s3.New(sess),
		bucket: cfg.Bucket,
		key:    cfg.Key,
		region: cfg.Region,
	}, nil
}

// Get downloads the state file from S3 and parses the critical metadata fields.
func (b *s3Backend) Get() (*StateData, error) {
	input := &s3.GetObjectInput{
		Bucket: aws.String(b.bucket),
		Key:    aws.String(b.key),
	}

	output, err := b.client.GetObject(input)
	if err != nil {
		return nil, fmt.Errorf("downloading state from s3://%s/%s: %w", b.bucket, b.key, err)
	}
	defer output.Body.Close()

	raw, err := io.ReadAll(output.Body)
	if err != nil {
		return nil, fmt.Errorf("reading state body from s3://%s/%s: %w", b.bucket, b.key, err)
	}

	hash := md5.Sum(raw)
	hashStr := hex.EncodeToString(hash[:])

	var envelope struct {
		Serial  int    `json:"serial"`
		Lineage string `json:"lineage"`
	}
	if err := json.Unmarshal(raw, &envelope); err != nil {
		return nil, fmt.Errorf("parsing state JSON from s3://%s/%s: %w", b.bucket, b.key, err)
	}

	return &StateData{
		RawJSON:     raw,
		ContentHash: hashStr,
		Serial:      envelope.Serial,
		Lineage:     envelope.Lineage,
	}, nil
}

// Put uploads the state to S3. It writes atomically at the S3 API level.
func (b *s3Backend) Put(data *StateData) error {
	input := &s3.PutObjectInput{
		Bucket:       aws.String(b.bucket),
		Key:          aws.String(b.key),
		Body:         bytes.NewReader(data.RawJSON),
		ContentType:  aws.String("application/json"),
		ContentMD5:   aws.String(data.ContentHash),
		StorageClass: aws.String("STANDARD"),
	}

	_, err := b.client.PutObject(input)
	if err != nil {
		return fmt.Errorf("uploading state to s3://%s/%s: %w", b.bucket, b.key, err)
	}

	return nil
}

// Delete removes the state object from S3. Used for source cleanup after migration.
func (b *s3Backend) Delete() error {
	input := &s3.DeleteObjectInput{
		Bucket: aws.String(b.bucket),
		Key:    aws.String(b.key),
	}

	_, err := b.client.DeleteObject(input)
	if err != nil {
		return fmt.Errorf("deleting state from s3://%s/%s: %w", b.bucket, b.key, err)
	}

	return nil
}

// String returns the S3 URI for this backend.
func (b *s3Backend) String() string {
	return fmt.Sprintf("s3://%s/%s", b.bucket, b.key)
}

