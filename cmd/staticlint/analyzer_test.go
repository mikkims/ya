package main

import (
	"testing"

	"golang.org/x/tools/go/analysis/analysistest"
	"honnef.co/go/tools/staticcheck"
)

func TestNoExitInMain(t *testing.T) {
	analysistest.Run(t, analysistest.TestData(), noExitInMain, "maincase", "nonmain", "dotcase", "driver.test", "user.test", "generated", "generated.test", "headeronly")
}

func TestAnalyzerSet(t *testing.T) {
	got := make(map[string]bool)
	for _, a := range analyzers() {
		if got[a.Name] {
			t.Fatalf("duplicate analyzer %s", a.Name)
		}
		got[a.Name] = true
	}
	for _, name := range []string{"printf", "copylocks", "lostcancel", "structtag", "atomic", "assign", "S1000", "bodyclose", "nilerr", "noexitinmain"} {
		if !got[name] {
			t.Errorf("missing %s", name)
		}
	}
	for _, a := range staticcheck.Analyzers {
		if !got[a.Analyzer.Name] {
			t.Errorf("missing %s", a.Analyzer.Name)
		}
	}
	if len(got) != len(staticcheck.Analyzers)+10 {
		t.Fatalf("unexpected analyzer count %d", len(got))
	}
}
