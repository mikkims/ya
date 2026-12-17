package shadowed

import (
	"io"
	stdlog "log"
	"os"
	"testing"
)

func panic(any)    {}
func Fatal(...any) {}
func Exit(int)     {}

type logger struct{}

func (logger) Fatal(...any) {}
func (logger) Exit(int)     {}
func (logger) panic(any)    {}

func allowed(t *testing.T) {
	panic("fixture")
	Fatal("fixture")
	Exit(1)
	t.Fatal("fixture")
	log := logger{}
	log.Fatal("fixture")
	log.Exit(1)
	log.panic("fixture")
	(logger.Fatal)(log, "fixture")
	stdlog.New(io.Discard, "", 0).Fatal("fixture")
	stdlog.Fatalf("%s", "fixture")
	stdlog.Fatalln("fixture")
	exit := os.Exit
	exit(1)
	fatal := stdlog.Fatal
	fatal("fixture")
	func(panic func(any)) {
		panic("fixture")
	}(func(any) {})
	func(os struct{ Exit func(int) }) {
		os.Exit(1)
	}(struct{ Exit func(int) }{Exit: Exit})
}
