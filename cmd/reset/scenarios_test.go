package main

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func buildGenerator(t *testing.T) string {
	t.Helper()
	bin := filepath.Join(t.TempDir(), "reset")
	c := exec.Command("go", "build", "-buildvcs=false", "-o", bin, ".")
	if out, err := c.CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, out)
	}
	return bin
}

func TestRejectNonRegularSource(t *testing.T) {
	bin := buildGenerator(t)
	for _, kind := range []string{"symlink", "fifo"} {
		t.Run(kind, func(t *testing.T) {
			dir := t.TempDir()
			put(t, dir, "go.mod", "module example.test/m\n\ngo 1.26.6\n")
			const source = "package p\n// generate:reset\ntype T struct{}\n"
			const previous = generatedHeader + "package p\nfunc (*T) Reset() {}\n"
			put(t, dir, "p.go", source)
			put(t, dir, "reset.gen.go", previous)
			target := filepath.Join(dir, "target")
			put(t, dir, "target", "unchanged")
			path := filepath.Join(dir, "input.go")
			if kind == "symlink" {
				if err := os.Symlink(target, path); err != nil {
					t.Skipf("symlink unavailable: %v", err)
				}
			} else {
				mkfifo, err := exec.LookPath("mkfifo")
				if err != nil {
					t.Skipf("mkfifo unavailable: %v", err)
				}
				ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
				defer cancel()
				if out, err := exec.CommandContext(ctx, mkfifo, path).CombinedOutput(); err != nil {
					t.Fatalf("mkfifo: %v: %s", err, out)
				}
			}
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			cmd := exec.CommandContext(ctx, bin)
			cmd.Dir = dir
			out, err := cmd.CombinedOutput()
			if ctx.Err() != nil {
				t.Fatalf("generator did not reject %s promptly: %v", kind, ctx.Err())
			}
			if err == nil || !strings.Contains(string(out), "source is not a regular file") {
				t.Fatalf("expected source type error: %v: %s", err, out)
			}
			for name, want := range map[string]string{"p.go": source, "reset.gen.go": previous, "target": "unchanged"} {
				got, err := os.ReadFile(filepath.Join(dir, name))
				if err != nil || string(got) != want {
					t.Fatalf("%s changed: %v", name, err)
				}
			}
			info, err := os.Lstat(path)
			if err != nil || (kind == "symlink" && info.Mode()&os.ModeSymlink == 0) || (kind == "fifo" && info.Mode()&os.ModeNamedPipe == 0) {
				t.Fatalf("%s source changed: %v", kind, err)
			}
		})
	}
}
func put(t *testing.T, dir, name, content string) {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.MkdirAll(filepath.Dir(p), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0644); err != nil {
		t.Fatal(err)
	}
}
func invoke(t *testing.T, dir, bin string) (string, error) {
	t.Helper()
	c := exec.Command(bin)
	c.Dir = dir
	out, err := c.CombinedOutput()
	return string(out), err
}
func testModule(t *testing.T, dir string) {
	t.Helper()
	c := exec.Command("go", "test", "./...")
	c.Dir = dir
	if out, err := c.CombinedOutput(); err != nil {
		t.Fatalf("fixture test: %v\n%s", err, out)
	}
}

func TestCyclesAndPanicRestore(t *testing.T) {
	bin := buildGenerator(t)
	dir := t.TempDir()
	put(t, dir, "go.mod", "module example.test/m\n\ngo 1.26.6\n")
	put(t, dir, "p.go", `package p
// generate:reset
type Node struct { Value int; Next *Node; Other *Node; Child *Child }
type Child struct{}
func (*Child) Reset() { panic("test") }
`)
	put(t, dir, "p_test.go", `package p
import "testing"
func TestCycles(t *testing.T) {
 a := &Node{Value: 1}; a.Next = a; a.Reset()
 if a.Next != a || a.Value != 0 { t.Fatal("self cycle") }
 b := &Node{Value: 2}; a.Value = 1; a.Next = b; b.Next = a; a.Other = b
 a.Reset(); if a.Next != b || b.Next != a || a.Other != b || a.Value != 0 || b.Value != 0 { t.Fatal("cycle or shared pointer") }
 child := &Child{}; a.Child = child
 func() { defer func() { if recover() == nil { t.Fatal("missing panic") } }(); a.Reset() }()
 if a.Child != child || a.Next != b || b.Next != a { t.Fatal("pointers not restored") }
}

`)
	if out, err := invoke(t, dir, bin); err != nil {
		t.Fatalf("generate: %v\n%s", err, out)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "go", "test", "./...")
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("fixture: %v, context: %v\n%s", err, ctx.Err(), out)
	}
}

func TestCLIReportsError(t *testing.T) {
	bin := buildGenerator(t)
	dir := t.TempDir()
	put(t, dir, "go.mod", "module example.test/m\n\ngo 1.26.6\n")
	put(t, dir, "p.go", "package p\n// generate:reset\ntype T int\n")
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if ctx.Err() != nil || err == nil || !strings.Contains(string(out), "non-struct") {
		t.Fatalf("expected nonzero exit with diagnostic: %v, context: %v\n%s", err, ctx.Err(), out)
	}
}

