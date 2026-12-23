package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"

	"github.com/learning-developer555/go-healthcare-denial-triage/internal/triage"
)

func main() {
	if err := run(os.Args[1:], os.Stdout, os.Stderr); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(args []string, output, diagnostics io.Writer) error {
	flags := flag.NewFlagSet("triage", flag.ContinueOnError)
	flags.SetOutput(diagnostics)
	claimsPath := flags.String("claims", "", "submitted claim lines CSV")
	remittancesPath := flags.String("remittances", "", "payer remittance lines CSV")
	authorizationsPath := flags.String("authorizations", "", "administrative authorization records CSV")
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if *claimsPath == "" || *remittancesPath == "" || *authorizationsPath == "" || flags.NArg() != 0 {
		flags.Usage()
		return errors.New("provide all three CSV paths")
	}

	claims, err := os.Open(*claimsPath)
	if err != nil {
		return fmt.Errorf("open claims: %w", err)
	}
	defer claims.Close()

	remittances, err := os.Open(*remittancesPath)
	if err != nil {
		return fmt.Errorf("open remittances: %w", err)
	}
	defer remittances.Close()

	authorizations, err := os.Open(*authorizationsPath)
	if err != nil {
		return fmt.Errorf("open authorizations: %w", err)
	}
	defer authorizations.Close()

	batch, err := triage.ReadBatch(claims, remittances, authorizations)
	if err != nil {
		return err
	}
	encoder := json.NewEncoder(output)
	encoder.SetIndent("", "  ")
	return encoder.Encode(triage.BuildQueue(batch))
}
