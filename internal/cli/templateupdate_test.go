// Copyright 2026 Bitwise Media Group Ltd.
// SPDX-License-Identifier: MIT

package cli

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/bitwise-media-group/ktiro/internal/template"
)

func TestTemplateUpdateSourcesAreExclusive(t *testing.T) {
	_, err := execute(t, "template", "update", "--from-dir", ".", "--channel", "stable")
	if err == nil || !strings.Contains(err.Error(), "none of the others can be") {
		t.Errorf("error = %v, want a mutually-exclusive flags error", err)
	}
}

func TestTemplateUpdate(t *testing.T) {
	tests := []struct {
		name      string
		edit      string
		wantA     string
		wantOut   string
		conflicts []string
	}{
		{"clean", "mine\nb\nc\n", "mine\nb\nC\n", "modified\ta.txt\n", nil},
		{
			"conflict", "a\nb\nmine\n",
			"a\nb\n<<<<<<< current\nmine\n||||||| base app@1.0.0\nc\n=======\nC\n>>>>>>> next app@1.1.0\n",
			"conflict\ta.txt\n", []string{"a.txt"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			base, target := rendered(t)
			next := templateDir(t, "1.1.0", "a\nb\nC\n")
			writeTree(t, target, map[string]string{"a.txt": tt.edit})
			out, err := execute(t, "template", "update", "--from-dir", next, "--base-dir", base, target)
			if tt.conflicts == nil && err != nil {
				t.Fatalf("update: %v", err)
			}
			if tt.conflicts != nil {
				var coded interface{ ExitCode() int }
				if !errors.Is(err, ErrConflict) || !errors.As(err, &coded) || coded.ExitCode() != ExitConflict {
					t.Fatalf("error = %v, want ErrConflict with exit code %d", err, ExitConflict)
				}
			}
			if out != tt.wantOut {
				t.Errorf("output = %q, want %q", out, tt.wantOut)
			}
			if got := readFile(t, filepath.Join(target, "a.txt")); got != tt.wantA {
				t.Errorf("a.txt = %q, want %q", got, tt.wantA)
			}
			lock, err := template.ReadLock(target)
			if err != nil {
				t.Fatal(err)
			}
			e, _ := lock.Entry("app")
			if e.Version != "1.1.0" || strings.Join(e.Conflicts, ",") != strings.Join(tt.conflicts, ",") {
				t.Errorf("lock entry = %+v, want 1.1.0 with conflicts %v", e, tt.conflicts)
			}
		})
	}
}

