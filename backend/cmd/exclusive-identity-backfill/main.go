package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"time"

	_ "github.com/lib/pq"
)

func main() {
	if err := run(context.Background(), os.Args[1:], os.Getenv, sql.Open, os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string, getenv func(string) string, open func(string, string) (*sql.DB, error), out io.Writer) error {
	flags := flag.NewFlagSet("exclusive-identity-backfill", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	apply := flags.Bool("apply", false, "write conflict-free missing identities after a locked rescan")
	timeout := flags.Duration("timeout", 30*time.Second, "overall timeout (up to 5m)")
	help := flags.Bool("help", false, "show usage")
	if err := flags.Parse(args); err != nil || flags.NArg() != 0 {
		return errors.New("invalid arguments; use -help")
	}
	if *help {
		_, err := fmt.Fprintln(out, "Usage: exclusive-identity-backfill [-apply] [-timeout 30s]\nDefault: read-only preview. Connection: EXCLUSIVE_IDENTITY_DATABASE_URL only.\n-apply briefly locks accounts and shared_pool_accounts, rescans every live account, then fills only unchanged conflict-free missing identities. Output never includes credentials or identities.")
		return err
	}
	if *timeout <= 0 || *timeout > 5*time.Minute {
		return errors.New("timeout must be greater than zero and at most 5m")
	}
	dsn := getenv("EXCLUSIVE_IDENTITY_DATABASE_URL")
	if dsn == "" {
		return errors.New("EXCLUSIVE_IDENTITY_DATABASE_URL is required")
	}
	db, err := open("postgres", dsn)
	if err != nil {
		return errors.New("database connection configuration failed")
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	ctx, cancel := context.WithTimeout(ctx, *timeout)
	defer cancel()
	report, err := executeBackfill(ctx, db, *apply)
	if err != nil {
		return err
	}
	encoder := json.NewEncoder(out)
	encoder.SetIndent("", "  ")
	return encoder.Encode(report)
}
