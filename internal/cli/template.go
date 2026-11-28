// Copyright 2026 Bitwise Media Group Ltd.
// SPDX-License-Identifier: MIT

package cli

import (
	"github.com/spf13/cobra"
)

// newTemplateCmd builds the `ktiro template` group: render templates into a
// repository, keep the repository current with new template versions, and
// pull, verify and build the signed OCI artifacts templates ship as.
//
// Stub: the template-engine agent (render, diff, update --from-dir) replaces
// this file in M1; the oci-client agent (pull, verify, update --channel) and
// template-publish agent (build) extend it in M2.
func newTemplateCmd(opts *Options) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "template",
		Short: "Render, update, pull, verify and build ktiro templates",
	}
	cmd.AddCommand(
		newTemplateRenderCmd(opts),
		newTemplateDiffCmd(opts),
		newTemplateUpdateCmd(opts),
		newTemplatePullCmd(opts),
		newTemplateVerifyCmd(opts),
		newTemplateBuildCmd(opts),
	)
	return cmd
}

// newTemplateRenderCmd builds `ktiro template render`: render a template
// with the given inputs and write .ktiro/template.lock.
func newTemplateRenderCmd(opts *Options) *cobra.Command {
	return &cobra.Command{
		Use:   "render",
		Short: "Render a template into a directory and record it in .ktiro/template.lock",
		RunE: func(cmd *cobra.Command, _ []string) error {
			return opts.notImplemented(cmd, "M1")
		},
	}
}

// newTemplateDiffCmd builds `ktiro template diff`: show what updating to a
// newer template version would change.
func newTemplateDiffCmd(opts *Options) *cobra.Command {
	return &cobra.Command{
		Use:   "diff",
		Short: "Show what updating the rendered template would change",
		RunE: func(cmd *cobra.Command, _ []string) error {
			return opts.notImplemented(cmd, "M1")
		},
	}
}

// newTemplateUpdateCmd builds `ktiro template update`: three-way merge a
// newer template version into the repository, sourced from a local
// directory (--from-dir, M1) or a release channel (--channel, M2).
func newTemplateUpdateCmd(opts *Options) *cobra.Command {
	var fromDir, channel string
	cmd := &cobra.Command{
		Use:   "update",
		Short: "Merge a newer template version into the rendered repository",
		RunE: func(cmd *cobra.Command, _ []string) error {
			if channel != "" {
				return opts.notImplemented(cmd, "M2")
			}
			return opts.notImplemented(cmd, "M1")
		},
	}
	cmd.Flags().StringVar(&fromDir, "from-dir", "", "update from the template source in this directory")
	cmd.Flags().StringVar(&channel, "channel", "", "update to the newest release on this channel: edge or stable")
	cmd.MarkFlagsMutuallyExclusive("from-dir", "channel")
	return cmd
}

// newTemplatePullCmd builds `ktiro template pull`: fetch a template's OCI
// artifact by channel or digest.
func newTemplatePullCmd(opts *Options) *cobra.Command {
	return &cobra.Command{
		Use:   "pull",
		Short: "Pull a template's OCI artifact",
		RunE: func(cmd *cobra.Command, _ []string) error {
			return opts.notImplemented(cmd, "M2")
		},
	}
}

// newTemplateVerifyCmd builds `ktiro template verify`: check a template
// artifact's sigstore bundle against ktiro's release identity.
func newTemplateVerifyCmd(opts *Options) *cobra.Command {
	return &cobra.Command{
		Use:   "verify",
		Short: "Verify a template artifact's signature",
		RunE: func(cmd *cobra.Command, _ []string) error {
			return opts.notImplemented(cmd, "M2")
		},
	}
}

// newTemplateBuildCmd builds `ktiro template build`: package a template
// source directory, with its vendored baseline, as an OCI artifact.
func newTemplateBuildCmd(opts *Options) *cobra.Command {
	return &cobra.Command{
		Use:   "build",
		Short: "Package a template source directory as an OCI artifact",
		RunE: func(cmd *cobra.Command, _ []string) error {
			return opts.notImplemented(cmd, "M2")
		},
	}
}
