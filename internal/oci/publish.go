// Copyright 2026 Bitwise Media Group Ltd.
// SPDX-License-Identifier: MIT

package oci

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	ocispec "github.com/opencontainers/image-spec/specs-go/v1"
	"oras.land/oras-go/v2/errdef"
)

// What publishing did to each tag, in patchy's words (patchy
// internal/build/result.go and promote.go).
const (
	// ActionPushed: the tag was absent and now names the build.
	ActionPushed = "pushed"
	// ActionSkippedCurrent: the tag already named this digest.
	ActionSkippedCurrent = "skipped-current"
	// ActionSkippedTagExists: the edge tag names another digest and was
	// left alone, because tags never move; nothing was signed.
	ActionSkippedTagExists = "skipped-tag-exists"
	// ActionWouldPush is the dry-run row of an edge build.
	ActionWouldPush = "would-push"
	// ActionPromoted: the release tag was absent and now names the build.
	ActionPromoted = "promoted"
	// ActionWouldPromote is the dry-run row of a promotion.
	ActionWouldPromote = "would-promote"
)

var (
	// releaseVersion is the X.Y.Z publishing takes, without a v.
	releaseVersion = regexp.MustCompile(`^[0-9]+[.][0-9]+[.][0-9]+$`)
	// gitCommit is a commit SHA, short or full.
	gitCommit = regexp.MustCompile(`^[0-9a-f]{7,40}$`)
)

// TagRecord is one tag publishing touched.
type TagRecord struct {
	// Tag is the tag.
	Tag string `json:"tag"`
	// Action is one of the Action constants.
	Action string `json:"action"`
	// Digest is what the tag names afterwards.
	Digest string `json:"digest"`
}

// PublishResult reports one publish or promotion.
type PublishResult struct {
	// Mode is edge or promote.
	Mode string `json:"mode"`
	// Repository is <registry>/<repository>.
	Repository string `json:"repository"`
	// Digest is the build's manifest digest.
	Digest string `json:"digest"`
	// Tags lists the tags touched.
	Tags []TagRecord `json:"tags"`
	// From is the edge build a promotion started from.
	From string `json:"from,omitempty"`
	// Revision is the build's org.opencontainers.image.revision.
	Revision string `json:"revision,omitempty"`
	// Signed reports that this run attached a signature; false when the
	// build already carried a valid one (or on a promotion, which signs
	// nothing).
	Signed bool `json:"signed"`
	// Signature is the signature that verified, nil on a dry run.
	Signature *Signature `json:"signature,omitempty"`
	// DryRun reports that nothing was pushed, tagged or signed.
	DryRun bool `json:"dryRun,omitempty"`
}

// Publisher publishes template artifacts the way patchy-publish does: edge
// builds pushed under immutable tags and signed unless already validly
// signed, and releases promoted by tagging an existing, verified build.
type Publisher struct {
	// Client reaches the registry.
	Client *Client
	// Signer signs edge builds; promotion signs nothing.
	Signer Signer
	// Verifier is the signing configuration's own check: an edge build that
	// already verifies is not re-signed, a fresh signature must verify, and
	// only a build that verifies is promoted.
	Verifier Verifier
	// Fetcher vendors baselines; nil uses [GitFetcher].
	Fetcher BaselineFetcher
}

// EdgeOptions describe an edge build.
type EdgeOptions struct {
	// Dir is the template source directory.
	Dir string
	// Version is the next release's X.Y.Z.
	Version string
	// Revision is the commit built.
	Revision string
	// Branch is the branch it is on, for the revision annotation; "main"
	// when empty.
	Branch string
	// Source is the repository URL for the source annotation.
	Source string
	// Time is the commit's time, which the tag carries (patchy's
	// PATCHY_TIMESTAMP, from SOURCE_DATE_EPOCH).
	Time time.Time
	// DryRun builds and packs, and reports the digest and tag, but pushes
	// and signs nothing.
	DryRun bool
}

