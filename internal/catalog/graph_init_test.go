package catalog

import (
	"os"
	"testing"
)

func TestDockerGraphDriver(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Setenv("HOMEPILOT_ISOLATED", "")
	if err := os.Mkdir(".secrets", 0700); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		mode, raw string
		valid     bool
	}{
		{"", "neo4j/test/only\n", true},
		{"docker", "neo4j/test", true},
		{"docker", "neo4j/", false},
		{"docker", "other/test", false},
		{"docker", "neo4j/one\ntwo", false},
		{"unknown", "neo4j/test", false},
	} {
		t.Setenv("HOMEPILOT_GRAPH", tc.mode)
		if err := os.WriteFile(".secrets/neo4j_auth", []byte(tc.raw), 0600); err != nil {
			t.Fatal(err)
		}
		driver, err := graphDriver()
		if (err == nil) != tc.valid {
			t.Fatalf("unexpected validation for mode %q: %v", tc.mode, err)
		}
		if driver != nil {
			defer driver.Close(t.Context())
			if got := driver.Target().Host; got != "127.0.0.1:17687" {
				t.Fatalf("unexpected target %s", got)
			}
		}
	}
}

func TestDesktopCredentialBoundary(t *testing.T) {
	t.Setenv("HOMEPILOT_GRAPH", "desktop")
	t.Setenv("HOMEPILOT_ISOLATED", "")
	t.Chdir(t.TempDir())
	if err := os.Mkdir(".secrets", 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(".secrets/neo4j_auth", []byte("neo4j/docker-only"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := graphDriver(); !os.IsNotExist(err) {
		t.Fatal("must not use the old Docker credentials")
	}
	for _, tc := range []struct {
		raw   string
		valid bool
	}{{"", false}, {"one\ntwo", false}, {"test/only\r\n", true}} {
		if err := os.WriteFile(".secrets/neo4j_desktop_password", []byte(tc.raw), 0600); err != nil {
			t.Fatal(err)
		}
		driver, err := graphDriver()
		if (err == nil) != tc.valid {
			t.Fatalf("unexpected credential validation result: %v", err)
		}
		if driver != nil {
			defer driver.Close(t.Context())
			if got := driver.Target().Host; got != "127.0.0.1:7687" {
				t.Fatalf("unexpected target %s", got)
			}
		}
	}
}
