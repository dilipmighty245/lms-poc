//go:build integration

package main

import (
	"io"
	"os"
	"regexp"
	"testing"
)

func TestRunPrintsAggregateCounts(t *testing.T) {
	dsn := os.Getenv("LMS_AUDIT_DSN")
	if dsn == "" {
		t.Skip("LMS_AUDIT_DSN is required")
	}
	t.Setenv("LMS_AUDIT_VERIFY_DSN", dsn)
	reader, writer, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	stdout := os.Stdout
	os.Stdout = writer
	err = run()
	os.Stdout = stdout
	if closeErr := writer.Close(); closeErr != nil {
		t.Fatal(closeErr)
	}
	output, readErr := io.ReadAll(reader)
	if readErr != nil {
		t.Fatal(readErr)
	}
	if err != nil {
		t.Fatal(err)
	}
	if !regexp.MustCompile(`^chains=[0-9]+ ok=[0-9]+ bad=0 unresolved_intents_over_5m=[0-9]+\n$`).Match(output) {
		t.Fatalf("unexpected verifier output: %q", output)
	}
}
