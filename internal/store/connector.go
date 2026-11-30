// Copyright 2026 Bitwise Media Group Ltd.
// SPDX-License-Identifier: MIT

package store

import (
	"bytes"
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"os"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// ErrNotImplemented is returned by the connectors for auth modes that are part of the contract but not built yet.
var ErrNotImplemented = errors.New("store: not implemented")

// Connector adapts a pool configuration to one [AuthMode]: it sets the user and whatever supplies the credential for
// each new connection (a password, a token, or a dialer).
type Connector interface {
	// Configure prepares cfg to log in. It may fail fast on a credential it cannot read.
	Configure(ctx context.Context, cfg *pgxpool.Config) error
}

// NewConnector returns the [Connector] for a.Mode. It validates a first.
func NewConnector(a Auth) (Connector, error) {
	if err := a.Validate(); err != nil {
		return nil, err
	}
	switch a.mode() {
	case AuthCert:
		return certConnector{user: a.User, certFile: a.CertFile, keyFile: a.KeyFile}, nil
	case AuthGCPIAM:
		return gcpIAMConnector{user: a.User}, nil
	case AuthAWSIAM:
		return awsIAMConnector{user: a.User}, nil
	default:
		return passwordConnector{user: a.User, password: a.Password, passwordFile: a.PasswordFile}, nil
	}
}

// passwordConnector logs in with a password. With a password file, the file is read for every new connection, so a
// rotated CNPG role Secret takes effect as the pool replaces connections.
type passwordConnector struct {
	user         string
	password     string
	passwordFile string
}

func (c passwordConnector) Configure(_ context.Context, cfg *pgxpool.Config) error {
	cfg.ConnConfig.User = c.user
	if _, err := c.secret(); err != nil {
		return err
	}
	cfg.BeforeConnect = func(_ context.Context, cc *pgx.ConnConfig) error {
		pw, err := c.secret()
		if err != nil {
			return err
		}
		cc.User = c.user
		cc.Password = pw
		return nil
	}
	return nil
}

func (c passwordConnector) secret() (string, error) {
	if c.passwordFile == "" {
		return c.password, nil
	}
	b, err := os.ReadFile(c.passwordFile)
	if err != nil {
		return "", fmt.Errorf("store: reading password file: %w", err)
	}
	b = bytes.TrimRight(b, "\r\n")
	if len(b) == 0 {
		return "", fmt.Errorf("store: password file %s is empty", c.passwordFile)
	}
	return string(b), nil
}

// certConnector logs in with a TLS client certificate. The key pair is loaded at every handshake, through
// GetClientCertificate, so a certificate cert-manager renews takes effect as the pool replaces connections.
type certConnector struct {
	user     string
	certFile string
	keyFile  string
}

func (c certConnector) Configure(_ context.Context, cfg *pgxpool.Config) error {
	if _, err := c.keyPair(); err != nil {
		return err
	}
	cfg.ConnConfig.User = c.user
	// Config.Validate allows cert auth only under an sslmode that never falls back to plaintext, so the primary
	// config and every fallback carry TLS.
	configs := []*tls.Config{cfg.ConnConfig.TLSConfig}
	for _, fb := range cfg.ConnConfig.Fallbacks {
		configs = append(configs, fb.TLSConfig)
	}
	for _, tc := range configs {
		if tc == nil {
			return errors.New("store: cert auth needs TLS, but the connection config has none")
		}
		tc.GetClientCertificate = func(*tls.CertificateRequestInfo) (*tls.Certificate, error) {
			return c.keyPair()
		}
	}
	return nil
}

func (c certConnector) keyPair() (*tls.Certificate, error) {
	kp, err := tls.LoadX509KeyPair(c.certFile, c.keyFile)
	if err != nil {
		return nil, fmt.Errorf("store: loading client certificate: %w", err)
	}
	return &kp, nil
}

// gcpIAMConnector will log in to Cloud SQL with IAM database authentication over Workload Identity.
type gcpIAMConnector struct {
	user string
}

func (c gcpIAMConnector) Configure(context.Context, *pgxpool.Config) error {
	// The implementation goes here, using cloud.google.com/go/cloudsqlconn:
	//
	//	d, err := cloudsqlconn.NewDialer(ctx, cloudsqlconn.WithIAMAuthN(), cloudsqlconn.WithLazyRefresh())
	//	cfg.ConnConfig.User = c.user // the service account email without .gserviceaccount.com
	//	cfg.ConnConfig.DialFunc = func(ctx context.Context, _, _ string) (net.Conn, error) {
	//		return d.Dial(ctx, instanceConnectionName) // project:region:instance
	//	}
	//
	// The connector encrypts the channel itself, so sslmode becomes disable on this path. The instance connection name
	// needs a field on Config (or Host carries it); the dialer must be closed with the DB.
	return fmt.Errorf("%w: gcp-iam auth (cloudsqlconn) for user %q", ErrNotImplemented, c.user)
}

// awsIAMConnector will log in to RDS or Aurora with an IAM auth token.
type awsIAMConnector struct {
	user string
}

func (c awsIAMConnector) Configure(context.Context, *pgxpool.Config) error {
	// The implementation goes here: a BeforeConnect that mints a fresh token for each connection, because tokens live
	// fifteen minutes, using github.com/aws/aws-sdk-go-v2/feature/rds/auth:
	//
	//	cfg.ConnConfig.User = c.user
	//	cfg.BeforeConnect = func(ctx context.Context, cc *pgx.ConnConfig) error {
	//		tok, err := auth.BuildAuthToken(ctx, fmt.Sprintf("%s:%d", cc.Host, cc.Port), region, c.user, awsCfg.Credentials)
	//		cc.Password = tok
	//		return err
	//	}
	//
	// RDS requires TLS for IAM auth, so sslmode must be verify-full with the RDS CA bundle as RootCAFile. The region
	// comes from the AWS SDK's default config (IRSA or EKS Pod Identity).
	return fmt.Errorf("%w: aws-iam auth (RDS IAM token) for user %q", ErrNotImplemented, c.user)
}
