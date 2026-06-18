package main

import (
	"flag"
	"fmt"
	"os"

	"github.com/getraksha/agp-utils/create-car-reservations-mock-db/internal/dbops"
)

// version is the build version, stamped at release time via
// -ldflags "-X main.version=<tag>". Defaults to "dev" for local builds.
var version = "dev"

func main() {
	dbPath := flag.String("path", dbops.PathFromEnv(), "SQLite database file to create")
	rows := flag.Int("rows", dbops.DefaultRowCount, "number of mock reservations to create")
	force := flag.Bool("force", false, "reset existing demo tables in place if the database file already exists")
	showVersion := flag.Bool("version", false, "print the version and exit")
	flag.Parse()
	if *showVersion {
		fmt.Println(version)
		return
	}

	createdPath, err := dbops.CreateMockDatabase(*dbPath, *rows, *force)
	if err != nil {
		fmt.Fprintf(os.Stderr, "create car reservations mock database: %v\n", err)
		os.Exit(1)
	}

	fmt.Printf("created %s with %d mock car reservations\n", createdPath, *rows)
}
