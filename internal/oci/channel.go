// Copyright 2026 Bitwise Media Group Ltd.
// SPDX-License-Identifier: MIT

package oci

import (
	"cmp"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// Channel is a release channel: a rule that picks the newest of a
// repository's immutable tags. No tag ever moves; a channel is only ever
// resolved.
type Channel string

// The channels patchy publishes.
const (
	// ChannelStable follows releases: the newest vX.Y.Z, which `patchy build
	// promote` adds to the newest X.Y.Z edge build when a release is cut.
	ChannelStable Channel = "stable"
	// ChannelEdge follows every push to main: the newest
	// <version>-edge.<yyyymmddhhmmss>.g<commit>, ordered by version, then
	// timestamp.
	ChannelEdge Channel = "edge"
)

// Channels lists the channels, for help text and validation.
var Channels = []Channel{ChannelEdge, ChannelStable}

// ErrNoRelease reports a repository with no tag on the requested channel.
var ErrNoRelease = errors.New("no tag on the channel")

var (
	// edgeTag is the build tag patchy.yaml templates as
	// "${VERSION}-edge.${PATCHY_TIMESTAMP}.g${GIT_COMMIT:0:7}", exactly the
	// edge regexp terraform-google-gke-flux's modules/application hands its
	// seed (channel_build_regexps.edge), with the parts captured.
	edgeTag = regexp.MustCompile(`^([0-9]+)[.]([0-9]+)[.]([0-9]+)-edge[.]([0-9]{14})[.]g([0-9a-f]{7,40})$`)
	// stableTag is the tag patchy-publish promotes a release to, "v${VERSION}".
	stableTag = regexp.MustCompile(`^v([0-9]+)[.]([0-9]+)[.]([0-9]+)$`)
)

// ParseChannel parses a channel name.
func ParseChannel(s string) (Channel, error) {
	c := Channel(s)
	if !slices.Contains(Channels, c) {
		return "", fmt.Errorf("unknown channel %q: want edge or stable", s)
	}
	return c, nil
}

// tagKey is a parsed channel tag, comparable in release order.
type tagKey struct {
	version [3]uint64
	stamp   uint64 // edge only: yyyymmddhhmmss as a number
	commit  string // edge only; a tie-break that keeps the order total
}

// parse returns the tag's key when it is on the channel.
func (c Channel) parse(tag string) (tagKey, bool) {
	var re *regexp.Regexp
	switch c {
	case ChannelEdge:
		re = edgeTag
	case ChannelStable:
		re = stableTag
	default:
		return tagKey{}, false
	}
	m := re.FindStringSubmatch(tag)
	if m == nil {
		return tagKey{}, false
	}
	var k tagKey
	for i := range 3 {
		n, err := strconv.ParseUint(m[1+i], 10, 64)
		if err != nil {
			return tagKey{}, false
		}
		k.version[i] = n
	}
	if c == ChannelEdge {
		n, err := strconv.ParseUint(m[4], 10, 64)
		if err != nil {
			return tagKey{}, false
		}
		k.stamp, k.commit = n, m[5]
	}
	return k, true
}

// compare orders keys oldest first.
func (k tagKey) compare(o tagKey) int {
	for i := range k.version {
		if c := cmp.Compare(k.version[i], o.version[i]); c != 0 {
			return c
		}
	}
	return cmp.Or(cmp.Compare(k.stamp, o.stamp), strings.Compare(k.commit, o.commit))
}

// Matches reports whether tag is on the channel.
func (c Channel) Matches(tag string) bool {
	_, ok := c.parse(tag)
	return ok
}

// Newest returns the newest of tags on the channel, ignoring every other
// tag (sha-<commit>, the other channel's, anything hand-pushed). Edge
// orders by version, then timestamp: 1.4.0-edge.* is newer than every
// 1.3.x-edge.*, whatever their timestamps. It returns [ErrNoRelease] when no
// tag is on the channel.
func (c Channel) Newest(tags []string) (string, error) {
	var (
		best    string
		bestKey tagKey
	)
	for _, t := range tags {
		k, ok := c.parse(t)
		if ok && (best == "" || k.compare(bestKey) > 0) {
			best, bestKey = t, k
		}
	}
	if best == "" {
		return "", fmt.Errorf("%w %s", ErrNoRelease, c)
	}
	return best, nil
}

// TagVersion is the template version a tag names: X.Y.Z for a stable vX.Y.Z,
// and the whole tag for an edge build, which is a semver pre-release of the
// version it leads up to. Any other tag is returned as it is.
func TagVersion(tag string) string {
	if stableTag.MatchString(tag) {
		return strings.TrimPrefix(tag, "v")
	}
	return tag
}