func TestTemplateUpdateInputs(t *testing.T) {
	tests := []struct {
		name       string
		next       func(t *testing.T) string
		inputs     string // the --inputs document; empty passes none
		wantErr    []string
		wantFiles  map[string]string
		wantInputs template.Inputs
	}{
		{
			name: "a new required input fails without --inputs", next: valueMetricDir,
			wantErr: []string{"valueMetric: missing", "--inputs"},
		},
		{
			name: "a new required input succeeds with --inputs", next: valueMetricDir,
			inputs:     "valueMetric: lead time\n",
			wantFiles:  map[string]string{"README.md": "# acme\n", "policy.md": "value metric: lead time\n"},
			wantInputs: template.Inputs{"org": "acme", "valueMetric": "lead time"},
		},
		{
			// Base renders with the locked acme, so README.md's change is
			// upstream's and applies cleanly.
			name:       "a changed value re-renders next only",
			next:       func(t *testing.T) string { return templateDir(t, "1.1.0", "a\nb\nc\n") },
			inputs:     `{"org": "globex"}`,
			wantFiles:  map[string]string{"README.md": "# globex\n"},
			wantInputs: template.Inputs{"org": "globex"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			base, target := rendered(t)
			args := []string{"template", "update", "--from-dir", tt.next(t), "--base-dir", base, target}
			if tt.inputs != "" {
				args = append(args, "--inputs", writeInputs(t, tt.inputs))
			}
			_, err := execute(t, args...)
			if tt.wantErr != nil {
				if _, ok := errors.AsType[*template.NextInputsError](err); !ok {
					t.Fatalf("error = %v, want a NextInputsError", err)
				}
				for _, want := range tt.wantErr {
					if !strings.Contains(err.Error(), want) {
						t.Errorf("error = %q, want it to contain %q", err, want)
					}
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			for p, want := range tt.wantFiles {
				if got := readFile(t, filepath.Join(target, p)); got != want {
					t.Errorf("%s = %q, want %q", p, got, want)
				}
			}
			lock, err := template.ReadLock(target)
			if err != nil {
				t.Fatal(err)
			}
			e, _ := lock.Entry("app")
			hash, _ := tt.wantInputs.Hash()
			if e.Version != "1.1.0" || e.InputsHash != hash || len(e.Inputs) != len(tt.wantInputs) {
				t.Errorf("lock entry = %+v, want 1.1.0 with inputs %v (%s)", e, tt.wantInputs, hash)
			}
			for k, v := range tt.wantInputs {
				if e.Inputs[k] != v {
					t.Errorf("locked input %s = %v, want %v", k, e.Inputs[k], v)
				}
			}
		})
	}
}

func TestTemplateOCIRenderAndUpdate(t *testing.T) {
	ref, flags, digests := ociRegistry(t)
	target := t.TempDir()
	inputs := writeInputs(t, "org: acme\n")
	args := append([]string{"template", "render", "--ref", ref.Source(), "--channel", "stable", "--inputs", inputs,
		"--out", target}, flags...)
	if _, err := execute(t, args...); err != nil {
		t.Fatalf("render: %v", err)
	}
	lockEntry := func() template.LockEntry {
		t.Helper()
		lock, err := template.ReadLock(target)
		if err != nil {
			t.Fatal(err)
		}
		e, _ := lock.Entry("app")
		return e
	}
	if e := lockEntry(); e.Source != ref.Source() || e.Version != "1.0.0" || e.Digest != digests["v1.0.0"] {
		t.Fatalf("lock entry = %+v, want %s 1.0.0 at %s", e, ref.Source(), digests["v1.0.0"])
	}

	writeTree(t, target, map[string]string{"a.txt": "mine\nb\nc\n"})
	out, err := execute(t, append([]string{"template", "update", "--channel", "edge", target}, flags...)...)
	if err != nil {
		t.Fatalf("update: %v", err)
	}
	if out != "modified\ta.txt\n" || readFile(t, filepath.Join(target, "a.txt")) != "mine\nb\nC\n" {
		t.Errorf("update output %q, a.txt %q; want the merge", out, readFile(t, filepath.Join(target, "a.txt")))
	}
	if e := lockEntry(); e.Version != edgeTwo || e.Digest != digests[edgeTwo] {
		t.Errorf("lock entry = %+v, want %s at %s", e, edgeTwo, digests[edgeTwo])
	}

	// Already at the newest: nothing to do.
	out, err = execute(t, append([]string{"template", "update", "--channel", "edge", target}, flags...)...)
	if err != nil || out != "" {
		t.Errorf("second update = %q, %v; want a no-op", out, err)
	}

	// --inputs still applies at the same version: base and next are the
	// same artifact, rendered with the old and the new inputs.
	out, err = execute(t, append([]string{"template", "update", "--channel", "edge", "--ref", ref.Source(),
		"--inputs", writeInputs(t, "org: globex\n"), target}, flags...)...)
	if err != nil || out != "modified\tREADME.md\n" || readFile(t, filepath.Join(target, "README.md")) != "# globex\n" {
		t.Errorf("update --inputs = %q, %v; README.md %q", out, err, readFile(t, filepath.Join(target, "README.md")))
	}
	if e := lockEntry(); e.Inputs["org"] != "globex" {
		t.Errorf("locked inputs = %v, want org globex", e.Inputs)
	}
}

func TestTemplateUpdateChannelErrors(t *testing.T) {
	ref, flags, _ := ociRegistry(t)
	base, target := rendered(t) // rendered from a directory
	tests := []struct {
		name  string
		args  []string
		usage bool
		want  string
	}{
		{"a directory-rendered lock needs --ref", []string{"--channel", "edge"}, false, "--ref oci://"},
		{"and --base-dir", []string{"--channel", "edge", "--ref", ref.Source()}, false, "--base-dir"},
		{"an unknown channel", []string{"--channel", "nightly"}, true, "unknown channel"},
		{"--ref without --channel", []string{"--ref", ref.Source()}, true, "needs --channel"},
		{"a bad --ref", []string{"--channel", "edge", "--ref", "nope"}, true, "oci reference"},
		{"an empty target", []string{"--channel", "edge", t.TempDir()}, false, "render a template"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			args := append([]string{"template", "update"}, tt.args...)
			if !strings.HasPrefix(tt.name, "an empty") {
				args = append(args, target)
			}
			_, err := execute(t, append(args, flags...)...)
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("error = %v, want it to contain %q", err, tt.want)
			}
			if isUsage(err) != tt.usage {
				t.Errorf("isUsage(%v) = %v, want %v", err, isUsage(err), tt.usage)
			}
		})
	}

	// With both, a directory-rendered target moves onto the channel; the
	// published artifact has the same tree, so only a.txt changes.
	_, err := execute(t, append([]string{"template", "update", "--channel", "edge", "--ref", ref.Source(),
		"--base-dir", base, target}, flags...)...)
	if err != nil {
		t.Fatal(err)
	}
	lock, err := template.ReadLock(target)
	if err != nil {
		t.Fatal(err)
	}
	if e, _ := lock.Entry("app"); e.Source != ref.Source() || e.Version != edgeTwo {
		t.Errorf("lock entry = %+v, want %s from %s", e, edgeTwo, ref.Source())
	}
}