// EdgeTag is the edge build tag patchy.yaml templates as
// ${VERSION}-edge.${PATCHY_TIMESTAMP}.g${GIT_COMMIT:0:7}.
func EdgeTag(version string, t time.Time, revision string) (string, error) {
	switch {
	case !releaseVersion.MatchString(version):
		return "", fmt.Errorf("version %q: want X.Y.Z", version)
	case !gitCommit.MatchString(revision):
		return "", fmt.Errorf("revision %q: want a commit SHA", revision)
	}
	return version + "-edge." + t.UTC().Format("20060102150405") + ".g" + revision[:7], nil
}

// Edge builds the template in o.Dir (vendoring its baseline), packs it as a
// Flux artifact annotated with its source and revision, pushes it to repo
// as an edge build, and signs it unless it already carries a signature the
// Verifier accepts. An edge tag already naming another digest is left
// alone and reported, as patchy does; nothing is signed then.
func (p *Publisher) Edge(ctx context.Context, repo Reference, o EdgeOptions) (*PublishResult, error) {
	tag, err := EdgeTag(o.Version, o.Time, o.Revision)
	if err != nil {
		return nil, err
	}
	branch := o.Branch
	if branch == "" {
		branch = "main"
	}
	work, err := os.MkdirTemp("", "ktiro-publish-")
	if err != nil {
		return nil, err
	}
	defer func() { _ = os.RemoveAll(work) }()
	tree := filepath.Join(work, "tree")
	if _, err := Build(ctx, o.Dir, tree, p.Fetcher); err != nil {
		return nil, err
	}
	revision := branch + "@sha1:" + o.Revision
	packed, err := Pack(os.DirFS(tree), map[string]string{SourceAnnotation: o.Source, RevisionAnnotation: revision})
	if err != nil {
		return nil, err
	}
	res := &PublishResult{
		Mode: "edge", Repository: repo.Repo(), Digest: packed.Descriptor.Digest.String(), Revision: revision,
		DryRun: o.DryRun,
	}
	rec := TagRecord{Tag: tag, Digest: res.Digest}
	if o.DryRun {
		rec.Action = ActionWouldPush
		res.Tags = []TagRecord{rec}
		return res, nil
	}
	if p.Signer == nil || p.Verifier == nil {
		return nil, errors.New("publish: an edge build needs a signer and a verifier")
	}
	ref := repo
	ref.Tag, ref.Digest = tag, ""
	cur, exists, err := p.current(ctx, ref)
	switch {
	case err != nil:
		return nil, err
	case exists && cur.Digest == packed.Descriptor.Digest:
		rec.Action = ActionSkippedCurrent
	case exists:
		rec.Action, rec.Digest = ActionSkippedTagExists, cur.Digest.String()
		res.Tags = []TagRecord{rec}
		return res, nil
	default:
		if _, err := p.Client.Push(ctx, ref, packed); err != nil {
			return nil, err
		}
		rec.Action = ActionPushed
	}
	res.Tags = []TagRecord{rec}
	if res.Signature, res.Signed, err = p.ensureSigned(ctx, repo, packed.Descriptor); err != nil {
		return nil, err
	}
	return res, nil
}

// PromoteOptions describe a promotion.
type PromoteOptions struct {
	// Version is the released X.Y.Z; the release tag is vX.Y.Z.
	Version string
	// Revision, when set, is the commit the newest X.Y.Z edge build must
	// have been built from: the release commit, whose edge build the
	// release run has just published.
	Revision string
	// DryRun resolves and verifies the build, but tags nothing.
	DryRun bool
}

