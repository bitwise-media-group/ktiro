// Copyright 2026 Bitwise Media Group Ltd.
// SPDX-License-Identifier: MIT

package oci

import (
	"errors"
	"testing"
)

func TestChannelNewest(t *testing.T) {
	tests := []struct {
		name    string
		channel Channel
		tags    []string
		want    string
	}{
		{
			"edge orders by version before timestamp", ChannelEdge,
			[]string{"1.3.9-edge.20261201000000.gaaaaaaa", "1.4.0-edge.20261101000000.gbbbbbbb"},
			"1.4.0-edge.20261101000000.gbbbbbbb",
		},
		{
			"edge orders one version's builds by timestamp", ChannelEdge,
			[]string{"1.4.0-edge.20261102000000.gbbbbbbb", "1.4.0-edge.20261101235959.gccccccc"},
			"1.4.0-edge.20261102000000.gbbbbbbb",
		},
		{
			"edge compares versions numerically", ChannelEdge,
			[]string{"0.10.0-edge.20260101000000.g1234567", "0.9.0-edge.20261231000000.g1234567"},
			"0.10.0-edge.20260101000000.g1234567",
		},
		{
			"edge ignores releases and sha tags", ChannelEdge,
			[]string{"v2.0.0", "sha-0123456789abcdef0123456789abcdef01234567", "1.0.0-edge.20260101000000.g1234567"},
			"1.0.0-edge.20260101000000.g1234567",
		},
		{
			"edge takes a full commit", ChannelEdge,
			[]string{"1.0.0-edge.20260101000000.g0123456789abcdef0123456789abcdef01234567"},
			"1.0.0-edge.20260101000000.g0123456789abcdef0123456789abcdef01234567",
		},
		{
			"stable picks the newest release", ChannelStable,
			[]string{"v1.9.0", "v1.10.0", "v1.2.3", "1.11.0-edge.20260101000000.g1234567"},
			"v1.10.0",
		},
		{
			"stable ignores anything that is not vX.Y.Z", ChannelStable,
			[]string{"1.0.0", "v2.0.0-rc.1", "latest", "sha-abc", "v1.0.0"},
			"v1.0.0",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := tt.channel.Newest(tt.tags)
			if err != nil || got != tt.want {
				t.Errorf("Newest = %q, %v; want %q", got, err, tt.want)
			}
		})
	}
}

func TestChannelNewestNone(t *testing.T) {
	tests := []struct {
		channel Channel
		tags    []string
	}{
		{ChannelStable, nil},
		{ChannelStable, []string{"1.0.0-edge.20260101000000.g1234567", "sha-abc"}},
		{ChannelEdge, []string{"v1.0.0", "1.0.0-edge.2026010100000.g1234567", "1.0.0-edge.20260101000000.gABCDEF0"}},
	}
	for _, tt := range tests {
		t.Run(string(tt.channel), func(t *testing.T) {
			if got, err := tt.channel.Newest(tt.tags); !errors.Is(err, ErrNoRelease) {
				t.Errorf("Newest(%v) = %q, %v; want ErrNoRelease", tt.tags, got, err)
			}
		})
	}
}

func TestParseChannel(t *testing.T) {
	tests := []struct {
		in      string
		want    Channel
		wantErr bool
	}{
		{"edge", ChannelEdge, false},
		{"stable", ChannelStable, false},
		{"latest", "", true},
		{"", "", true},
	}
	for _, tt := range tests {
		t.Run(tt.in, func(t *testing.T) {
			got, err := ParseChannel(tt.in)
			if got != tt.want || (err != nil) != tt.wantErr {
				t.Errorf("ParseChannel(%q) = %q, %v", tt.in, got, err)
			}
		})
	}
}

func TestTagVersion(t *testing.T) {
	tests := []struct{ tag, want string }{
		{"v1.2.3", "1.2.3"},
		{"1.3.0-edge.20261109153012.g70d3589", "1.3.0-edge.20261109153012.g70d3589"},
		{"sha-70d3589", "sha-70d3589"},
		{"v1.2.3-rc.1", "v1.2.3-rc.1"},
	}
	for _, tt := range tests {
		if got := TagVersion(tt.tag); got != tt.want {
			t.Errorf("TagVersion(%q) = %q, want %q", tt.tag, got, tt.want)
		}
	}
}

func TestParseReference(t *testing.T) {
	const d = "sha256:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	tests := []struct {
		in      string
		want    Reference
		wantErr bool
	}{
		{"oci://r.example/templates/toolchain", Reference{Registry: "r.example", Repository: "templates/toolchain"}, false},
		{"localhost:5000/templates/x:v1.0.0", Reference{Registry: "localhost:5000", Repository: "templates/x",
			Tag: "v1.0.0"}, false},
		{"oci://r.example/t/x@" + d, Reference{Registry: "r.example", Repository: "t/x", Digest: d}, false},
		{"r.example/t/x:v1@" + d, Reference{Registry: "r.example", Repository: "t/x", Tag: "v1", Digest: d}, false},
		{"europe-docker.pkg.dev/p/r/templates/toolchain", Reference{Registry: "europe-docker.pkg.dev",
			Repository: "p/r/templates/toolchain"}, false},
		{"toolchain", Reference{}, true},
		{"oci://r.example/", Reference{}, true},
		{"r.example/UPPER", Reference{}, true},
		{"r.example/t/x@sha256:abc", Reference{}, true},
		{"r.example/t/x:bad tag", Reference{}, true},
	}
	for _, tt := range tests {
		t.Run(tt.in, func(t *testing.T) {
			got, err := ParseReference(tt.in)
			if (err != nil) != tt.wantErr || got != tt.want {
				t.Fatalf("ParseReference(%q) = %+v, %v; want %+v (error %v)", tt.in, got, err, tt.want, tt.wantErr)
			}
			if err == nil && got.Source() != "oci://"+got.Repo() {
				t.Errorf("Source() = %q", got.Source())
			}
		})
	}
}
