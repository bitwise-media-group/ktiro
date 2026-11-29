// Copyright 2026 Bitwise Media Group Ltd.
// SPDX-License-Identifier: MIT

package store

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

func lookupFrom(env map[string]string) func(string) (string, bool) {
	return func(k string) (string, bool) {
		v, ok := env[k]
		return v, ok
	}
}

func TestConfigFromEnv(t *testing.T) {
	tests := []struct {
		name    string
		prefix  string
		env     map[string]string
		want    Config
		wantErr string
	}{
		{
			name: "password file with defaults",
			env: map[string]string{
				"KTIRO_DATABASE_HOST":          "ktiro-db-rw.ktiro.svc",
				"KTIRO_DATABASE_NAME":          "ktiro",
				"KTIRO_DATABASE_USER":          "ktiro_app",
				"KTIRO_DATABASE_PASSWORD_FILE": "/var/run/secrets/ktiro/database/password",
			},
			want: Config{
				Host: "ktiro-db-rw.ktiro.svc", Name: "ktiro",
				Auth: Auth{Mode: AuthPassword, User: "ktiro_app", PasswordFile: "/var/run/secrets/ktiro/database/password"},
			},
		},
		{
			name:   "every variable, migrator prefix",
			prefix: MigratorEnvPrefix,
			env: map[string]string{
				"KTIRO_DATABASE_MIGRATOR_HOST":         "db.example",
				"KTIRO_DATABASE_MIGRATOR_PORT":         "6432",
				"KTIRO_DATABASE_MIGRATOR_NAME":         "ktiro",
				"KTIRO_DATABASE_MIGRATOR_SSLMODE":      "verify-ca",
				"KTIRO_DATABASE_MIGRATOR_ROOT_CA_FILE": "/etc/ktiro/ca.crt",
				"KTIRO_DATABASE_MIGRATOR_AUTH":         "password",
				"KTIRO_DATABASE_MIGRATOR_USER":         "ktiro_migrator",
				"KTIRO_DATABASE_MIGRATOR_PASSWORD":     " keep my spaces ",
				"KTIRO_DATABASE_HOST":                  "ignored",
			},
			want: Config{
				Host: "db.example", Port: 6432, Name: "ktiro", SSLMode: "verify-ca", RootCAFile: "/etc/ktiro/ca.crt",
				Auth: Auth{Mode: AuthPassword, User: "ktiro_migrator", Password: " keep my spaces "},
			},
		},
		{
			name:   "migrator inherits the connection, not the credential",
			prefix: MigratorEnvPrefix,
			env: map[string]string{
				"KTIRO_DATABASE_HOST":                   "ktiro-db-rw.ktiro.svc",
				"KTIRO_DATABASE_PORT":                   "5432",
				"KTIRO_DATABASE_NAME":                   "ktiro",
				"KTIRO_DATABASE_SSLMODE":                "verify-full",
				"KTIRO_DATABASE_ROOT_CA_FILE":           "/etc/ktiro/database/ca/ca.crt",
				"KTIRO_DATABASE_AUTH":                   "password",
				"KTIRO_DATABASE_USER":                   "ktiro_app",
				"KTIRO_DATABASE_PASSWORD_FILE":          "/etc/ktiro/database/app/password",
				"KTIRO_DATABASE_MIGRATOR_USER":          "ktiro_migrator",
				"KTIRO_DATABASE_MIGRATOR_PASSWORD_FILE": "/etc/ktiro/database/migrator/password",
			},
			want: Config{
				Host: "ktiro-db-rw.ktiro.svc", Port: 5432, Name: "ktiro", SSLMode: "verify-full",
				RootCAFile: "/etc/ktiro/database/ca/ca.crt",
				Auth: Auth{
					Mode: AuthPassword, User: "ktiro_migrator", PasswordFile: "/etc/ktiro/database/migrator/password",
				},
			},
		},
		{
			name:   "migrator without its own user",
			prefix: MigratorEnvPrefix,
			env: map[string]string{
				"KTIRO_DATABASE_HOST": "h", "KTIRO_DATABASE_NAME": "ktiro",
				"KTIRO_DATABASE_USER": "ktiro_app", "KTIRO_DATABASE_PASSWORD": "app",
			},
			wantErr: "user is required",
		},
		{
			name:   "gcp-iam, trailing underscore on the prefix",
			prefix: "KTIRO_DATABASE_",
			env: map[string]string{
				"KTIRO_DATABASE_HOST": "10.0.0.3", "KTIRO_DATABASE_NAME": "ktiro",
				"KTIRO_DATABASE_AUTH": "gcp-iam", "KTIRO_DATABASE_USER": "ktiro@project.iam",
			},
			want: Config{Host: "10.0.0.3", Name: "ktiro", Auth: Auth{Mode: AuthGCPIAM, User: "ktiro@project.iam"}},
		},
		{
			name: "aws-iam",
			env: map[string]string{
				"KTIRO_DATABASE_HOST": "x.rds.amazonaws.com", "KTIRO_DATABASE_NAME": "ktiro",
				"KTIRO_DATABASE_AUTH": "aws-iam", "KTIRO_DATABASE_USER": "ktiro_app",
			},
			want: Config{Host: "x.rds.amazonaws.com", Name: "ktiro", Auth: Auth{Mode: AuthAWSIAM, User: "ktiro_app"}},
		},
		{name: "nothing set", env: map[string]string{}, wantErr: "host is required"},
		{
			name:    "no name",
			env:     map[string]string{"KTIRO_DATABASE_HOST": "h", "KTIRO_DATABASE_USER": "u"},
			wantErr: "name is required",
		},
		{
			name:    "no user",
			env:     map[string]string{"KTIRO_DATABASE_HOST": "h", "KTIRO_DATABASE_NAME": "n"},
			wantErr: "user is required",
		},
		{
			name: "bad port",
			env: map[string]string{
				"KTIRO_DATABASE_HOST": "h", "KTIRO_DATABASE_NAME": "n", "KTIRO_DATABASE_USER": "u",
				"KTIRO_DATABASE_PORT": "70000",
			},
			wantErr: "KTIRO_DATABASE_PORT",
		},
		{
			name: "zero port",
			env: map[string]string{
				"KTIRO_DATABASE_HOST": "h", "KTIRO_DATABASE_NAME": "n", "KTIRO_DATABASE_USER": "u",
				"KTIRO_DATABASE_PORT": "0", "KTIRO_DATABASE_PASSWORD": "p",
			},
			wantErr: "not a port",
		},
		{
			name: "bad sslmode",
			env: map[string]string{
				"KTIRO_DATABASE_HOST": "h", "KTIRO_DATABASE_NAME": "n", "KTIRO_DATABASE_USER": "u",
				"KTIRO_DATABASE_PASSWORD": "p", "KTIRO_DATABASE_SSLMODE": "on",
			},
			wantErr: "unknown sslmode",
		},
		{
			name: "unknown auth",
			env: map[string]string{
				"KTIRO_DATABASE_HOST": "h", "KTIRO_DATABASE_NAME": "n", "KTIRO_DATABASE_USER": "u",
				"KTIRO_DATABASE_AUTH": "kerberos",
			},
			wantErr: "unknown auth mode",
		},
		{
			name: "password without a password",
			env: map[string]string{
				"KTIRO_DATABASE_HOST": "h", "KTIRO_DATABASE_NAME": "n", "KTIRO_DATABASE_USER": "u",
			},
			wantErr: "needs a password",
		},
		{
			name: "password and password file",
			env: map[string]string{
				"KTIRO_DATABASE_HOST": "h", "KTIRO_DATABASE_NAME": "n", "KTIRO_DATABASE_USER": "u",
				"KTIRO_DATABASE_PASSWORD": "p", "KTIRO_DATABASE_PASSWORD_FILE": "/f",
			},
			wantErr: "not both",
		},
		{
			name: "iam with a password",
			env: map[string]string{
				"KTIRO_DATABASE_HOST": "h", "KTIRO_DATABASE_NAME": "n", "KTIRO_DATABASE_USER": "u",
				"KTIRO_DATABASE_AUTH": "aws-iam", "KTIRO_DATABASE_PASSWORD": "p",
			},
			wantErr: "takes no password",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := configFromLookup(tt.prefix, lookupFrom(tt.env))
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("err = %v, want it to contain %q", err, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if got != tt.want {
				t.Errorf("got  %+v\nwant %+v", got, tt.want)
			}
		})
	}
}

