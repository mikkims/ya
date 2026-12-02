package main

import (
	"go/ast"
	"go/types"

	"golang.org/x/tools/go/analysis"
)

var noexitAnalyzer = &analysis.Analyzer{
	Name: "noexit",
	Doc:  "report builtin panic calls and log.Fatal/os.Exit calls outside main.main",
	Run:  run,
}

func run(pass *analysis.Pass) (any, error) {
	for _, file := range pass.Files {
		ast.Walk(visitor{pass: pass}, file)
	}
	return nil, nil
}

type visitor struct {
	pass      *analysis.Pass
	allowExit bool
}

func (v visitor) Visit(node ast.Node) ast.Visitor {
	switch node := node.(type) {
	case *ast.FuncDecl:
		v.allowExit = v.pass.Pkg.Name() == "main" && node.Name.Name == "main" && node.Recv == nil
	case *ast.FuncLit:
		v.allowExit = false
	case *ast.CallExpr:
		switch obj := calledObject(v.pass.TypesInfo, node.Fun).(type) {
		case *types.Builtin:
			if obj.Name() == "panic" {
				v.pass.Reportf(node.Pos(), "call to panic is forbidden")
			}
		case *types.Func:
			if v.allowExit || obj.Pkg() == nil || obj.Type().(*types.Signature).Recv() != nil {
				break
			}
			path, name := obj.Pkg().Path(), obj.Name()
			if path == "log" && name == "Fatal" || path == "os" && name == "Exit" {
				v.pass.Reportf(node.Pos(), "call to %s.%s outside main.main is forbidden", path, name)
			}
		}
	}
	return v
}

func calledObject(info *types.Info, expr ast.Expr) types.Object {
	switch expr := ast.Unparen(expr).(type) {
	case *ast.Ident:
		return info.ObjectOf(expr)
	case *ast.SelectorExpr:
		return info.ObjectOf(expr.Sel)
	default:
		return nil
	}
}
