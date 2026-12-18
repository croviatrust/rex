package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"time"

	"rexrun.dev/rex/internal/prove"
)

func runProve(args []string) error {
	var opt prove.Options
	fs := flag.NewFlagSet("prove", flag.ContinueOnError)
	fs.Usage = func() {
		fmt.Fprintln(fs.Output(), `Usage: rex prove --test FILE [flags] [-- executable args...]
Trusted projects only. Runs project code with your permissions, not in a sandbox.
Compares HEAD to staged changes unless revisions are specified.
  rex prove --test math_test.go --go TestRound
  rex prove --test test.js --fail "wrong total" --pass "total ok" -- node test.js`)
		fs.PrintDefaults()
	}
	fs.StringVar(&opt.Base, "base", "HEAD", "base revision")
	fs.StringVar(&opt.Head, "head", "", "candidate revision (default: staged index)")
	fs.StringVar(&opt.Test, "test", "", "candidate test file copied onto the base, relative to Git root")
	fs.StringVar(&opt.GoTest, "go", "", "top-level Go test name (uses go test -json -count=1)")
	fs.BoolVar(&opt.Isolate, "isolate", false, "find a smallest passing set of changed files (max 4 files, 32 runs)")
	fs.StringVar(&opt.Fail, "fail", "", "literal failure marker (optional with --go)")
	fs.StringVar(&opt.Pass, "pass", "", "literal success marker (omit with --go)")
	fs.DurationVar(&opt.Timeout, "timeout", 2*time.Minute, "timeout per test run")
	asJSON := fs.Bool("json", false, "print one structured report without test logs")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if fs.NArg() > 0 {
		if i := len(args) - fs.NArg(); i == 0 || args[i-1] != "--" {
			return errors.New("put the test command after --")
		}
		opt.Command = fs.Args()
	}
	result := prove.Run(context.Background(), opt)
	if *asJSON {
		if err := json.NewEncoder(os.Stdout).Encode(result); err != nil {
			return err
		}
	} else {
		for _, check := range result.Runs {
			fmt.Printf("%-10s %s (exit %d)\n", check.Side, check.Signal, check.Exit)
		}
		for _, trial := range result.Trials {
			fmt.Printf("subset %q:", trial.Files)
			for _, check := range trial.Runs {
				fmt.Printf(" %s", check.Signal)
			}
			fmt.Println()
		}
		if len(result.Smallest) > 0 {
			fmt.Printf("smallest passing set for this check: %q\n", result.Smallest)
		}
		if result.Reason != "" {
			fmt.Println(result.Reason)
		}
		fmt.Println(result.Status)
	}
	if result.Status != "red-green" {
		return fmt.Errorf("rex prove: %s", result.Status)
	}
	return nil
}
