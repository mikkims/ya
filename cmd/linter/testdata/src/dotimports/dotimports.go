package main

import (
	. "log"
	. "os"
)

func main() {
	Fatal("fixture")
	Exit(1)
	func() {
		Fatal("fixture") // want "call to log.Fatal outside main.main is forbidden"
		Exit(1)          // want "call to os.Exit outside main.main is forbidden"
	}()
	Fatal("fixture")
	Exit(1)
}

func helper() {
	(Fatal)("fixture") // want "call to log.Fatal outside main.main is forbidden"
	(Exit)(1)          // want "call to os.Exit outside main.main is forbidden"
}
