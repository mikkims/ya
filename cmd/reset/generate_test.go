package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestGenerateReset(t *testing.T) {
	binary := filepath.Join(t.TempDir(), "reset")
	cmd := exec.Command("go", "build", "-buildvcs=false", "-o", binary, ".")
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("build generator: %v\n%s", err, output)
	}
	dir := t.TempDir()
	files := map[string]string{
		"go.mod": "module example.com/resetfixture\n\ngo 1.26.6\n",
		"fixture.go": `package fixture
// generate:reset
type Item struct { Number int; Slice []int; Map map[string]int; Ptr *int }
`,
		"fixture_test.go": `package fixture
import "testing"
func TestReset(t *testing.T) {
 n := 42
 m := map[string]int{"x": 1}
 s := make([]int, 2, 8)
 v := Item{Number: 1, Slice: s, Map: m, Ptr: &n}
 v.Reset()
 if v.Number != 0 || len(v.Slice) != 0 || cap(v.Slice) != 8 || len(m) != 0 || v.Ptr != &n || n != 0 { t.Fatalf("unexpected reset: %+v, n=%d", v, n) }
 var nilItem *Item
 nilItem.Reset()
}
`,
	}
	for name, contents := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(contents), 0644); err != nil {
			t.Fatal(err)
		}
	}
	run := func(name string, args ...string) {
		t.Helper()
		cmd := exec.Command(name, args...)
		cmd.Dir = dir
		if output, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%s: %v\n%s", name, err, output)
		}
	}
	run(binary)
	generated := filepath.Join(dir, "reset.gen.go")
	first, err := os.ReadFile(generated)
	if err != nil {
		t.Fatal(err)
	}
	run(binary)
	second, err := os.ReadFile(generated)
	if err != nil {
		t.Fatal(err)
	}
	if string(first) != string(second) {
		t.Fatal("generation is not deterministic")
	}
	run("go", "test", "./...")
}
