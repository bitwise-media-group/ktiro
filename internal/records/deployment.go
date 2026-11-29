// Copyright 2026 Bitwise Media Group Ltd.
// SPDX-License-Identifier: MIT

package records

// Deployment strategies.
const (
	StrategyDark     = "dark"
	StrategyRamp     = "ramp"
	StrategyRollback = "rollback"
)

// Deployment is intents/<id>-<slug>/deployments/NNN-<environment>.yaml: one
// deployment event of an intent's merge set. It is a pure YAML record, with
// no frontmatter fences and no body. Its fields mirror
// schemas/records/deployment.schema.json, in the schema's order, which is
// also the order [Render] writes them in.
type Deployment struct {
	// APIVersion is always [APIVersion].
	APIVersion string `yaml:"apiVersion"`
	// Kind is always [KindDeployment].
	Kind string `yaml:"kind"`
	// Intent is the id of the intent; it matches the directory.
	Intent string `yaml:"intent"`
	// Number is the per-intent sequence; it matches the filename's NNN.
	Number int `yaml:"number"`
	// Environment is the tenant's environment; it matches the filename.
	Environment string `yaml:"environment"`
	// Strategy is dark, ramp or rollback.
	Strategy string `yaml:"strategy"`
	// RollsBack is the deployment number a rollback reverts.
	RollsBack *int `yaml:"rollsBack,omitempty"`
	// Target is where it was deployed.
	Target DeploymentTarget `yaml:"target"`
	// Artifacts are everything the merge set shipped.
	Artifacts []Artifact `yaml:"artifacts"`
	// Flag is the flag the change ships behind; nil without one.
	Flag *DeploymentFlag `yaml:"flag,omitempty"`
	// Canary is Flagger's pod-level analysis.
	Canary DeploymentCanary `yaml:"canary"`

	src *source // where the record was parsed from; nil when built in code
}

// DeploymentTarget is the cluster a deployment went to.
type DeploymentTarget struct {
	// Provider is gke or eks.
	Provider string `yaml:"provider"`
	// Cluster is the cluster's name.
	Cluster string `yaml:"cluster"`
	// Region is optional.
	Region string `yaml:"region,omitempty"`
	// Namespace is the Kubernetes namespace.
	Namespace string `yaml:"namespace"`
}

// Artifact is one artifact a deployment shipped.
type Artifact struct {
	// Name names it.
	Name string `yaml:"name"`
	// Kind is image, manifests, chart or template.
	Kind string `yaml:"kind"`
	// Ref is the OCI repository, without tag or digest.
	Ref string `yaml:"ref"`
	// Tag is optional.
	Tag string `yaml:"tag,omitempty"`
	// Digest is the artifact's digest.
	Digest string `yaml:"digest"`
	// Source is the merged commit it was built from.
	Source ArtifactSource `yaml:"source"`
	// Signature is how its signature was verified.
	Signature ArtifactSignature `yaml:"signature"`
}

// ArtifactSource is the commit an artifact was built from.
type ArtifactSource struct {
	// Repo is owner/name.
	Repo string `yaml:"repo"`
	// Commit is a full commit id.
	Commit string `yaml:"commit"`
}

// ArtifactSignature records how an artifact's signature was verified:
// keyless (Identity and Issuer) or keyed (Key).
type ArtifactSignature struct {
	Identity string `yaml:"identity,omitempty"`
	Issuer   string `yaml:"issuer,omitempty"`
	Key      string `yaml:"key,omitempty"`
	// Bundle is the digest of the sigstore bundle.
	Bundle string `yaml:"bundle"`
	// VerifiedBy are kyverno and/or ktiro.
	VerifiedBy []string `yaml:"verifiedBy"`
}

// DeploymentFlag is a flag and its exposure at deploy time.
type DeploymentFlag struct {
	// Name is the flag's key.
	Name string `yaml:"name"`
	// Exposure is off, reviewers-only, ramping or full.
	Exposure string `yaml:"exposure"`
}

// DeploymentCanary is Flagger's analysis of a deployment.
type DeploymentCanary struct {
	// Status is promoted or rolled-back.
	Status string `yaml:"status"`
	// Steps are the canary's traffic percentages.
	Steps []float64 `yaml:"steps,omitempty"`
	// Analysis is a one-line summary.
	Analysis string `yaml:"analysis,omitempty"`
}

// RecordKind returns [KindDeployment].
func (*Deployment) RecordKind() string { return KindDeployment }

// BodyBytes returns nil: a deployment is pure YAML.
func (*Deployment) BodyBytes() []byte { return nil }

func (*Deployment) pureYAML() {}
