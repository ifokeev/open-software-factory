package main

import (
	"flag"
	"fmt"
	"os"

	"github.com/ifokeev/open-software-factory/internal/spec"
)

func main() {
	check := flag.Bool("check", false, "Fail if any Markdown schema table is out of sync without modifying files")
	root := flag.String("root", ".", "Repository root directory")
	flag.Parse()

	changed, err := spec.SyncRepoSchemaDocs(*root, !*check)
	if err != nil {
		fmt.Fprintf(os.Stderr, "osf-docgen: %v\n", err)
		os.Exit(1)
	}

	if *check {
		if len(changed) > 0 {
			fmt.Fprintln(os.Stderr, "osf-docgen: the following files have out-of-sync schema tables (run 'make gen-docs' to update):")
			for _, f := range changed {
				fmt.Fprintf(os.Stderr, "  - %s\n", f)
			}
			os.Exit(1)
		}
		fmt.Println("All schema documentation tables are in sync.")
		return
	}

	if len(changed) == 0 {
		fmt.Println("All schema documentation tables already up to date.")
		return
	}
	fmt.Println("Updated schema documentation tables:")
	for _, f := range changed {
		fmt.Printf("  - %s\n", f)
	}
}
