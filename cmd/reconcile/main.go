// Command reconcile runs the SLA restart-reconciliation scenario and writes
// the before-restart and after-restart audit records as JSON.
//
//	go run ./cmd/reconcile -outdir docs
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"

	"gsb/batch55-go-app-support-01/reconcile"
)

func main() {
	outDir := flag.String("outdir", "docs", "directory receiving reconciliation_before.json and reconciliation_after.json")
	flag.Parse()

	report, err := reconcile.Run()
	if err != nil {
		fmt.Fprintf(os.Stderr, "reconciliation failed: %v\n", err)
		os.Exit(1)
	}

	if err := os.MkdirAll(*outDir, 0o755); err != nil {
		fmt.Fprintf(os.Stderr, "create output dir %s: %v\n", *outDir, err)
		os.Exit(1)
	}

	if err := writeJSON(filepath.Join(*outDir, "reconciliation_before.json"), report.Before); err != nil {
		fmt.Fprintf(os.Stderr, "write before record: %v\n", err)
		os.Exit(1)
	}
	if err := writeJSON(filepath.Join(*outDir, "reconciliation_after.json"), report.After); err != nil {
		fmt.Fprintf(os.Stderr, "write after record: %v\n", err)
		os.Exit(1)
	}
	if err := writeJSON(filepath.Join(*outDir, "reconciliation_report.json"), report); err != nil {
		fmt.Fprintf(os.Stderr, "write report: %v\n", err)
		os.Exit(1)
	}

	fmt.Println(report.Summary)
	fmt.Printf("wrote %s/reconciliation_before.json\n", *outDir)
	fmt.Printf("wrote %s/reconciliation_after.json\n", *outDir)
	if !report.Match {
		fmt.Fprintln(os.Stderr, "restart reconciliation mismatch")
		os.Exit(2)
	}
}

func writeJSON(path string, value any) error {
	raw, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return err
	}
	raw = append(raw, '\n')
	return os.WriteFile(path, raw, 0o644)
}
