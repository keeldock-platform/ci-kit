// unit-control writes private canonical owner output only to a fresh caller-owned file.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

func execute(ctx context.Context, args []string) error {
	if len(args) != 3 || !filepath.IsAbs(args[1]) || !filepath.IsAbs(args[2]) {
		return errors.New("unit-control-refused")
	}
	output, err := operation(ctx, args[0], args[1])
	if err != nil {
		return err
	}
	file, err := os.OpenFile(args[2], os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return errors.New("unit-control-refused")
	}
	writeError := json.NewEncoder(file).Encode(output)
	closeError := file.Close()
	if writeError != nil || closeError != nil {
		_ = os.Remove(args[2])
		return errors.New("unit-control-refused")
	}
	return nil
}

func main() {
	ctx, cancel := context.WithTimeout(context.Background(), 6*time.Minute)
	defer cancel()
	if execute(ctx, os.Args[1:]) != nil {
		fmt.Println("UNIT_CONTROL FAIL")
		os.Exit(1)
	}
	fmt.Println("UNIT_CONTROL PASS")
}
