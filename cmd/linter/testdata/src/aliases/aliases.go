package main

import (
	stdlog "log"
	system "os"
)

func main() {
	stdlog.Fatal("fixture")
	system.Exit(1)
	func() {
		stdlog.Fatal("fixture") // want "call to log.Fatal outside main.main is forbidden"
		system.Exit(1)          // want "call to os.Exit outside main.main is forbidden"
	}()
	stdlog.Fatal("fixture")
	system.Exit(1)
}

func helper() {
	(stdlog.Fatal)("fixture") // want "call to log.Fatal outside main.main is forbidden"
	(system.Exit)(1)          // want "call to os.Exit outside main.main is forbidden"
}
