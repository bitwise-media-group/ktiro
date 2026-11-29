// Copyright 2026 Bitwise Media Group Ltd.
// SPDX-License-Identifier: MIT

package records

import (
	"errors"
	"fmt"
	"io/fs"
	"math/big"
	"regexp"
	"strings"
)

// MaxSlugLen is the longest slug the intent schema allows.
const MaxSlugLen = 60

// idPrefix is the id at the front of an intent directory's name. Any run
// of digits counts, so a legacy three-digit id still moves the sequence on.
var idPrefix = regexp.MustCompile(`^([0-9]+)-`)

// NextID returns the id `ktiro new intent` allocates in the intents
// repository at fsys's root: the highest id among the intents/ directory
// names plus one, zero-padded to four digits. Gaps are never filled, since
// an id is never reused. With no intents/ directory it returns "0001".
func NextID(fsys fs.FS) (string, error) {
	entries, err := fs.ReadDir(fsys, IntentsDir)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return "", err
	}
	highest := new(big.Int)
	for _, e := range entries {
		m := idPrefix.FindStringSubmatch(e.Name())
		if !e.IsDir() || m == nil {
			continue
		}
		n, _ := new(big.Int).SetString(m[1], 10)
		if n.Cmp(highest) > 0 {
			highest = n
		}
	}
	next := highest.Add(highest, big.NewInt(1)).String()
	if len(next) < 4 {
		next = strings.Repeat("0", 4-len(next)) + next
	}
	return next, nil
}

// Slugify derives a kebab-case slug from a title: its runs of lowercase
// ASCII letters and digits joined by single hyphens, every other character
// separating words. A slug longer than [MaxSlugLen] is cut after the last
// whole word that fits, or at MaxSlugLen when even the first word does not.
// It returns "" when the title has no ASCII letters or digits.
func Slugify(title string) string {
	// Apostrophes join rather than split, so "patchy's" becomes "patchys", not "patchy-s".
	title = strings.NewReplacer("'", "", "\u2019", "").Replace(title)
	words := strings.FieldsFunc(strings.ToLower(title), func(r rune) bool {
		return (r < 'a' || r > 'z') && (r < '0' || r > '9')
	})
	var b strings.Builder
	for _, w := range words {
		n := len(w)
		if b.Len() > 0 {
			n++
		}
		if b.Len()+n > MaxSlugLen {
			if b.Len() == 0 {
				return w[:MaxSlugLen]
			}
			break
		}
		if b.Len() > 0 {
			b.WriteByte('-')
		}
		b.WriteString(w)
	}
	return b.String()
}

// NewIntent is what `ktiro new intent` needs to scaffold an intent.
type NewIntent struct {
	// ID is the intent's id, from [NextID].
	ID string
	// Slug is the kebab-case name; empty derives it from Title.
	Slug string
	// Title is the imperative one-line title.
	Title string
	// Product is one of the Tenant's spec.products.
	Product string
	// Author is the requester's subject id.
	Author string
	// Repositories are owner/name, optional until definition.
	Repositories []string
}

// Scaffold builds the new intent and its canonical intent.md: the required
// frontmatter, any repositories, and a body of the H1 and an empty
// ## Request for a person to fill in. The file is validated as Parse would;
// an empty Request passes lint with a warning.
func Scaffold(n NewIntent) (*Intent, []byte, error) {
	slug := n.Slug
	if slug == "" {
		if slug = Slugify(n.Title); slug == "" {
			return nil, nil, fmt.Errorf("cannot derive a slug from the title %q: give one", n.Title)
		}
	}
	in := &Intent{
		APIVersion:   APIVersion,
		Kind:         KindIntent,
		ID:           n.ID,
		Slug:         slug,
		Title:        n.Title,
		Product:      n.Product,
		Author:       n.Author,
		Repositories: n.Repositories,
		Body:         []byte("\n# " + n.Title + "\n\n## Request\n"),
	}
	data, err := Render(in)
	if err != nil {
		return nil, nil, err
	}
	path := IntentsDir + "/" + n.ID + "-" + slug + "/" + IntentFile
	parsed, err := ParseIntent(path, data)
	if err != nil {
		return nil, nil, err
	}
	return parsed, data, nil
}
