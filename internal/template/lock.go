// Copyright 2026 Bitwise Media Group Ltd.
// SPDX-License-Identifier: MIT

package template

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/santhosh-tekuri/jsonschema/v6"
	"go.yaml.in/yaml/v4"

	schemas "github.com/bitwise-media-group/ktiro/schemas/template"
)

// LockPath is where a repository records the templates rendered into it,
// relative to the repository root.
const LockPath = stateDir + "/template.lock"

// stateDir holds ktiro's own state for a repository, such as its lock.
const stateDir = ".ktiro"

// lockHeader opens every lock ktiro writes.
const lockHeader = "# Written by ktiro template render and update. Do not edit by hand.\n"

// Lock is a parsed .ktiro/template.lock.
// schemas/template/template-lock.schema.json is the contract, and
// docs/records/template-lock.md documents it; keep the three in step.
type Lock struct {
	// APIVersion is always [APIVersion].
	APIVersion string `json:"apiVersion" yaml:"apiVersion"`
	// Kind is always [KindTemplateLock].
	Kind string `json:"kind" yaml:"kind"`
	// Templates holds one entry per template, sorted by name.
	Templates []LockEntry `json:"templates" yaml:"templates"`
}

// LockEntry records one template rendered into the repository.
type LockEntry struct {
	// Name is the template's metadata.name.
	Name string `json:"name" yaml:"name"`
	// Version is the template version rendered.
	Version string `json:"version" yaml:"version"`
	// Digest is the template's content digest, "sha256:<hex>".
	Digest string `json:"digest" yaml:"digest"`
	// Source is where the template came from: dir:<path> or
	// oci://<registry>/<repository>.
	Source string `json:"source" yaml:"source"`
	// Channel is the release channel, edge or stable, an oci:// entry was
	// resolved through and a plain update follows. Empty for an artifact
	// picked by tag or digest, and always for a dir: entry.
	Channel string `json:"channel,omitempty" yaml:"channel,omitempty"`
	// Trust is the signer an oci:// entry's artifact was verified against,
	// which every update verifies the next version against. Nil for a dir:
	// entry.
	Trust *Trust `json:"trust,omitempty" yaml:"trust,omitempty"`
	// Adopted marks a repository that is the template's baseline, checked
	// byte for byte against a render rather than rendered: it is never
	// updated.
	Adopted bool `json:"adopted,omitempty" yaml:"adopted,omitempty"`
	// Inputs are the inputs rendered with; updates re-render with them.
	Inputs Inputs `json:"inputs" yaml:"inputs"`
	// InputsHash is [Inputs.Hash] of Inputs.
	InputsHash string `json:"inputsHash" yaml:"inputsHash"`
	// Conflicts lists the paths the last update left in conflict, until
	// they are resolved and the list removed.
	Conflicts []string `json:"conflicts,omitempty" yaml:"conflicts,omitempty"`
}

// Trust is the signer to verify a template artifact against: a keyless
// identity (a Fulcio certificate's subject and OIDC issuer, each exact or a
// regexp) or a key (gcpkms://, awskms:// or a PEM public key file, as
// given). Exactly one of the two forms is set; trusted material such as a
// sigstore trusted root is not part of it.
type Trust struct {
	// Identity is the exact certificate identity.
	Identity string `json:"identity,omitempty" yaml:"identity,omitempty"`
	// IdentityRegexp matches the certificate identity instead.
	IdentityRegexp string `json:"identityRegexp,omitempty" yaml:"identityRegexp,omitempty"`
	// Issuer is the exact OIDC issuer.
	Issuer string `json:"issuer,omitempty" yaml:"issuer,omitempty"`
	// IssuerRegexp matches the OIDC issuer instead.
	IssuerRegexp string `json:"issuerRegexp,omitempty" yaml:"issuerRegexp,omitempty"`
	// Key is the public key's reference, for a key-signed artifact.
	Key string `json:"key,omitempty" yaml:"key,omitempty"`
}

// String describes the trust for messages.
func (t Trust) String() string {
	if t.Key != "" {
		return "key " + t.Key
	}
	id, issuer := t.Identity, t.Issuer
	if id == "" {
		id = "~" + t.IdentityRegexp
	}
	if issuer == "" {
		issuer = "~" + t.IssuerRegexp
	}
	return "identity " + id + " (issuer " + issuer + ")"
}

