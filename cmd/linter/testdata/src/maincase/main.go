package main

import (
	"log"
	"os"
)

var initialized = func() int {
	log.Fatal("fixture") // want "call to log.Fatal outside main.main is forbidden"
	os.Exit(1)           // want "call to os.Exit outside main.main is forbidden"
	panic("fixture")     // want "call to panic is forbidden"
}()

func init() {
	log.Fatal("fixture") // want "call to log.Fatal outside main.main is forbidden"
	os.Exit(1)           // want "call to os.Exit outside main.main is forbidden"
}

func main() {
	log.Fatal("fixture")
	os.Exit(1)
	(log.Fatal)("fixture")
	(os.Exit)(1)
	go log.Fatal("fixture")
	defer os.Exit(1)
	panic("fixture") // want "call to panic is forbidden"
	func() {
		log.Fatal("fixture") // want "call to log.Fatal outside main.main is forbidden"
		os.Exit(1)           // want "call to os.Exit outside main.main is forbidden"
		panic("fixture")     // want "call to panic is forbidden"
		func() {
			os.Exit(1) // want "call to os.Exit outside main.main is forbidden"
		}()
	}()
	go func() {
		log.Fatal("fixture") // want "call to log.Fatal outside main.main is forbidden"
	}()
	defer func() {
		os.Exit(1) // want "call to os.Exit outside main.main is forbidden"
	}()
	log.Fatal("fixture")
	os.Exit(1)
}
