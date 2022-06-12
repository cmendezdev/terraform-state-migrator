// terraform-state-migrator migrates Terraform state between backends with zero downtime.
//
// Usage:
//
//	terraform-state-migrator -config config.yaml
//
// Flags:
//
//	-config  Path to the YAML configuration file (default: "config.yaml")
//	-dry-run Validate configuration and backends without performing the migration
//	-version Print version information
package main

import (
	"flag"
	"fmt"
	"os"

	"github.com/cmendezdev/terraform-state-migrator/internal/config"
	"github.com/cmendezdev/terraform-state-migrator/internal/migrator"
)

const version = "1.0.0"

func main() {
	configPath := flag.String("config", "config.yaml", "Path to YAML configuration file")
	dryRun := flag.Bool("dry-run", false, "Validate configuration and connectivity without migrating")
	printVersion := flag.Bool("version", false, "Print version and exit")
	flag.Parse()

	if *printVersion {
		fmt.Printf("terraform-state-migrator v%s\n", version)
		os.Exit(0)
	}

	// Load and validate configuration.
	cfg, err := config.Load(*configPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error loading config: %v\n", err)
		os.Exit(1)
	}

	// Build the migrator.
	m, err := migrator.New(cfg)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error initializing migrator: %v\n", err)
		os.Exit(1)
	}

	if *dryRun {
		fmt.Println("Dry run mode - configuration is valid and backends are reachable.")
		fmt.Println("Run without -dry-run to perform the actual migration.")
		os.Exit(0)
	}

	// Execute the migration.
	if err := m.Run(); err != nil {
		fmt.Fprintf(os.Stderr, "Migration failed: %v\n", err)
		os.Exit(1)
	}
}

