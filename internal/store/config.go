// Copyright 2026 Bitwise Media Group Ltd.
// SPDX-License-Identifier: MIT

package store

import (
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
)

// EnvPrefix is the seed-variable prefix of the application's connection, read by [ConfigFromEnv].
const EnvPrefix = "KTIRO_DATABASE"

// MigratorEnvPrefix is the seed-variable prefix of the migrator's connection, read by [ConfigFromEnv].
const MigratorEnvPrefix = "KTIRO_DATABASE_MIGRATOR"

// DefaultPort is the PostgreSQL port used when [Config.Port] is zero.
const DefaultPort uint16 = 5432

// DefaultSSLMode is the sslmode used when [Config.SSLMode] is empty: the server's certificate and host name are both
// verified.
const DefaultSSLMode = "verify-full"

// AuthMode names how ktiro authenticates to the database.
type AuthMode string

const (
	// AuthPassword logs in with a password, inline or read from a file.
	AuthPassword AuthMode = "password"
	// AuthCert logs in with a TLS client certificate whose common name is the user: the in-cluster CloudNativePG
	// database, whose client certificates cert-manager issues and renews.
	AuthCert AuthMode = "cert"
	// AuthGCPIAM logs in through the Cloud SQL connector with Workload Identity. Not implemented yet.
	AuthGCPIAM AuthMode = "gcp-iam"
	// AuthAWSIAM logs in with an RDS IAM auth token. Not implemented yet.
	AuthAWSIAM AuthMode = "aws-iam"
)

var sslModes = map[string]bool{
	"disable": true, "allow": true, "prefer": true, "require": true, "verify-ca": true, "verify-full": true,
}

// tlsRequired lists the sslmodes that never fall back to a plaintext connection.
var tlsRequired = map[string]bool{"require": true, "verify-ca": true, "verify-full": true}

// Auth is a tagged union over [AuthMode]: Mode selects the variant, and only the fields that variant documents may be
// set. User is common to every mode; for the IAM modes it is the database user mapped to the cloud identity.
type Auth struct {
	// Mode selects the variant. Empty means [AuthPassword].
	Mode AuthMode
	// User is the role to log in as.
	User string
	// Password is the password, for [AuthPassword]. It is exclusive with PasswordFile.
	Password string
	// PasswordFile is a file holding the password, for [AuthPassword]. It is read again for every new connection, so
	// a rotated Secret is picked up without a restart. Trailing newlines are trimmed.
	PasswordFile string
	// CertFile is the PEM client certificate, for [AuthCert]. It and KeyFile are read again at every TLS handshake,
	// so a renewed certificate is picked up without a restart.
	CertFile string
	// KeyFile is the PEM private key of CertFile, for [AuthCert].
	KeyFile string
}

// String describes a without revealing the password.
func (a Auth) String() string {
	s := fmt.Sprintf("%s user=%q", a.mode(), a.User)
	switch {
	case a.PasswordFile != "":
		s += fmt.Sprintf(" password_file=%q", a.PasswordFile)
	case a.Password != "":
		s += " password=REDACTED"
	case a.CertFile != "":
		s += fmt.Sprintf(" cert_file=%q key_file=%q", a.CertFile, a.KeyFile)
	}
	return s
}

func (a Auth) mode() AuthMode {
	if a.Mode == "" {
		return AuthPassword
	}
	return a.Mode
}

// Validate reports whether a is a well-formed variant of its mode.
func (a Auth) Validate() error {
	if a.User == "" {
		return errors.New("store: auth user is required")
	}
	password := a.Password != "" || a.PasswordFile != ""
	cert := a.CertFile != "" || a.KeyFile != ""
	switch a.mode() {
	case AuthPassword:
		if a.Password != "" && a.PasswordFile != "" {
			return errors.New("store: password auth takes a password or a password file, not both")
		}
		if !password {
			return errors.New("store: password auth needs a password or a password file")
		}
		if cert {
			return errors.New("store: password auth takes no client certificate")
		}
	case AuthCert:
		if a.CertFile == "" || a.KeyFile == "" {
			return errors.New("store: cert auth needs a certificate file and a key file")
		}
		if password {
			return errors.New("store: cert auth takes no password")
		}
	case AuthGCPIAM, AuthAWSIAM:
		if password {
			return fmt.Errorf("store: %s auth takes no password", a.Mode)
		}
		if cert {
			return fmt.Errorf("store: %s auth takes no client certificate", a.Mode)
		}
	default:
		return fmt.Errorf("store: unknown auth mode %q (want password, cert, gcp-iam or aws-iam)", a.Mode)
	}
	return nil
}

