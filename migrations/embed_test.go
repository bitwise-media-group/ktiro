// Copyright 2026 Bitwise Media Group Ltd.
// SPDX-License-Identifier: MIT

package migrations

import (
	"io/fs"
	"regexp"
	"strings"
	"testing"
)

var migrationName = regexp.MustCompile(`^\d{5}_[a-z0-9_]+\.sql$`)

// TestFS checks the embedded files are goose migrations with a licence header. Applying them is tested against a real
// PostgreSQL in internal/store.
func TestFS(t *testing.T) {
	names, err := fs.Glob(FS, "*.sql")
	if err != nil {
		t.Fatal(err)
	}
	if len(names) == 0 {
		t.Fatal("no migrations embedded")
	}
	for _, name := range names {
		if !migrationName.MatchString(name) {
			t.Errorf("%s: want NNNNN_name.sql", name)
		}
		b, err := fs.ReadFile(FS, name)
		if err != nil {
			t.Fatal(err)
		}
		text := string(b)
		if !strings.HasPrefix(text, "-- Copyright 2026 Bitwise Media Group Ltd.\n-- SPDX-License-Identifier: MIT\n") {
			t.Errorf("%s: missing licence header", name)
		}
		for _, marker := range []string{"-- +goose Up", "-- +goose Down"} {
			if !strings.Contains(text, marker) {
				t.Errorf("%s: missing %q", name, marker)
			}
		}
		if strings.Contains(strings.ToUpper(text), "CREATE EXTENSION") {
			t.Errorf("%s: CREATE EXTENSION is not portable to Cloud SQL and RDS", name)
		}
	}
}
