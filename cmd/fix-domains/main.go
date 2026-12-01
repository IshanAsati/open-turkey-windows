// Temporary utility that normalises domains already stored in the database.
// Fixes legacy rows such as "https://polymarket.com/" into "polymarket.com".
package main

import (
	"fmt"
	"os"

	"github.com/brunodcdo/open-turkey/internal/blocker"
	"github.com/brunodcdo/open-turkey/internal/db"
)

func main() {
	database, err := db.OpenDB(db.DefaultDBPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error opening the database: %v\n", err)
		os.Exit(1)
	}
	defer database.Close()

	sites, err := database.GetAllSitesRaw()
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error reading sites: %v\n", err)
		os.Exit(1)
	}

	for _, s := range sites {
		normalized := blocker.NormalizarDominio(s.Domain)
		if normalized != s.Domain {
			fmt.Printf("Normalising: '%s' -> '%s'\n", s.Domain, normalized)
			if err := database.UpdateSiteDomain(s.ID, normalized); err != nil {
				fmt.Fprintf(os.Stderr, "Error updating site %d: %v\n", s.ID, err)
				os.Exit(1)
			}
		}
	}

	fmt.Println("Domains normalised successfully.")
}
