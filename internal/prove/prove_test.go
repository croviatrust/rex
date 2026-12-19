package prove

import (
	"context"
	"os"
	"os/exec"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestSignals(t *testing.T) {
	goTest := Options{GoTest: "TestTotal", Fail: "wrong sum"}
	const start = `{"Action":"run","Test":"TestTotal"}` + "\n"
	const fail = `{"Action":"fail","Test":"TestTotal"}` + "\n"
	const pass = `{"Action":"pass","Test":"TestTotal"}` + "\n"
	const msg = `{"Action":"output","Test":"TestTotal","Output":"wrong sum"}` + "\n"
	sub := func(s string) string { return strings.ReplaceAll(s, "TestTotal", "TestTotal/group/item") }
	for _, tc := range []struct {
		log  string
		code int
		want string
	}{
		{start + msg + fail, 1, "fail"},
		{start + sub(start+msg+fail) + fail, 1, "fail"},
		{start + sub(start+msg+pass) + fail, 1, "unknown"},
		{start + pass, 0, "pass"},
		{start + fail, 1, "unknown"},
		{start + strings.ReplaceAll(msg, "Total", "Other") + fail, 1, "unknown"},
		{start + pass, 1, "unknown"},
		{start + `{"Action":"skip","Test":"TestTotal"}`, 0, "unknown"},
		{start + pass + start + pass, 0, "unknown"},
		{"no tests to run", 0, "unknown"},
		{"build failed", 1, "unknown"},
	} {
		if got := goTest.signal([]byte(tc.log), tc.code); got != tc.want {
			t.Errorf("go signal(%q, %d) = %s, want %s", tc.log, tc.code, got, tc.want)
		}
	}
	custom := Options{Fail: "wrong sum", Pass: "correct sum"}
	for _, tc := range []struct {
		log  string
		code int
		want string
	}{
		{"wrong sum", 1, "fail"}, {"correct sum", 0, "pass"},
		{"wrong sum", 0, "unknown"}, {"wrong sum", 127, "unknown"},
		{"wrong sum correct sum", 0, "unknown"}, {"skipped", 0, "unknown"},
	} {
		if got := custom.signal([]byte(tc.log), tc.code); got != tc.want {
			t.Errorf("custom signal(%q, %d) = %s, want %s", tc.log, tc.code, got, tc.want)
		}
	}
}

func TestClassify(t *testing.T) {
	f, p, u := Observation{Exit: 1, Signal: "fail"}, Observation{Signal: "pass"}, Observation{Signal: "unknown"}
	for want, runs := range map[string][]Observation{
		"red-green": {f, p, p, f}, "already-green": {p, p, p, p},
		"still-red": {f, f, f, f}, "regression": {p, f, f, p},
		"inconsistent": {f, p, f, f}, "inconclusive": {u, p, p, u},
	} {
		if got := classify(runs); got != want {
			t.Errorf("classify(%v) = %s, want %s", runs, got, want)
		}
	}
}

func TestLimits(t *testing.T) {
	for _, path := range []string{"", ".", "../test", ".Git/index", "a//b", "/abs", `..\test`, "C:/test"} {
		if validPath(path) {
			t.Errorf("accepted path %q", path)
		}
	}
	var c capture
	_, _ = c.Write(make([]byte, 4<<20+1))
	if !c.overflow || c.buf.Len() > 4<<20 {
		t.Fatal("oversized output must be inconclusive")
	}
}

func TestStagedIsolation(t *testing.T) {
	old, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(t.TempDir()); err != nil {
		t.Fatal(err)
	}
	defer os.Chdir(old)
	g := func(args ...string) string {
		t.Helper()
		out, err := exec.Command("git", args...).CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	write := func(file, data string) {
		t.Helper()
		if err := os.WriteFile("nested/"+file, []byte(data), 0644); err != nil {
			t.Fatal(err)
		}
	}
	g("init", "-q")
	if err := os.Mkdir("nested", 0755); err != nil {
		t.Fatal(err)
	}
	write("go.mod", "module example.org/total\n\ngo 1.23\n")
	write("a.go", "package total\nconst A=0\n")
	write("b.go", "package total\nconst B=0\n")
	g("add", ".")
	base := g("write-tree")
	write("a.go", "package total\nconst A=1\n")
	write("b.go", "package total\nconst B=2\n")
	write("other file", "irrelevant\n")
	write("ignored_test.go", "//go:build ignore\n\npackage total\nimport \"testing\"\nfunc TestTotal(t *testing.T) {}\n")
	write("sum_test.go", `package total
import ("testing"; "os")
func TestTotal(t *testing.T) {
 if _, err := os.Stat("leftover"); !os.IsNotExist(err) { t.Fatal("dirty snapshot") }
 if err := os.WriteFile("leftover", nil, 0600); err != nil { t.Fatal(err) }
 t.Run("sum", func(t *testing.T) { if A+B != 3 { t.Fatal("wrong sum") } })
}`)
	g("add", ".")
	candidate := g("write-tree")
	write("a.go", "unstaged")
	write("leftover", "untouched")
	opt := Options{Base: base, Test: "nested/sum_test.go", GoTest: "TestTotal", Fail: "wrong sum",
		Timeout: time.Minute, Isolate: true}
	report := Run(context.Background(), opt)
	if report.Status != "red-green" || report.Head != candidate ||
		!reflect.DeepEqual(report.Smallest, []string{"nested/a.go", "nested/b.go"}) || len(report.Trials) != 5 {
		t.Fatalf("unexpected isolation: %+v", report)
	}
	if g("write-tree") != candidate {
		t.Fatal("changed index")
	}
	for name, want := range map[string]string{"a.go": "unstaged", "leftover": "untouched"} {
		if got, err := os.ReadFile("nested/" + name); err != nil || string(got) != want {
			t.Fatalf("changed worktree file %s", name)
		}
	}
	opt.Base = candidate
	if r := Run(context.Background(), opt); r.Status != "inconclusive" || len(r.Runs) != 0 {
		t.Fatalf("identical code: %+v", r)
	}
	opt.Base = base
	opt.Head = candidate
	opt.GoTest = "TestMissing"
	if r := Run(context.Background(), opt); r.Status != "inconclusive" || len(r.Trials) != 0 {
		t.Fatalf("missing test: %+v", r)
	}
	opt.GoTest, opt.Test = "TestTotal", "nested/ignored_test.go"
	if r := Run(context.Background(), opt); r.Status != "inconclusive" || !strings.Contains(r.Reason, "excluded") {
		t.Fatalf("excluded file: %+v", r)
	}
}
