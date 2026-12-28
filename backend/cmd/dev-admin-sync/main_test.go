package main

import "testing"

func TestRequiresExplicitDevelopmentOptIn(t *testing.T) {
	t.Setenv("LMS_DEV_ADMIN_SYNC", "")
	if err := run(); err == nil {
		t.Fatal("command ran without development opt-in")
	}
}
