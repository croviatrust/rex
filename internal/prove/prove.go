// Package prove compares one regression check against two immutable Git inputs.
package prove

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"rexrun.dev/rex/internal/detect"
)

type Options struct {
	Base, Head string
	Test       string
	GoTest     string
	Isolate    bool
	Fail, Pass string
	Command    []string
	Timeout    time.Duration
}

type Observation struct {
	Side   string `json:"side"`
	Exit   int    `json:"exit"`
	Signal string `json:"signal"`
}

type Report struct {
	Status   string        `json:"status"`
	Reason   string        `json:"reason,omitempty"`
	Base     string        `json:"base_tree,omitempty"`
	Head     string        `json:"candidate_tree,omitempty"`
	Test     string        `json:"test"`
	Blob     string        `json:"test_blob,omitempty"`
	GoTest   string        `json:"go_test,omitempty"`
	Runs     []Observation `json:"runs"`
	Changes  []string      `json:"changes,omitempty"`
	Trials   []Trial       `json:"trials,omitempty"`
	Smallest []string      `json:"smallest_passing_set,omitempty"`
}

func Run(ctx context.Context, opt Options) Report {
	r := Report{Status: "inconclusive", Test: opt.Test, GoTest: opt.GoTest}
	if err := r.compare(ctx, opt); err != nil {
		r.Status = "inconclusive"
		r.Reason = err.Error()
	}
	return r
}

func (r *Report) compare(ctx context.Context, opt Options) error {
	if opt.Timeout <= 0 || opt.Base == "" || !validPath(opt.Test) {
		return errors.New("specify --test with a repository-relative file, a base and a positive timeout")
	}
	if opt.GoTest != "" {
		if len(opt.Command) != 0 || opt.Pass != "" || !strings.HasSuffix(opt.Test, "_test.go") ||
			!regexp.MustCompile(`^Test[A-Za-z0-9_]*$`).MatchString(opt.GoTest) {
			return errors.New("--go requires a top-level TestName and a _test.go file; omit --pass and custom command")
		}
		opt.Command = []string{"go", "test", "-json", "-count=1", "-run", "^" + opt.GoTest + "$", "."}
	} else if strings.TrimSpace(opt.Fail) == "" || strings.TrimSpace(opt.Pass) == "" ||
		strings.Contains(opt.Fail, opt.Pass) || strings.Contains(opt.Pass, opt.Fail) {
		return errors.New("provide distinct, non-overlapping --fail and --pass output markers")
	}
	prefix, err := git(ctx, "rev-parse", "--show-prefix")
	if err != nil || len(bytes.TrimSuffix(prefix, []byte("\n"))) != 0 {
		return errors.New("run rex prove at the root of a Git repository")
	}
	if r.Base, err = resolve(ctx, opt.Base); err != nil {
		return fmt.Errorf("resolve base: %w", err)
	}
	if r.Head, err = resolve(ctx, opt.Head); err != nil {
		return fmt.Errorf("resolve candidate: %w", err)
	}
	before, err := readTree(ctx, r.Base)
	if err != nil {
		return err
	}
	after, err := readTree(ctx, r.Head)
	if err != nil {
		return err
	}
	test, ok := after[opt.Test]
	if !ok {
		return errors.New("test missing from candidate: stage it or specify --head")
	}
	r.Blob = test.ID
	before[opt.Test] = test
	if maps.Equal(before, after) {
		return errors.New("no change outside the test file: stage the fix or specify --head")
	}
	if opt.Isolate {
		r.Changes = changes(before, after)
		if len(r.Changes) > 4 {
			return errors.New("--isolate accepts up to four changed paths besides the test; narrow the candidate")
		}
	}

	// Reverse the order on the second pair; always start from fresh files.
	for _, side := range []string{"base", "candidate", "candidate", "base"} {
		files := before
		if side == "candidate" {
			files = after
		}
		if err := r.observe(ctx, &opt, side, files); err != nil {
			return err
		}
	}
	r.Status = classify(r.Runs)
	if r.Status == "red-green" && opt.Isolate {
		return r.isolate(ctx, &opt, before, after)
	}
	if r.Status == "inconclusive" {
		r.Reason = "missing or contradictory test evidence; check test selection, dependencies and output markers"
	}
	return nil
}

// Bound memory and never send raw project output to the JSON consumer.
type capture struct {
	buf      bytes.Buffer
	overflow bool
}

func (c *capture) Write(p []byte) (int, error) {
	if c.overflow || c.buf.Len()+len(p) > 4<<20 {
		c.overflow = true
		return len(p), nil
	}
	return c.buf.Write(p)
}

