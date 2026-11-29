// Copyright 2026 Bitwise Media Group Ltd.
// SPDX-License-Identifier: MIT

package cli

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/bitwise-media-group/ktiro/internal/oci"
	"github.com/bitwise-media-group/ktiro/internal/oci/ocitest"
)

// publishCommit is the commit the publish tests build.
const publishCommit = "70d3589aaaabbbbccccddddeeeeffff000011112"

// keyPublishing points publish's signer at a local key, which --key's PEM
// public half verifies, and returns the flags that reach and trust the
// registry.
func keyPublishing(t *testing.T) (oci.Reference, []string) {
	t.Helper()
	key := ocitest.NewKey(t)
	saved := newPublishSigner
	newPublishSigner = func(context.Context, string, string) (oci.Signer, error) { return key.Signer(), nil }
	t.Cleanup(func() { newPublishSigner = saved })
	pub := filepath.Join(t.TempDir(), "cosign.pub")
	writeTree(t, filepath.Dir(pub), map[string]string{"cosign.pub": string(key.PublicKeyPEM(t))})
	ref, err := oci.ParseReference(ocitest.Registry(t, true) + "/templates/app")
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("SOURCE_DATE_EPOCH", "1794238212") // 2026-11-09T15:30:12Z
	return ref, []string{"--plain-http", "--sign", "kms", "--key", pub}
}

func TestTemplatePublish(t *testing.T) {
	ref, flags := keyPublishing(t)
	src := templateDir(t, "1.2.3", "a\n")
	edge := append([]string{"template", "publish", "--mode", "edge", "--from-dir", src, "--repository", ref.Repo(),
		"--version", "1.2.3", "--revision", publishCommit, "--source", "https://github.com/bitwise-media-group/ktiro"},
		flags...)
	promote := append([]string{"template", "publish", "--mode", "promote", "--repository", ref.Repo(),
		"--version", "1.2.3", "--revision", publishCommit}, flags...)
	const tag = "1.2.3-edge.20261109153012.g70d3589"
	steps := []struct {
		name string
		args []string
		want string // the tag line
	}{
		{"edge", edge, "pushed\t" + ref.Repo() + ":" + tag},
		{"edge again", edge, "skipped-current\t" + ref.Repo() + ":" + tag},
		{"promote", promote, "promoted\t" + ref.Repo() + ":v1.2.3"},
		{"promote again", promote, "skipped-current\t" + ref.Repo() + ":v1.2.3"},
	}
	var digest string
	for _, st := range steps {
		out, err := execute(t, st.args...)
		if err != nil {
			t.Fatalf("%s: %v", st.name, err)
		}
		lines := strings.Split(strings.TrimSpace(out), "\n")
		if len(lines) != 2 || lines[1] != st.want || !strings.HasPrefix(lines[0], ref.Repo()+"@sha256:") {
			t.Fatalf("%s: output = %q, want the digest and %q", st.name, out, st.want)
		}
		if digest == "" {
			digest = strings.TrimPrefix(lines[0], ref.Repo()+"@")
		} else if lines[0] != ref.Repo()+"@"+digest {
			t.Errorf("%s: digest %s, want %s throughout", st.name, lines[0], digest)
		}
	}

	// The release verifies and pulls as any consumer reads it.
	if _, err := execute(t, append([]string{"template", "verify", ref.Repo() + ":v1.2.3"}, flags[:1]...)...); err == nil {
		t.Error("verify against the default keyless identity accepted a key signature")
	}
	if _, err := execute(t, "template", "verify", ref.Repo()+":v1.2.3", "--plain-http", "--key", flags[4]); err != nil {
		t.Errorf("verify: %v", err)
	}

	out, err := execute(t, append(promote, "-o", "json")...)
	if err != nil {
		t.Fatal(err)
	}
	var res oci.PublishResult
	if err := json.Unmarshal([]byte(out), &res); err != nil {
		t.Fatalf("json output %q: %v", out, err)
	}
	if res.Mode != "promote" || res.Digest != digest || res.From != tag || res.Revision != "main@sha1:"+publishCommit {
		t.Errorf("json result = %+v", res)
	}
}