func TestConfigFromEnvReadsProcessEnv(t *testing.T) {
	t.Setenv("KTIRO_DATABASE_HOST", "h")
	t.Setenv("KTIRO_DATABASE_NAME", "ktiro")
	t.Setenv("KTIRO_DATABASE_USER", "ktiro_app")
	t.Setenv("KTIRO_DATABASE_PASSWORD", "p")
	c, err := ConfigFromEnv("")
	if err != nil {
		t.Fatal(err)
	}
	if c.Host != "h" || c.port() != DefaultPort || c.sslMode() != DefaultSSLMode || c.Auth.mode() != AuthPassword {
		t.Errorf("got %+v", c)
	}
}

func TestAuthStringRedactsPassword(t *testing.T) {
	s := Auth{User: "ktiro_app", Password: "hunter2"}.String()
	if strings.Contains(s, "hunter2") || !strings.Contains(s, "REDACTED") {
		t.Errorf("String() = %q", s)
	}
}

func TestDSN(t *testing.T) {
	c := Config{
		Host: "db", Name: `we'ird\name`, RootCAFile: "/ca.pem",
		Auth: Auth{User: "ktiro_app", Password: "never-in-the-dsn"},
	}
	dsn := c.dsn()
	if strings.Contains(dsn, "never-in-the-dsn") {
		t.Fatalf("dsn carries the password: %s", dsn)
	}
	pc, err := pgx.ParseConfig(dsn)
	if err == nil {
		t.Fatalf("expected the missing CA file to fail parsing, got %+v", pc)
	}
	c.RootCAFile = ""
	pc, err = pgx.ParseConfig(c.dsn())
	if err != nil {
		t.Fatal(err)
	}
	if pc.Database != `we'ird\name` || pc.Port != DefaultPort || pc.User != "ktiro_app" || pc.TLSConfig == nil ||
		pc.RuntimeParams["application_name"] != ApplicationName {
		t.Errorf("parsed %+v", pc)
	}
	if pc.TLSConfig.InsecureSkipVerify || pc.TLSConfig.ServerName != "db" {
		t.Errorf("verify-full by default: %+v", pc.TLSConfig)
	}
}

