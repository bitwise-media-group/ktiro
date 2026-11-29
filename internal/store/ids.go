// Copyright 2026 Bitwise Media Group Ltd.
// SPDX-License-Identifier: MIT

package store

import (
	"regexp"

	"github.com/oklog/ulid/v2"
)

// SubjectIDPrefix starts every subject id.
const SubjectIDPrefix = "sub_"

// subjectIDPattern mirrors the CHECK constraint on subjects.id.
var subjectIDPattern = regexp.MustCompile(`^sub_[0-9A-HJKMNP-TV-Z]{26}$`)

// NewSubjectID returns a fresh opaque subject id: sub_ followed by a ULID. Git records refer to people only by this
// id. It is safe for concurrent use, and ids made by one process sort in the order they were made.
func NewSubjectID() string {
	return SubjectIDPrefix + ulid.Make().String()
}

// ValidSubjectID reports whether id has the form NewSubjectID produces.
func ValidSubjectID(id string) bool {
	return subjectIDPattern.MatchString(id)
}
