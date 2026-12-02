package nonmain

import (
	"log"
	"os"
)

func main() {
	log.Fatal("fixture") // want "call to log.Fatal outside main.main is forbidden"
	os.Exit(1)           // want "call to os.Exit outside main.main is forbidden"
	panic("fixture")     // want "call to panic is forbidden"
}

type application struct{}

func (*application) main() {
	log.Fatal("fixture") // want "call to log.Fatal outside main.main is forbidden"
	os.Exit(1)           // want "call to os.Exit outside main.main is forbidden"
}
