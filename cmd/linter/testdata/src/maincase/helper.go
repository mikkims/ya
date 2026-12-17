package main

import (
	"log"
	"os"
)

func helper() {
	(panic)("fixture")         // want "call to panic is forbidden"
	(log.Fatal)("fixture")     // want "call to log.Fatal outside main.main is forbidden"
	(os.Exit)(1)               // want "call to os.Exit outside main.main is forbidden"
	go log.Fatal("fixture")    // want "call to log.Fatal outside main.main is forbidden"
	defer log.Fatal("fixture") // want "call to log.Fatal outside main.main is forbidden"
	go os.Exit(1)              // want "call to os.Exit outside main.main is forbidden"
	defer os.Exit(1)           // want "call to os.Exit outside main.main is forbidden"
	go panic("fixture")        // want "call to panic is forbidden"
	defer panic("fixture")     // want "call to panic is forbidden"
}

type application struct{}

func (application) main() {
	log.Fatal("fixture") // want "call to log.Fatal outside main.main is forbidden"
	os.Exit(1)           // want "call to os.Exit outside main.main is forbidden"
	panic("fixture")     // want "call to panic is forbidden"
}