func TestNestedAndCrossPackage(t *testing.T) {
	bin := buildGenerator(t)
	dir := t.TempDir()
	put(t, dir, "go.mod", "module example.test/m\n\ngo 1.26.6\n")
	put(t, dir, "child/child.go", `package child
// generate:reset
type Child struct { Value int; Next *Child }
func use(c *Child) { c.Reset() }
`)
	put(t, dir, "parent.go", `package parent
import "example.test/m/child"
type Inner struct { N int }
func (v *Inner) Reset() { v.N = 17 }
// generate:reset
type Parent struct { Child child.Child; P *child.Child; A [2]*int; Inner Inner; Anything any; C chan int; F func(); Blank struct{ x int }; _ int }
func use(p *Parent) { p.Reset() }
`)
	put(t, dir, "extra.go", `package parent
// generate:reset
type Other struct { S []string }
`)
	put(t, dir, "parent_test.go", `package parent
import ("testing"; "example.test/m/child")
func TestValues(t *testing.T) {
 n:=3; end:=&child.Child{Value:2}; c:=&child.Child{Value:1,Next:end}; p:=Parent{Child:child.Child{Value:2},P:c,A:[2]*int{&n,nil}, Inner:Inner{N:1}, Anything:1,C:make(chan int),F:func(){},Blank:struct{x int}{1}}
 p.Reset(); if p.Child.Value!=0 || p.P!=c || c.Value!=0 || c.Next!=end || end.Value!=0 || n!=0 || p.A[1]!=nil || p.Inner.N!=17 || p.Anything!=nil || p.C!=nil || p.F!=nil || p.Blank.x!=0 { t.Fatalf("bad reset: %+v",p) }
}
`)
	if out, err := invoke(t, dir, bin); err != nil {
		t.Fatalf("generate: %v\n%s", err, out)
	}
	testModule(t, dir)
	linter := filepath.Join(t.TempDir(), "linter")
	build := exec.Command("go", "build", "-buildvcs=false", "-o", linter, "../linter")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build linter: %v\n%s", err, out)
	}
	check := exec.Command(linter, "./...")
	check.Dir = dir
	if out, err := check.CombinedOutput(); err != nil {
		t.Fatalf("lint generated code: %v\n%s", err, out)
	}
	path := filepath.Join(dir, "reset.gen.go")
	first, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if out, err := invoke(t, dir, bin); err != nil {
		t.Fatalf("second generation: %v\n%s", err, out)
	}
	second, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(first) != string(second) {
		t.Fatal("unstable output")
	}
	put(t, dir, "extra.go", `package parent
// generate:reset
type Other struct { Count int }
`)
	if out, err := invoke(t, dir, bin); err != nil {
		t.Fatalf("update: %v\n%s", err, out)
	}
	testModule(t, dir)
}

func TestRejectedInputsPreserveFiles(t *testing.T) {
	bin := buildGenerator(t)
	cases := []struct{ name, source, extra, diagnostic string }{
		{"manual", "package p\n// generate:reset\ntype T struct{}\nfunc (*T) Reset(int) {}\n", "", "conflict"},
		{"alias", "package p\n// generate:reset\ntype T = struct{}\n", "", "alias"},
		{"nonstruct", "package p\n// generate:reset\ntype T int\n", "", "non-struct"},
		{"generic", "package p\n// generate:reset\ntype T[A any] struct{ V A }\n", "", "generic"},
		{"types", "package p\n// generate:reset\ntype T struct { V Missing }\n", "", "Missing"},
		{"user file", "package p\n// generate:reset\ntype T struct{}\n", "package p\n", "unowned"},
		{"build tag", "//go:build never\n\npackage p\n// generate:reset\ntype T struct{}\n", "", "constrained"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			put(t, dir, "go.mod", "module example.test/m\n\ngo 1.26.6\n")
			put(t, dir, "p.go", tc.source)
			if tc.extra != "" {
				put(t, dir, "reset.gen.go", tc.extra)
			}
			out, err := invoke(t, dir, bin)
			if err == nil || !strings.Contains(out, tc.diagnostic) {
				t.Fatalf("expected %s error: %v\n%s", tc.diagnostic, err, out)
			}
			if tc.extra != "" {
				b, err := os.ReadFile(filepath.Join(dir, "reset.gen.go"))
				if err != nil || string(b) != tc.extra {
					t.Fatalf("user file changed: %v", err)
				}
			} else if _, err := os.Stat(filepath.Join(dir, "reset.gen.go")); !os.IsNotExist(err) {
				t.Fatal("output created after error")
			}
		})
	}
}

