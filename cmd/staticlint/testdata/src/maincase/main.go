package main

import o "os"

func main() {
	o.Exit(1)       // want "direct os.Exit"
	(o.Exit)(2)     // want "direct os.Exit"
	go o.Exit(3)    // want "direct os.Exit"
	defer o.Exit(4) // want "direct os.Exit"
	func() { o.Exit(5) }()
	o := struct{ Exit func(int) }{Exit: func(int) {}}
	o.Exit(6)
}
func helper() { o.Exit(1) }