func TestConnectorsNotImplemented(t *testing.T) {
	for _, mode := range []AuthMode{AuthGCPIAM, AuthAWSIAM} {
		t.Run(string(mode), func(t *testing.T) {
			conn, err := NewConnector(Auth{Mode: mode, User: "ktiro_app"})
			if err != nil {
				t.Fatal(err)
			}
			pc, err := pgxpool.ParseConfig("host=h dbname=d sslmode=disable")
			if err != nil {
				t.Fatal(err)
			}
			if err := conn.Configure(context.Background(), pc); !errors.Is(err, ErrNotImplemented) {
				t.Errorf("Configure = %v, want ErrNotImplemented", err)
			}
			cfg := Config{Host: "h", Name: "d", SSLMode: "disable", Auth: Auth{Mode: mode, User: "ktiro_app"}}
			if _, err := Open(context.Background(), cfg); !errors.Is(err, ErrNotImplemented) {
				t.Errorf("Open = %v, want ErrNotImplemented", err)
			}
			if err := Migrate(context.Background(), cfg); !errors.Is(err, ErrNotImplemented) {
				t.Errorf("Migrate = %v, want ErrNotImplemented", err)
			}
		})
	}
}

func TestPasswordConnector(t *testing.T) {
	file := filepath.Join(t.TempDir(), "password")
	if err := os.WriteFile(file, []byte("first\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	conn, err := NewConnector(Auth{User: "ktiro_app", PasswordFile: file})
	if err != nil {
		t.Fatal(err)
	}
	pc, err := pgxpool.ParseConfig("host=h dbname=d sslmode=disable")
	if err != nil {
		t.Fatal(err)
	}
	if err := conn.Configure(context.Background(), pc); err != nil {
		t.Fatal(err)
	}
	cc := pc.ConnConfig.Copy()
	if err := pc.BeforeConnect(context.Background(), cc); err != nil {
		t.Fatal(err)
	}
	if cc.User != "ktiro_app" || cc.Password != "first" {
		t.Errorf("user %q password %q", cc.User, cc.Password)
	}
	// A rotated Secret is read on the next connection.
	if err := os.WriteFile(file, []byte("second\r\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := pc.BeforeConnect(context.Background(), cc); err != nil || cc.Password != "second" {
		t.Errorf("after rotation: password %q, err %v", cc.Password, err)
	}
	// A missing file fails at Configure, not at the first query.
	conn, _ = NewConnector(Auth{User: "ktiro_app", PasswordFile: filepath.Join(t.TempDir(), "missing")})
	if err := conn.Configure(context.Background(), pc); err == nil {
		t.Error("Configure with a missing password file succeeded")
	}
}

func TestNewSubjectID(t *testing.T) {
	seen := map[string]bool{}
	prev := ""
	for range 1000 {
		id := NewSubjectID()
		if !ValidSubjectID(id) {
			t.Fatalf("NewSubjectID() = %q, not valid", id)
		}
		if seen[id] || id <= prev {
			t.Fatalf("NewSubjectID() = %q after %q: not unique and increasing", id, prev)
		}
		seen[id] = true
		prev = id
	}
	for _, bad := range []string{"", "sub_", "usr_01J0000000000000000000000", "sub_01j0000000000000000000000x"} {
		if ValidSubjectID(bad) {
			t.Errorf("ValidSubjectID(%q) = true", bad)
		}
	}
}