func TestShadowedPredeclaredNames(t *testing.T) {
	bin := buildGenerator(t)
	dir := t.TempDir()
	put(t, dir, "go.mod", "module example.test/m\n\ngo 1.26.6\n")
	put(t, dir, "p.go", `package p
var nil = 1
var clear = 2
// generate:reset
type T struct { M map[string]int; I interface{}; P *int }
// generate:reset
type Node struct { Next *Node }
`)
	if out, err := invoke(t, dir, bin); err != nil {
		t.Fatalf("generate: %v\n%s", err, out)
	}
	testModule(t, dir)
}

func TestFilesystemBoundaries(t *testing.T) {
	bin := buildGenerator(t)
	t.Run("stale", func(t *testing.T) {
		dir := t.TempDir()
		put(t, dir, "go.mod", "module example.test/m\n\ngo 1.26.6\n")
		put(t, dir, "p.go", "package p\n")
		put(t, dir, "reset.gen.go", generatedHeader+"package p\n")
		out, err := invoke(t, dir, bin)
		if err == nil || !strings.Contains(out, "stale") {
			t.Fatalf("expected stale error: %v %s", err, out)
		}
	})
	t.Run("symlink", func(t *testing.T) {
		dir := t.TempDir()
		put(t, dir, "go.mod", "module example.test/m\n\ngo 1.26.6\n")
		put(t, dir, "p.go", "package p\n// generate:reset\ntype T struct{}\n")
		put(t, dir, "target", "untouched")
		if err := os.Symlink(filepath.Join(dir, "target"), filepath.Join(dir, "reset.gen.go")); err != nil {
			t.Skip(err)
		}
		out, err := invoke(t, dir, bin)
		if err == nil || !strings.Contains(out, "regular") {
			t.Fatalf("expected symlink error: %v %s", err, out)
		}
		b, err := os.ReadFile(filepath.Join(dir, "target"))
		if err != nil || string(b) != "untouched" {
			t.Fatal("symlink target changed")
		}
	})
	t.Run("excluded", func(t *testing.T) {
		dir := t.TempDir()
		put(t, dir, "go.mod", "module example.test/m\n\ngo 1.26.6\n")
		put(t, dir, "p.go", "package p\n")
		for _, name := range []string{"testdata", "vendor", ".hidden", "nested"} {
			if name == "nested" {
				put(t, dir, "nested/go.mod", "module example.test/nested\n\ngo 1.26.6\n")
			}
			put(t, dir, name+"/bad.go", "package p\n// generate:reset\ntype T int\n")
		}
		put(t, dir, "p_test.go", "package p\n// generate:reset\ntype T int\n")
		if out, err := invoke(t, dir, bin); err != nil {
			t.Fatalf("excluded dirs: %v %s", err, out)
		}
	})
	t.Run("all or nothing before write", func(t *testing.T) {
		dir := t.TempDir()
		put(t, dir, "go.mod", "module example.test/m\n\ngo 1.26.6\n")
		put(t, dir, "good/p.go", "package good\n// generate:reset\ntype T struct{}\n")
		put(t, dir, "bad/p.go", "package bad\n// generate:reset\ntype T struct { V Missing }\n")
		if out, err := invoke(t, dir, bin); err == nil {
			t.Fatalf("expected error: %s", out)
		}
		if _, err := os.Stat(filepath.Join(dir, "good/reset.gen.go")); !os.IsNotExist(err) {
			t.Fatal("output written before validation")
		}
	})
}

func TestNamedTypesAndPointerSemantics(t *testing.T) {
	bin := buildGenerator(t)
	dir := t.TempDir()
	put(t, dir, "go.mod", "module example.test/m\n\ngo 1.26.6\n")
	put(t, dir, "p.go", `package p
import "time"
type Number int
type Alias = string
type Slice []Number
type Map map[string]int
type Embedded struct { N int }
// generate:reset
type T struct { Number Number; Alias Alias; Embedded; S *Slice; M *Map; P **int; A [2][2]Number; Time time.Time; NilSlice Slice; NilMap Map; NilPointer *int }
`)
	put(t, dir, "p_test.go", `package p
import ("testing"; "time")
func TestReset(t *testing.T) {
 s:=make(Slice,2,7);m:=Map{"key":3};n:=9;ptr:=&n;v:=T{Number:9,Alias:"x",Embedded:Embedded{N:8},S:&s,M:&m,P:&ptr,A:[2][2]Number{{1,2},{3,4}},Time:time.Now()}
 v.Reset()
 if v.Number!=0 || v.Alias!="" || v.Embedded.N!=0 || v.S!=&s || len(s)!=0 || cap(s)!=7 || v.M!=&m || len(m)!=0 || v.P!=&ptr || ptr!=&n || n!=0 || v.A!=([2][2]Number{}) || !v.Time.IsZero() || v.NilSlice!=nil || v.NilMap!=nil || v.NilPointer!=nil {t.Fatalf("unexpected: %+v",v)}
 m["after"]=4;if (*v.M)["after"]!=4 {t.Fatal("map identity changed")}
}
`)
	if out, err := invoke(t, dir, bin); err != nil {
		t.Fatalf("generate: %v\n%s", err, out)
	}
	testModule(t, dir)
}
