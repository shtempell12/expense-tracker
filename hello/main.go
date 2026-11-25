package main

import (
	"fmt"
	"os"
	"runtime"
)

func main() {
	user := os.Getenv("USER")
	if user == "" {
		user = os.Getenv("USERNAME") // windows
	}
	if user == "" {
		user = "unknown"
	}
	fmt.Println("User:", user)

	args := os.Args[1:]
	if len(args) == 0 {
		fmt.Println("No arguments passed")
	} else {
		fmt.Println("Arguments:")
		for i, a := range args {
			fmt.Printf("  %d: %s\n", i+1, a)
		}
	}

	fmt.Println("Go version:", runtime.Version())
}
