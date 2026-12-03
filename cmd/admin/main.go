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
	if len(args) == 0 {
		return usage()
	}
	switch args[0] {
	case "college":
		return createCollege(args[1:])
	case "bootstrap":
		return bootstrap(args[1:])
	default:
		return usage()
	}
}

func usage() error {
	return errors.New("usage: admin college create --slug <college-slug> --name <college-name> | admin bootstrap --college <college-slug> --email <college-admin-email>")
}

func createCollege(args []string) error {
	if len(args) == 0 || args[0] != "create" {
		return usage()
	}
	flags := flag.NewFlagSet("college create", flag.ContinueOnError)
	slug := flags.String("slug", "", "college slug")
	name := flags.String("name", "", "college name")
	if err := flags.Parse(args[1:]); err != nil {
		return err
	}
	if *slug == "" || *name == "" || flags.NArg() != 0 {
		return usage()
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
	if err := identity.CreateCollege(ctx, pool, *slug, *name); err != nil {
		return err
	}
	fmt.Printf("College %s created and active. Add its authorized email domains from the college admin console after setup.\n", *slug)
	return nil
}

func bootstrap(args []string) error {
	flags := flag.NewFlagSet("bootstrap", flag.ContinueOnError)
	college := flags.String("college", "", "college slug")
	email := flags.String("email", "", "designated college administrator email")
	if err := flags.Parse(args); err != nil {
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
