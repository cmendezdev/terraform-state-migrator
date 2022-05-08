# terraform-state-migrator

A tool for migrating Terraform state between S3 backends with zero downtime. Built because manually moving state files between AWS accounts is the kind of ops work that feels like it should be a one-liner, but somehow always ends up being a 2 AM incident.

## What it does

- Downloads your Terraform state from a source S3 bucket
- Holds a DynamoDB lock (the same one Terraform uses) so nobody can `terraform apply` while the migration is in flight
- Uploads the state to a destination S3 bucket
- Verifies the destination matches byte-for-byte
- Optionally cleans up the source state

The entire process takes a few seconds. Your Terraform pipelines can keep running before and after with no gap.

## Tech stack

- Go 1.18
- AWS SDK for Go v1 (the v1.44.x line, matching what Terraform 1.1 used internally)
- DynamoDB for state locking (same schema Terraform expects)
- YAML-based configuration

## Prerequisites

- Go 1.18 or later (to build from source)
- AWS credentials configured (either via environment variables, `~/.aws/credentials`, or IAM roles)
- A DynamoDB table for state locking (optional but strongly recommended for production)
- The destination S3 bucket must already exist

## Installation

```bash
git clone https://github.com/cmendezdev/terraform-state-migrator.git
cd terraform-state-migrator
go build -o terraform-state-migrator ./cmd/migrator/
```

Or install directly:

```bash
go install github.com/cmendezdev/terraform-state-migrator/cmd/migrator@latest
```

## Quick start

1. Copy the example config and edit it:

```bash
cp config.example.yaml config.yaml
```

2. Fill in your source and destination S3 bucket details:

```yaml
source:
  type: s3
  bucket: old-terraform-state
  key: production/terraform.tfstate
  region: us-east-1
  lock_table: terraform-locks   # optional, but use it

destination:
  type: s3
  bucket: new-terraform-state
  key: production/terraform.tfstate
  region: us-west-2
```

3. Run a dry run to make sure everything connects:

```bash
./terraform-state-migrator -config config.yaml -dry-run
```

4. Execute the migration:

```bash
./terraform-state-migrator -config config.yaml
```

## Usage

```
terraform-state-migrator [flags]

Flags:
  -config string    Path to YAML configuration file (default "config.yaml")
  -dry-run          Validate configuration and backends without migrating
  -version          Print version and exit
```

## Configuration reference

| Field | Type | Required | Description |
|---|---|---|---|
| `source.type` | string | yes | Backend type, currently only `s3` |
| `source.bucket` | string | yes | S3 bucket name |
| `source.key` | string | yes | Object key for the state file |
| `source.region` | string | yes | AWS region |
| `source.lock_table` | string | no | DynamoDB table for state locking |
| `source.profile` | string | no | AWS named profile |
| `destination.*` | - | yes | Same structure as source |
| `options.cleanup_source` | bool | no | Delete source state after migration (default: false) |
| `options.lock_retries` | int | no | Max lock attempts (default: 10) |
| `options.lock_retry_delay` | int | no | Seconds between lock attempts (default: 5) |

## Architecture

The tool follows a straightforward pipeline:

```
Lock source state (DynamoDB)
  -> Download from source (S3 GetObject)
  -> Validate (check serial, lineage, size)
  -> Upload to destination (S3 PutObject)
  -> Verify destination (S3 GetObject + compare hash)
  -> Release lock (DynamoDB DeleteItem)
  -> Optional: Delete source (S3 DeleteObject)
```

The lock uses the exact same DynamoDB schema that Terraform's native S3 backend uses (partition key `LockID`, with a condition expression on `attribute_not_exists`). This means if someone runs `terraform apply` during the migration, they will hit the lock and wait, just like they would for any concurrent Terraform operation.

## Design notes and caveats

The thing I'm still not totally sure about is the cleanup step. Right now `cleanup_source` defaults to `false`, and I think that's the right call. If you leave the old state sitting in the source bucket, you can always roll back by pointing your Terraform config at the old backend. Once you delete it, there's no undo. But leaving stale state around is its own kind of mess. I went back and forth on this for a while and landed on "make deletion explicit."

Another sharp edge: if the source and destination buckets are in different AWS accounts, you need credentials that can read from the source and write to the destination simultaneously. I handle this via named profiles (`source.profile` / `destination.profile`), but cross-account IAM setup is still on you. I've seen people get tripped up by S3 bucket policies that allow GetObject but not the associated KMS key. The error messages from the AWS SDK are not always helpful here.

The locking mechanism is best-effort. If your DynamoDB table doesn't exist or you don't configure a lock table, the tool will proceed without locking and print a warning. In practice, scheduling a brief maintenance window and running this tool during it has been a reliable approach even without DynamoDB locks. But I wouldn't recommend skipping the lock table if you have active CI/CD pipelines.

## License

MIT - see [LICENSE](LICENSE)