// Promote adds vX.Y.Z to the newest X.Y.Z-edge.* build in repo, as `patchy
// build promote --from "${VERSION}-edge.*" --tag "v${VERSION}"` does: only a
// build carrying a valid signature is promoted, nothing is signed (the
// build already is), and tags never move: vX.Y.Z already on that digest is
// skipped-current, on another digest an error.
func (p *Publisher) Promote(ctx context.Context, repo Reference, o PromoteOptions) (*PublishResult, error) {
	if !releaseVersion.MatchString(o.Version) {
		return nil, fmt.Errorf("version %q: want X.Y.Z", o.Version)
	}
	if p.Verifier == nil {
		return nil, errors.New("promote: needs a verifier")
	}
	tags, err := p.Client.Tags(ctx, repo)
	if err != nil {
		return nil, err
	}
	var builds []string
	for _, t := range tags {
		if strings.HasPrefix(t, o.Version+"-edge.") {
			builds = append(builds, t)
		}
	}
	from, err := ChannelEdge.Newest(builds)
	if err != nil {
		return nil, fmt.Errorf("%s: no %s-edge.* build to promote", repo.Repo(), o.Version)
	}
	fromRef := repo
	fromRef.Tag, fromRef.Digest = from, ""
	desc, err := p.Client.Resolve(ctx, fromRef)
	if err != nil {
		return nil, err
	}
	m, err := p.Client.Manifest(ctx, repo, desc)
	if err != nil {
		return nil, err
	}
	res := &PublishResult{
		Mode: "promote", Repository: repo.Repo(), Digest: desc.Digest.String(), From: from,
		Revision: m.Annotations[RevisionAnnotation], DryRun: o.DryRun,
	}
	if o.Revision != "" && !strings.HasSuffix(res.Revision, "sha1:"+o.Revision) {
		return nil, fmt.Errorf("%s: the newest %s-edge build, %s, was built from %q, not %s", repo.Repo(), o.Version,
			from, res.Revision, o.Revision)
	}
	if res.Signature, err = p.verify(ctx, repo, desc); err != nil {
		return nil, fmt.Errorf("%s: only a signed build is promoted: %w", fromRef, err)
	}
	target := repo
	target.Tag, target.Digest = "v"+o.Version, ""
	rec := TagRecord{Tag: target.Tag, Digest: res.Digest}
	cur, exists, err := p.current(ctx, target)
	switch {
	case err != nil:
		return nil, err
	case exists && cur.Digest == desc.Digest:
		rec.Action = ActionSkippedCurrent
	case exists:
		return nil, fmt.Errorf("%s already points at %s, not %s (%s); tags never move", target, cur.Digest,
			desc.Digest, from)
	case o.DryRun:
		rec.Action = ActionWouldPromote
	default:
		if err := p.Client.Tag(ctx, target, desc); err != nil {
			return nil, err
		}
		rec.Action = ActionPromoted
	}
	res.Tags = []TagRecord{rec}
	return res, nil
}

// current resolves ref's tag, reporting whether it exists.
func (p *Publisher) current(ctx context.Context, ref Reference) (ocispec.Descriptor, bool, error) {
	desc, err := p.Client.Resolve(ctx, ref)
	if errors.Is(err, errdef.ErrNotFound) {
		return ocispec.Descriptor{}, false, nil
	}
	return desc, err == nil, err
}

// verify checks desc's signatures with the Verifier.
func (p *Publisher) verify(ctx context.Context, repo Reference, desc ocispec.Descriptor) (*Signature, error) {
	bundles, err := p.Client.Bundles(ctx, repo, desc)
	if err != nil {
		return nil, err
	}
	return p.Verifier.Verify(ctx, desc, bundles)
}

// ensureSigned is patchy's verify-then-sign step (patchy
// internal/mirror/sign/ensure.go): a build that already verifies is left
// alone, so a re-run stays idempotent; anything else is signed, and the new
// signature must then verify.
func (p *Publisher) ensureSigned(ctx context.Context, repo Reference, desc ocispec.Descriptor) (*Signature, bool,
	error) {
	if sig, err := p.verify(ctx, repo, desc); err == nil {
		return sig, false, nil
	}
	b, err := p.Signer.Sign(ctx, desc)
	if err != nil {
		return nil, false, err
	}
	if _, err := p.Client.AttachBundle(ctx, repo, desc, b, nil); err != nil {
		return nil, false, err
	}
	sig, err := p.verify(ctx, repo, desc)
	if err != nil {
		return nil, false, fmt.Errorf("%s: the new signature does not verify: %w", repo.WithDigest(desc.Digest.String()),
			err)
	}
	return sig, true, nil
}
