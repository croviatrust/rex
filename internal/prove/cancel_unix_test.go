//go:build unix

package prove

import (
	"bufio"
	"context"
	"io"
	"os"
	"os/exec"
	"testing"
	"time"
)

func TestCancelAlsoStopsChild(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	// Only the child holds the output pipe after the shell is killed.
	cmd := exec.CommandContext(ctx, "sh", "-c", `sh -c 'echo ready; exec sleep 15' & wait`)
	cancelTree(cmd)
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	defer w.Close()
	if err := r.SetReadDeadline(time.Now().Add(5 * time.Second)); err != nil {
		t.Fatal(err)
	}
	cmd.Stdout = w
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	w.Close()
	reader := bufio.NewReader(r)
	if line, err := reader.ReadString('\n'); err != nil || line != "ready\n" {
		t.Fatalf("child did not start: %q %v", line, err)
	}
	cancel()
	if err := cmd.Wait(); err == nil {
		t.Fatal("canceled command succeeded")
	}
	if _, err := reader.ReadByte(); err != io.EOF {
		t.Fatalf("child still holds the output pipe: %v", err)
	}
}
