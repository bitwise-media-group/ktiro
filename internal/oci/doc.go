// Copyright 2026 Bitwise Media Group Ltd.
// SPDX-License-Identifier: MIT

// Package oci distributes ktiro templates as signed OCI artifacts
// (docs/adr/0007-templates-as-signed-oci-artifacts.md): it resolves release
// channels to tags, pulls artifacts by digest, and verifies their sigstore
// bundles before anything reads their content.
//
// Templates ride the supply chain ktiro's image and manifests already use,
// so every format here is patchy's:
//
//   - Tags. `patchy build` publishes every push to main as an immutable edge
//     build, <next version>-edge.<UTC yyyymmddhhmmss>.g<short commit>, and
//     `patchy build promote` adds vX.Y.Z to the newest X.Y.Z edge build when
//     a release is cut. A sha-<commit> tag rides along and is no version.
//     [ChannelEdge] and [ChannelStable] pick the newest of each, as the
//     cluster seed's GARArtifactTag/OCIArtifactTag input provider does.
//   - Artifacts. A `patchy build` manifests entry is a Flux OCI artifact: an
//     OCI image manifest whose config is {} with [FluxConfigMediaType] and
//     whose one layer is a deterministic tar.gz of the tree,
//     [FluxContentMediaType]. A template's tree has template.yaml at its root.
//   - Signatures. patchy signs with cosign v3: a sigstore bundle
//     ([BundleMediaType]) attached through the OCI referrers API, holding a
//     DSSE envelope over an in-toto statement whose subject is the
//     manifest's digest. It never writes legacy .sig tags, so none are read;
//     a registry without the referrers API serves the spec's sha256-<hex>
//     fallback index, which oras-go reads transparently.
//
// Verification is keyless by default ([KeylessVerifier]): the certificate
// must name this repository's release workflow on main, issued by GitHub
// Actions' OIDC provider ([DefaultIdentity]), the same identity the cluster
// policies hold the ktiro image to. Clusters that sign with a KMS key
// (cluster.keyed in ktiro-app-manifests' modules/google) verify against
// that key instead ([KeyVerifier]).
//
// [OCISource] ties it together as a [template.Source]: resolve, verify,
// pull, and hand the template engine the tree, with the lock recording the
// artifact's digest. [Client.Push] and [Client.AttachBundle] are the write
// half a future `ktiro template publish` builds on.
//
// [template.Source]: github.com/bitwise-media-group/ktiro/internal/template.Source
package oci
