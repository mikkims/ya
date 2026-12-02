package main

import (
	"testing"

	"golang.org/x/tools/go/analysis/analysistest"
)

func TestNoexit(t *testing.T) {
	analysistest.Run(t, analysistest.TestData(), noexitAnalyzer,
		"maincase", "nonmain", "aliases", "dotimports", "shadowed")
}