func checkGoFile(ctx context.Context, dir, name, test string) error {
	// Filename suffixes, build constraints and GOFLAGS can exclude a file
	// even if another file in the package defines a test with the same name.
	list := exec.CommandContext(ctx, "go", "list", "-e", "-json=TestGoFiles,XTestGoFiles", ".")
	cancelTree(list)
	list.Dir = dir
	data, err := list.Output()
	var pkg struct{ TestGoFiles, XTestGoFiles []string }
	if err != nil || json.Unmarshal(data, &pkg) != nil {
		return errors.New("could not determine active Go test files")
	}
	if !slices.Contains(pkg.TestGoFiles, name) && !slices.Contains(pkg.XTestGoFiles, name) {
		return errors.New("supplied Go test file is excluded from this build")
	}
	file, err := parser.ParseFile(token.NewFileSet(), filepath.Join(dir, name), nil, parser.SkipObjectResolution)
	if err != nil {
		return errors.New("could not parse candidate test file")
	}
	for _, decl := range file.Decls {
		if fn, ok := decl.(*ast.FuncDecl); ok && fn.Recv == nil && fn.Name.Name == test {
			return nil
		}
	}
	return errors.New("named Go test is not declared in the supplied test file")
}

func (r *Report) observe(ctx context.Context, opt *Options, side string, files tree) error {
	dir, err := os.MkdirTemp("", "rex-prove-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	if err := files.materialize(ctx, dir); err != nil {
		return err
	}
	if len(opt.Command) == 0 {
		opt.Command = strings.Fields(detect.Detect(dir).Commands[detect.VerbTest])
		if len(opt.Command) == 0 {
			return errors.New("no test command detected on base; supply one after --")
		}
	}
	ctx, cancel := context.WithTimeout(ctx, opt.Timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, opt.Command[0], opt.Command[1:]...)
	cancelTree(cmd)
	cmd.Dir = dir
	if opt.GoTest != "" {
		cmd.Dir = filepath.Join(dir, filepath.Dir(opt.Test))
		if err := checkGoFile(ctx, cmd.Dir, filepath.Base(opt.Test), opt.GoTest); err != nil {
			return err
		}
	}
	var output capture
	cmd.Stdout, cmd.Stderr = &output, &output
	err = cmd.Run()
	run := Observation{Side: side, Exit: -1, Signal: "unknown"}
	defer func() { r.Runs = append(r.Runs, run) }()
	if ctx.Err() != nil {
		return fmt.Errorf("%s test interrupted: %w", side, ctx.Err())
	}
	var exit *exec.ExitError
	if err != nil && !errors.As(err, &exit) {
		return fmt.Errorf("run %s test: %w", side, err)
	}
	run.Exit = cmd.ProcessState.ExitCode()
	if output.overflow {
		return errors.New("test output exceeded 4 MiB; narrow the check")
	}
	run.Signal = opt.signal(output.buf.Bytes(), run.Exit)
	return nil
}

func (opt Options) signal(data []byte, code int) string {
	fail := opt.Fail != "" && bytes.Contains(data, []byte(opt.Fail))
	pass := opt.Pass != "" && bytes.Contains(data, []byte(opt.Pass))
	if opt.GoTest != "" {
		var started, ended, matched bool
		subtestMatches := make(map[string]bool)
		for _, line := range bytes.Split(data, []byte("\n")) {
			var e struct{ Action, Test, Output string }
			if json.Unmarshal(line, &e) != nil {
				continue
			}
			if e.Test != opt.GoTest {
				if started && !ended && strings.HasPrefix(e.Test, opt.GoTest+"/") {
					if e.Action == "output" && strings.Contains(e.Output, opt.Fail) {
						subtestMatches[e.Test] = true
					}
					if e.Action == "fail" && subtestMatches[e.Test] {
						matched = true
					}
				}
				continue
			}
			switch e.Action {
			case "output":
				matched = matched || strings.Contains(e.Output, opt.Fail)
			case "run":
				if started {
					return "unknown"
				}
				started = true
			case "pass", "fail", "skip":
				if !started || ended {
					return "unknown"
				}
				ended = true
				pass = e.Action == "pass"
				fail = e.Action == "fail" && (opt.Fail == "" || matched)
			}
		}
		if !ended {
			return "unknown"
		}
	}
	if code == 0 && pass && !fail {
		return "pass"
	}
	if code > 0 && code < 126 && fail && !pass {
		return "fail"
	}
	return "unknown"
}

func classify(runs []Observation) string {
	if len(runs) != 4 {
		return "inconclusive"
	}
	for _, run := range runs {
		if run.Signal == "unknown" {
			return "inconclusive"
		}
	}
	if runs[0] != runs[3] || runs[1] != runs[2] {
		return "inconsistent"
	}
	if runs[0].Signal == "fail" {
		if runs[1].Signal == "pass" {
			return "red-green"
		}
		return "still-red"
	}
	if runs[1].Signal == "pass" {
		return "already-green"
	}
	return "regression"
}
