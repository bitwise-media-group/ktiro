// Copyright 2026 Bitwise Media Group Ltd.
// SPDX-License-Identifier: MIT

package cli

import (
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/bitwise-media-group/ktiro/internal/oci"
	"github.com/bitwise-media-group/ktiro/internal/oci/ocitest"
)

func TestTemplatePull(t *testing.T) {
	ref, flags, digests := ociRegistry(t)
	tests := []struct {
		name    string
		args    []string
		wantTag string
		wantA   string
	}{
		{"stable", []string{ref.Source(), "--channel", "stable"}, "v1.0.0", "a\nb\nc\n"},
		{"edge", []string{ref.Source(), "--channel", "edge"}, edgeTwo, "a\nb\nC\n"},
		{"a tag", []string{ref.Source(), "--tag", edgeOne}, edgeOne, "a\nb\nc\n"},
		{"a tag in the reference", []string{ref.Repo() + ":" + edgeTwo}, edgeTwo, "a\nb\nC\n"},
		{"a digest", []string{ref.Source(), "--digest", digests[edgeTwo]}, "", "a\nb\nC\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := filepath.Join(t.TempDir(), "out")
			stdout, err := execute(t, append(append([]string{"template", "pull"}, tt.args...),
				append([]string{"--out", dir}, flags...)...)...)
			if err != nil {
				t.Fatal(err)
			}
			want := ref.Repo()
			if tt.wantTag != "" {
				want += ":" + tt.wantTag
			}
			want += "@" + digests[cmpOr(tt.wantTag, edgeTwo)] + "\n"
			if stdout != want {
				t.Errorf("stdout = %q, want %q", stdout, want)
			}
			if got := readFile(t, filepath.Join(dir, "files", "a.txt")); got != tt.wantA {
				t.Errorf("files/a.txt = %q, want %q", got, tt.wantA)
			}
			if readFile(t, filepath.Join(dir, "template.yaml")) == "" {
				t.Error("template.yaml not extracted")
			}
		})
	}
}

// cmpOr is cmp.Or for two strings, kept local to the table above.
func cmpOr(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

func TestTemplatePullAndVerifyErrors(t *testing.T) {
	ref, flags, digests := ociRegistry(t)
	other := ocitest.NewKey(t)
	otherPub := filepath.Join(t.TempDir(), "other.pub")
	writeTree(t, filepath.Dir(otherPub), map[string]string{"other.pub": string(other.PublicKeyPEM(t))})
	full := filepath.Join(t.TempDir(), "full")
	writeTree(t, full, map[string]string{"x": "x"})
	tests := []struct {
		name   string
		args   []string
		usage  bool
		wantIs error
		want   string
	}{
		{"verify an unsigned artifact", []string{"verify", ref.Repo() + ":unsigned"}, false, oci.ErrNoSignature, ""},
		{"verify against another key", []string{"verify", ref.Repo() + ":v1.0.0", "--key", otherPub}, false,
			oci.ErrUnverified, ""},
		{"verify a tag that is not on the digest", []string{"verify", ref.Repo() + ":v1.0.0@" + digests[edgeTwo]},
			false, nil, "points at"},
		{"verify needs a tag or digest", []string{"verify", ref.Source()}, true, nil, "names no artifact"},
		{"verify a bad reference", []string{"verify", "nope"}, true, nil, "oci reference"},
		{"pull an unsigned artifact", []string{"pull", ref.Source(), "--tag", "unsigned", "--out", t.TempDir()}, false,
			oci.ErrNoSignature, ""},
		{"pull needs --out", []string{"pull", ref.Source(), "--channel", "edge"}, true, nil, "--out"},
		{"pull into a non-empty directory", []string{"pull", ref.Source(), "--channel", "edge", "--out", full}, false,
			nil, "not empty"},
		{"pull with an unknown channel", []string{"pull", ref.Source(), "--channel", "nightly", "--out", t.TempDir()},
			true, nil, "unknown channel"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			args := append([]string{"template"}, tt.args...)
			if !slices.Contains(tt.args, "--key") {
				args = append(args, flags...)
			} else {
				args = append(args, "--plain-http")
			}
			_, err := execute(t, args...)
			if err == nil {
				t.Fatal("succeeded, want an error")
			}
			if tt.wantIs != nil && !errors.Is(err, tt.wantIs) {
				t.Errorf("error = %v, want %v", err, tt.wantIs)
			}
			if !strings.Contains(err.Error(), tt.want) {
				t.Errorf("error = %v, want it to contain %q", err, tt.want)
			}
			if isUsage(err) != tt.usage {
				t.Errorf("isUsage(%v) = %v, want %v", err, isUsage(err), tt.usage)
			}
		})
	}
}
