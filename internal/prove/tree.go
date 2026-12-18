package prove

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"unicode/utf8"
)

type blob struct {
	ID   string `json:"blob"`
	Mode string `json:"mode"`
}

type tree map[string]blob

func git(ctx context.Context, args ...string) ([]byte, error) {
	out, err := exec.CommandContext(ctx, "git", args...).Output()
	if err != nil {
		return nil, fmt.Errorf("git %s: %w", args[0], err)
	}
	return out, nil
}

func resolve(ctx context.Context, rev string) (string, error) {
	var out []byte
	var err error
	if rev == "" {
		// Freeze the index once. No checkout, stash, or working-tree reads.
		out, err = git(ctx, "write-tree")
	} else {
		out, err = git(ctx, "rev-parse", "--verify", "--end-of-options", rev+"^{tree}")
	}
	return strings.TrimSpace(string(out)), err
}

func validPath(name string) bool {
	if !utf8.ValidString(name) || !filepath.IsLocal(name) || strings.ContainsAny(name, "\\:\x00") {
		return false
	}
	for _, part := range strings.Split(name, "/") {
		if part == "" || part == "." || part == ".." || strings.EqualFold(part, ".git") {
			return false
		}
	}
	return true
}

func readTree(ctx context.Context, id string) (tree, error) {
	raw, err := git(ctx, "ls-tree", "-rz", "--full-tree", id)
	if err != nil {
		return nil, err
	}
	files := tree{}
	for _, record := range bytes.Split(raw, []byte{0}) {
		if len(record) == 0 {
			continue
		}
		header, name, ok := strings.Cut(string(record), "\t")
		fields := strings.Fields(header)
		if !ok || len(fields) != 3 || !validPath(name) {
			return nil, fmt.Errorf("unsupported Git path %q", name)
		}
		if fields[0] != "100644" && fields[0] != "100755" {
			return nil, fmt.Errorf("unsupported Git mode %s for %q: only regular files are supported", fields[0], name)
		}
		files[name] = blob{ID: fields[2], Mode: fields[0]}
	}
	return files, nil
}

// Read raw Git blobs, not checkouts: no smudge filters or export-ignore rules.
func (t tree) materialize(ctx context.Context, dir string) error {
	var names []string
	for name := range t {
		names = append(names, name)
	}
	sort.Strings(names)
	var requests bytes.Buffer
	for _, name := range names {
		fmt.Fprintln(&requests, t[name].ID)
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	cmd := exec.CommandContext(ctx, "git", "cat-file", "--batch")
	cmd.Stdin = &requests
	out, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	r := bufio.NewReader(out)
	for _, name := range names {
		if err := t[name].write(r, filepath.Join(dir, name)); err != nil {
			cancel()
			_ = cmd.Wait()
			return fmt.Errorf("materialize %q: %w", name, err)
		}
	}
	return cmd.Wait()
}

func (b blob) write(r *bufio.Reader, dest string) error {
	header, err := r.ReadString('\n')
	if err != nil {
		return err
	}
	var id string
	var size int64
	if _, err := fmt.Sscanf(header, "%s blob %d", &id, &size); err != nil || id != b.ID || size < 0 {
		return fmt.Errorf("invalid response for blob %s", b.ID)
	}
	if err := os.MkdirAll(filepath.Dir(dest), 0755); err != nil {
		return err
	}
	mode := os.FileMode(0644)
	if b.Mode == "100755" {
		mode = 0755
	}
	f, err := os.OpenFile(dest, os.O_WRONLY|os.O_CREATE|os.O_EXCL, mode)
	if err != nil {
		return err
	}
	_, err = io.CopyN(f, r, size)
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if sep, err := r.ReadByte(); err != nil || sep != '\n' {
		return fmt.Errorf("truncated blob %s", b.ID)
	}
	return closeErr
}
