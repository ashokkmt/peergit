package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"time"

	"peergit/internal/identity"
	"peergit/internal/platform/config"
	"peergit/internal/platform/database"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) == 0 || args[0] != "bootstrap" {
		return errors.New("usage: admin bootstrap --college <college-slug> --email <college-admin-email>")
	}
	flags := flag.NewFlagSet("bootstrap", flag.ContinueOnError)
	college := flags.String("college", "", "college slug (seeded by the platform operator)")
	email := flags.String("email", "", "designated college administrator email")
	if err := flags.Parse(args[1:]); err != nil {
		return err
	}
	if *college == "" || *email == "" || flags.NArg() != 0 {
		return errors.New("usage: admin bootstrap --college <college-slug> --email <college-admin-email>")
	}
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	if cfg.DatabaseURL == "" {
		return errors.New("DATABASE_URL is required")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	pool, err := database.Open(ctx, cfg.DatabaseURL, cfg.DatabaseMax)
	if err != nil {
		return err
	}
	defer pool.Close()
	key := cfg.VerificationEmailKey
	created, err := identity.BootstrapCollegeAdmin(ctx, pool, *college, *email, key)
	if err != nil {
		return err
	}
	if created {
		fmt.Printf("College admin setup email queued for %s. The recipient must use the setup link before signing in.\n", *email)
	} else {
		fmt.Println("This college administrator has already completed setup.")
	}
	return nil
}
