// Copyright 2026 Bitwise Media Group Ltd.
// SPDX-License-Identifier: MIT

package crypto

import (
	"context"
	"fmt"
	"sync"

	"github.com/aws/aws-sdk-go-v2/config"
	awskmssdk "github.com/aws/aws-sdk-go-v2/service/kms"
	"github.com/tink-crypto/tink-go-awskms/v3/integration/awskms"
	"github.com/tink-crypto/tink-go/v2/core/registry"
	"github.com/tink-crypto/tink-go/v2/tink"
)

// AWSKMS is the AWS KMS KEKProvider. It authenticates with the SDK's default
// credential chain, which on EKS is the pod's IRSA web identity; it never
// reads a key file. It keeps one KMS client per region, made on first use.
//
// AWS KMS rotates a key in place under the same ARN and does not report
// which backing key encrypted, so AWSKMS does not implement KEKVersioner:
// the keyring versions AWS KEKs by Config.KEKGeneration.
type AWSKMS struct {
	// NewKMS makes the KMS client for a region. Nil means the SDK's default
	// configuration for that region. Tests set it to a fake.
	NewKMS func(ctx context.Context, region string) (awskms.KMSAPI, error)

	mu      sync.Mutex
	clients map[string]registry.KMSClient
}

var _ KEKProvider = (*AWSKMS)(nil)

// KEK implements KEKProvider for awskms:// and aws-kms:// URIs.
func (p *AWSKMS) KEK(ctx context.Context, keyURI string) (tink.AEAD, error) {
	u, err := parseScheme(keyURI, SchemeAWSKMS)
	if err != nil {
		return nil, err
	}
	c, err := p.client(ctx, u.Region)
	if err != nil {
		return nil, err
	}
	a, err := c.GetAEAD(u.Tink)
	if err != nil {
		return nil, fmt.Errorf("crypto: awskms: %w", err)
	}
	return a, nil
}

func (p *AWSKMS) client(ctx context.Context, region string) (registry.KMSClient, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if c, ok := p.clients[region]; ok {
		return c, nil
	}
	newKMS := p.NewKMS
	if newKMS == nil {
		newKMS = defaultAWSKMS
	}
	api, err := newKMS(ctx, region)
	if err != nil {
		return nil, fmt.Errorf("crypto: awskms: %s: %w", region, err)
	}
	// The prefix only gates Supported; every aws-kms:// URI routed to this
	// region's client is accepted, whether an ARN, alias or bare key id.
	c, err := awskms.NewClientWithOptions(ctx, tinkAWSPrefix, awskms.WithKMS(api))
	if err != nil {
		return nil, fmt.Errorf("crypto: awskms: %w", err)
	}
	if p.clients == nil {
		p.clients = map[string]registry.KMSClient{}
	}
	p.clients[region] = c
	return c, nil
}

func defaultAWSKMS(ctx context.Context, region string) (awskms.KMSAPI, error) {
	cfg, err := config.LoadDefaultConfig(ctx, config.WithRegion(region))
	if err != nil {
		return nil, err
	}
	return awskmssdk.NewFromConfig(cfg), nil
}