// Config is the connection contract shared by ktiro, kagent and Substrate: {host, port, name, sslmode, rootCA, auth}.
type Config struct {
	// Host is the server host name.
	Host string
	// Port is the server port; zero means [DefaultPort].
	Port uint16
	// Name is the database name.
	Name string
	// SSLMode is a libpq sslmode; empty means [DefaultSSLMode].
	SSLMode string
	// RootCAFile is a path to a PEM bundle that verifies the server certificate. A path rather than bytes, because
	// every provisioner delivers the CA as a mounted file (CNPG's <cluster>-ca Secret, the Cloud SQL or RDS bundle).
	// Empty means the system roots.
	RootCAFile string
	// Auth is how to log in.
	Auth Auth
}

// Validate reports whether c is complete and consistent.
func (c Config) Validate() error {
	if c.Host == "" {
		return errors.New("store: database host is required")
	}
	if c.Name == "" {
		return errors.New("store: database name is required")
	}
	if c.SSLMode != "" && !sslModes[c.SSLMode] {
		return fmt.Errorf("store: unknown sslmode %q", c.SSLMode)
	}
	if c.Auth.mode() == AuthCert && !tlsRequired[c.sslMode()] {
		return fmt.Errorf("store: cert auth needs TLS on every connection, not sslmode %q", c.sslMode())
	}
	return c.Auth.Validate()
}

func (c Config) port() uint16 {
	if c.Port == 0 {
		return DefaultPort
	}
	return c.Port
}

func (c Config) sslMode() string {
	if c.SSLMode == "" {
		return DefaultSSLMode
	}
	return c.SSLMode
}

// ConfigFromEnv reads a [Config] from the <prefix>_* seed variables listed in the package documentation and validates
// it. An empty prefix means [EnvPrefix].
//
// A prefix under EnvPrefix, such as [MigratorEnvPrefix], inherits the connection (HOST, PORT, NAME, SSLMODE,
// ROOT_CA_FILE and AUTH) from KTIRO_DATABASE_* wherever its own variable is unset, but never the credential: USER,
// PASSWORD_FILE, PASSWORD, CERT_FILE and KEY_FILE are always its own. It does not read the password, certificate or CA
// files; [Open] and [Migrate] do.
func ConfigFromEnv(prefix string) (Config, error) {
	return configFromLookup(prefix, os.LookupEnv)
}

func configFromLookup(prefix string, lookup func(string) (string, bool)) (Config, error) {
	if prefix == "" {
		prefix = EnvPrefix
	}
	prefix = strings.TrimSuffix(prefix, "_")
	own := func(suffix string) string {
		v, _ := lookup(prefix + "_" + suffix)
		return strings.TrimSpace(v)
	}
	inherits := strings.HasPrefix(prefix, EnvPrefix+"_")
	conn := func(suffix string) string {
		v := own(suffix)
		if v == "" && inherits {
			v, _ = lookup(EnvPrefix + "_" + suffix)
			v = strings.TrimSpace(v)
		}
		return v
	}
	c := Config{
		Host:       conn("HOST"),
		Name:       conn("NAME"),
		SSLMode:    conn("SSLMODE"),
		RootCAFile: conn("ROOT_CA_FILE"),
		Auth: Auth{
			Mode:         AuthMode(conn("AUTH")),
			User:         own("USER"),
			PasswordFile: own("PASSWORD_FILE"),
			CertFile:     own("CERT_FILE"),
			KeyFile:      own("KEY_FILE"),
		},
	}
	// The password is taken verbatim: spaces may be part of it.
	c.Auth.Password, _ = lookup(prefix + "_PASSWORD")
	if p := conn("PORT"); p != "" {
		n, err := strconv.ParseUint(p, 10, 16)
		if err != nil || n == 0 {
			return Config{}, fmt.Errorf("store: %s_PORT: %q is not a port", prefix, p)
		}
		c.Port = uint16(n)
	}
	if c.Auth.Mode == "" {
		c.Auth.Mode = AuthPassword
	}
	if err := c.Validate(); err != nil {
		return Config{}, fmt.Errorf("%w (reading %s_*)", err, prefix)
	}
	return c, nil
}
