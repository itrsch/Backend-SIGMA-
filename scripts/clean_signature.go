package main

import (
	"fmt"
	"os"

	"server-room-auth/pkg/utils"
)

func main() {
	if len(os.Args) < 3 {
		fmt.Println("Usage: go run clean_signature.go <input> <output>")
		os.Exit(1)
	}

	srcFile, err := os.Open(os.Args[1])
	if err != nil {
		fmt.Printf("Gagal membuka file input: %v\n", err)
		os.Exit(1)
	}
	defer srcFile.Close()

	dstFile, err := os.Create(os.Args[2])
	if err != nil {
		fmt.Printf("Gagal membuat file output: %v\n", err)
		os.Exit(1)
	}
	defer dstFile.Close()

	if err := utils.ProcessTransparentSignature(srcFile, dstFile); err != nil {
		fmt.Printf("Gagal memproses tanda tangan transparan: %v\n", err)
		os.Exit(1)
	}

	fmt.Println("SUCCESS")
}