func TestTemplatePublishDryRun(t *testing.T) {
	// No registry: a dry run builds and packs only.
	out, err := execute(t, "template", "publish", "--mode", "edge", "--from-dir", templateDir(t, "1.2.3", "a\n"),
		"--repository", "registry.invalid/templates/app", "--version", "1.2.3", "--revision", publishCommit,
		"--dry-run")
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(out), "\n")
	if len(lines) != 2 || !strings.HasPrefix(lines[0], "registry.invalid/templates/app@sha256:") ||
		!strings.HasPrefix(lines[1], "would-push\tregistry.invalid/templates/app:1.2.3-edge.") {
		t.Errorf("output = %q", out)
	}
}

func TestTemplatePublishErrors(t *testing.T) {
	src := templateDir(t, "1.2.3", "a\n")
	base := []string{"template", "publish", "--repository", "r.example/templates/app", "--version", "1.2.3"}
	tests := []struct {
		name  string
		args  []string
		usage bool
		want  string
	}{
		{"no repository", []string{"template", "publish", "--version", "1.2.3", "--mode", "promote"}, true,
			"--repository and --version"},
		{"no mode", nil, true, `--mode "": want edge or promote`},
		{"edge needs a revision", []string{"--mode", "edge", "--from-dir", src}, true, "--from-dir and --revision"},
		{"promote builds nothing", []string{"--mode", "promote", "--from-dir", src}, true, "builds nothing"},
		{"kms needs a key", []string{"--mode", "promote", "--sign", "kms"}, true, "--sign kms needs --key"},
		{"keyless takes no key", []string{"--mode", "promote", "--sign", "keyless", "--key", "k"}, true,
			"--key signs with a KMS key"},
		{"an unknown signer", []string{"--mode", "promote", "--sign", "gpg"}, true, `--sign "gpg"`},
		{"an unknown output", []string{"--mode", "promote", "-o", "yaml"}, true, `--output "yaml"`},
		{"a tagged repository", []string{"--mode", "promote", "--repository", "r.example/t/app:v1"}, true,
			"publishing picks the tags"},
		{"a bad version", []string{"--mode", "edge", "--from-dir", src, "--revision", publishCommit, "--version",
			"v1.2.3", "--dry-run"}, false, "want X.Y.Z"},
		{"a bad revision", []string{"--mode", "edge", "--from-dir", src, "--revision", "main", "--dry-run"}, false,
			"want a commit SHA"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			args := tt.args
			if len(args) == 0 || args[0] != "template" {
				args = append(append([]string{}, base...), tt.args...)
			}
			_, err := execute(t, args...)
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("error = %v, want it to contain %q", err, tt.want)
			}
			if isUsage(err) != tt.usage {
				t.Errorf("isUsage(%v) = %v, want %v", err, isUsage(err), tt.usage)
			}
		})
	}
}

func TestWorkflowIdentity(t *testing.T) {
	tests := []struct{ server, ref, want string }{
		{"https://github.com", "bitwise-media-group/ktiro/.github/workflows/release.yaml@refs/heads/main",
			"https://github.com/bitwise-media-group/ktiro/.github/workflows/release.yaml@refs/heads/main"},
		{"", "x", ""},
		{"https://github.com", "", ""},
	}
	for _, tt := range tests {
		t.Setenv("GITHUB_SERVER_URL", tt.server)
		t.Setenv("GITHUB_WORKFLOW_REF", tt.ref)
		if got := workflowIdentity(); got != tt.want {
			t.Errorf("workflowIdentity(%q, %q) = %q, want %q", tt.server, tt.ref, got, tt.want)
		}
	}
}
