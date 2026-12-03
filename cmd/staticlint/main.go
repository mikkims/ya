package main

import (
	"github.com/gostaticanalysis/nilerr"
	"github.com/timakin/bodyclose/passes/bodyclose"
	"golang.org/x/tools/go/analysis"
	"golang.org/x/tools/go/analysis/multichecker"
	"golang.org/x/tools/go/analysis/passes/assign"
	"golang.org/x/tools/go/analysis/passes/atomic"
	"golang.org/x/tools/go/analysis/passes/copylock"
	"golang.org/x/tools/go/analysis/passes/lostcancel"
	"golang.org/x/tools/go/analysis/passes/printf"
	"golang.org/x/tools/go/analysis/passes/structtag"
	"honnef.co/go/tools/simple/s1000"
	"honnef.co/go/tools/staticcheck"
)

func analyzers() []*analysis.Analyzer {
	result := []*analysis.Analyzer{printf.Analyzer, copylock.Analyzer, lostcancel.Analyzer, structtag.Analyzer, atomic.Analyzer, assign.Analyzer, s1000.Analyzer, bodyclose.Analyzer, nilerr.Analyzer, noExitInMain}
	for _, a := range staticcheck.Analyzers {
		result = append(result, a.Analyzer)
	}
	return result
}

func main() { multichecker.Main(analyzers()...) }
