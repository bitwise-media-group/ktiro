// Copyright 2026 Bitwise Media Group Ltd.
// SPDX-License-Identifier: MIT

package template

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
)

func TestMergeInputs(t *testing.T) {
	tests := []struct {
		name       string
		base, over Inputs
		want       Inputs
	}{
		{"adds a key", Inputs{"org": "acme"}, Inputs{"valueMetric": "lead time"},
			Inputs{"org": "acme", "valueMetric": "lead time"}},
		{"replaces a scalar", Inputs{"org": "acme"}, Inputs{"org": "globex"}, Inputs{"org": "globex"}},
		{"merges objects recursively",
			Inputs{"tenant": map[string]any{"org": "acme", "forge": "github"}},
			Inputs{"tenant": map[string]any{"org": "globex", "region": "eu"}},
			Inputs{"tenant": map[string]any{"org": "globex", "forge": "github", "region": "eu"}}},
		{"replaces a list", Inputs{"teams": []any{"a", "b"}}, Inputs{"teams": []any{"c"}}, Inputs{"teams": []any{"c"}}},
		{"an object replaces a scalar", Inputs{"tenant": "acme"}, Inputs{"tenant": map[string]any{"org": "acme"}},
			Inputs{"tenant": map[string]any{"org": "acme"}}},
		{"null replaces", Inputs{"org": "acme"}, Inputs{"org": nil}, Inputs{"org": nil}},
		{"no override", Inputs{"org": "acme"}, nil, Inputs{"org": "acme"}},
		{"no base", nil, Inputs{"org": "acme"}, Inputs{"org": "acme"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			before := MergeInputs(nil, tt.base) // a deep copy to compare against
			if got := MergeInputs(tt.base, tt.over); !reflect.DeepEqual(got, tt.want) {
				t.Errorf("MergeInputs = %v, want %v", got, tt.want)
			}
			if !reflect.DeepEqual(MergeInputs(nil, tt.base), before) {
				t.Errorf("MergeInputs modified base: %v", tt.base)
			}
		})
	}
}

// overrideTemplate is updateTemplate with extra inputs schema properties
// and a policy.md rendering .ValueMetric when it is required.
func overrideTemplate(version string, requireValueMetric bool) FSSource {
	inputs := "inputs: {type: object, additionalProperties: false, required: [org], properties: {org: {type: string}}}"
	files := map[string]string{"files/greeting.txt.tmpl": "hello {{ .Org }}\n"}
	if requireValueMetric {
		inputs = "inputs: {type: object, additionalProperties: false, required: [org, valueMetric], " +
			"properties: {org: {type: string}, valueMetric: {type: string}}}"
		files["files/policy.md.tmpl"] = "value metric: {{ .ValueMetric }}\n"
	}
	return mapSource(minimalManifest("app", "  version: "+version, inputs, "render: ['*.tmpl']"), files)
}

func TestUpdateWithInputs(t *testing.T) {
	tests := []struct {
		name       string
		next       Source
		override   Inputs
		wantErr    []string // NextInputsError problems
		wantFiles  map[string]string
		wantInputs Inputs
	}{
		{
			name:    "a new required input fails without --inputs",
			next:    overrideTemplate("1.1.0", true),
			wantErr: []string{"valueMetric: missing"},
		},
		{
			name:       "a new required input succeeds with --inputs",
			next:       overrideTemplate("1.1.0", true),
			override:   Inputs{"valueMetric": "lead time"},
			wantFiles:  map[string]string{"greeting.txt": "hello acme\n", "policy.md": "value metric: lead time\n"},
			wantInputs: Inputs{"org": "acme", "valueMetric": "lead time"},
		},
		{
			name:     "an invalid override names the input",
			next:     overrideTemplate("1.1.0", true),
			override: Inputs{"valueMetric": 3},
			wantErr:  []string{"valueMetric: got number, want string"},
		},
		{
			// Base renders with the old value, so the change is upstream's
			// and lands cleanly.
			name:       "a changed value re-renders next only",
			next:       overrideTemplate("1.1.0", false),
			override:   Inputs{"org": "globex"},
			wantFiles:  map[string]string{"greeting.txt": "hello globex\n"},
			wantInputs: Inputs{"org": "globex"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := renderInto(t, overrideTemplate("1.0.0", false))
			var opts []UpdateOption
			if tt.override != nil {
				opts = append(opts, WithInputs(tt.override))
			}
			res, err := Update(context.Background(), overrideTemplate("1.0.0", false), tt.next, updateInputs, dir,
				opts...)
			if tt.wantErr != nil {
				var ne *NextInputsError
				if !errors.As(err, &ne) || !errors.Is(err, ErrInvalidInputs) {
					t.Fatalf("Update = %v, want a NextInputsError wrapping ErrInvalidInputs", err)
				}
				if !reflect.DeepEqual(ne.Problems, tt.wantErr) {
					t.Errorf("problems = %q, want %q", ne.Problems, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if !res.Clean {
				t.Errorf("update conflicted: %v", res.Conflicts())
			}
			got := treeOf(t, dir)
			for p, want := range tt.wantFiles {
				if got[p] != want {
					t.Errorf("%s = %q, want %q", p, got[p], want)
				}
			}
			lock, err := ReadLock(dir)
			if err != nil {
				t.Fatal(err)
			}
			e, _ := lock.Entry("app")
			hash, _ := tt.wantInputs.Hash()
			if !reflect.DeepEqual(e.Inputs, tt.wantInputs) || e.InputsHash != hash || e.Version != "1.1.0" {
				t.Errorf("lock entry = %+v, want 1.1.0 with inputs %v (%s)", e, tt.wantInputs, hash)
			}
		})
	}
}

func TestPlanWithInputs(t *testing.T) {
	// Plan applies the override the same way, and writes nothing.
	dir := renderInto(t, overrideTemplate("1.0.0", false))
	res, err := Plan(context.Background(), overrideTemplate("1.0.0", false), overrideTemplate("1.1.0", false),
		updateInputs, dir, WithInputs(Inputs{"org": "globex"}))
	if err != nil {
		t.Fatal(err)
	}
	var diff strings.Builder
	if err := res.WriteDiff(&diff); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(diff.String(), "-hello acme\n+hello globex\n") {
		t.Errorf("diff =\n%s\nwant greeting.txt moved to globex", diff.String())
	}
	if got := treeOf(t, dir)["greeting.txt"]; got != "hello acme\n" {
		t.Errorf("Plan wrote greeting.txt = %q", got)
	}
}