// lockSchema is the compiled schemas/template/template-lock.schema.json.
var lockSchema = sync.OnceValues(func() (*jsonschema.Schema, error) {
	return compileEmbedded(schemas.LockURL, schemas.Lock)
})

// NewLock returns an empty lock.
func NewLock() *Lock {
	return &Lock{APIVersion: APIVersion, Kind: KindTemplateLock, Templates: []LockEntry{}}
}

// ParseLock parses and validates a lock, including that every entry's
// inputsHash matches its inputs: the lock is written by ktiro, and inputs
// edited by hand would make an update re-render the base with inputs it was
// never rendered with.
func ParseLock(data []byte) (*Lock, error) {
	raw, err := decodeDocument(data)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", LockPath, err)
	}
	sch, err := lockSchema()
	if err != nil {
		return nil, err
	}
	if err := sch.Validate(raw); err != nil {
		return nil, fmt.Errorf("%s: %w", LockPath, err)
	}
	js, err := json.Marshal(raw)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", LockPath, err)
	}
	var l Lock
	if err := json.Unmarshal(js, &l); err != nil {
		return nil, fmt.Errorf("%s: %w", LockPath, err)
	}
	// Restore the normalised inputs rather than encoding/json's float64s.
	for i, e := range raw.(map[string]any)["templates"].([]any) {
		l.Templates[i].Inputs = Inputs(e.(map[string]any)["inputs"].(map[string]any))
	}
	seen := map[string]bool{}
	for _, e := range l.Templates {
		if seen[e.Name] {
			return nil, fmt.Errorf("%s: template %s is locked twice", LockPath, e.Name)
		}
		seen[e.Name] = true
		hash, err := e.Inputs.Hash()
		if err != nil {
			return nil, fmt.Errorf("%s: template %s: %w", LockPath, e.Name, err)
		}
		if hash != e.InputsHash {
			return nil, fmt.Errorf("%s: template %s: inputsHash %s does not match its inputs (%s)",
				LockPath, e.Name, e.InputsHash, hash)
		}
	}
	return &l, nil
}

// Marshal encodes the lock as YAML, entries sorted by name, so the same
// lock always encodes to the same bytes.
func (l *Lock) Marshal() ([]byte, error) {
	out := *l
	out.APIVersion, out.Kind = APIVersion, KindTemplateLock
	out.Templates = slices.Clone(l.Templates)
	if out.Templates == nil {
		out.Templates = []LockEntry{}
	}
	slices.SortFunc(out.Templates, func(a, b LockEntry) int { return strings.Compare(a.Name, b.Name) })
	for i := range out.Templates {
		if out.Templates[i].Inputs == nil {
			out.Templates[i].Inputs = Inputs{}
		}
	}
	var buf bytes.Buffer
	buf.WriteString(lockHeader)
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	if err := enc.Encode(&out); err != nil {
		return nil, err
	}
	if err := enc.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// Entry returns the entry for the named template.
func (l *Lock) Entry(name string) (LockEntry, bool) {
	i := slices.IndexFunc(l.Templates, func(e LockEntry) bool { return e.Name == name })
	if i < 0 {
		return LockEntry{}, false
	}
	return l.Templates[i], true
}

// Set adds e, or replaces the entry with the same name.
func (l *Lock) Set(e LockEntry) {
	if i := slices.IndexFunc(l.Templates, func(x LockEntry) bool { return x.Name == e.Name }); i >= 0 {
		l.Templates[i] = e
		return
	}
	l.Templates = append(l.Templates, e)
	slices.SortFunc(l.Templates, func(a, b LockEntry) int { return strings.Compare(a.Name, b.Name) })
}

// ReadLock reads dir's .ktiro/template.lock, or returns an empty lock when
// there is none.
func ReadLock(dir string) (*Lock, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	defer func() { _ = root.Close() }()
	return readLock(root)
}

// readLock is ReadLock within an open root.
func readLock(root *os.Root) (*Lock, error) {
	data, err := root.ReadFile(filepath.FromSlash(LockPath))
	if errors.Is(err, fs.ErrNotExist) {
		return NewLock(), nil
	}
	if err != nil {
		return nil, err
	}
	return ParseLock(data)
}

// writeLock writes l to the root's .ktiro/template.lock.
func writeLock(root *os.Root, l *Lock) error {
	data, err := l.Marshal()
	if err != nil {
		return err
	}
	return writeFile(root, File{Path: LockPath, Mode: 0o644, Data: data})
}
