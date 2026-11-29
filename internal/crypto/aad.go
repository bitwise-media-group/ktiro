// Copyright 2026 Bitwise Media Group Ltd.
// SPDX-License-Identifier: MIT

package crypto

import (
	"errors"
	"fmt"
	"strings"
)

// ErrInvalidAAD reports associated data with an empty field.
var ErrInvalidAAD = errors.New("crypto: invalid associated data")

// AAD is the associated data that binds a column ciphertext to where it
// lives: a ciphertext copied to another tenant, subject, table, column or row
// fails to decrypt. Every field is required.
type AAD struct {
	// TenantID is the tenant the row belongs to.
	TenantID string
	// SubjectID is the subject whose DEK encrypts the value.
	SubjectID string
	// Table is the table the value is stored in.
	Table string
	// Column is the column the value is stored in.
	Column string
	// PK is the row's primary key, rendered as text. A composite key is the
	// caller's to render in one fixed way.
	PK string
}

// Validate reports ErrInvalidAAD when any field is empty.
func (a AAD) Validate() error {
	for _, f := range []struct{ name, value string }{
		{"tenant id", a.TenantID}, {"subject id", a.SubjectID},
		{"table", a.Table}, {"column", a.Column}, {"pk", a.PK},
	} {
		if f.value == "" {
			return fmt.Errorf("%w: %s is empty", ErrInvalidAAD, f.name)
		}
	}
	return nil
}

// Bytes is the canonical encoding,
//
//	tenant_id|subject_id|table|column|pk
//
// with each field escaped first: a backslash becomes `\\` and a pipe `\|`.
// Every unescaped pipe is then a separator, so the encoding is injective:
// no two different AADs encode alike, however their fields are split. A
// field holding neither character is written verbatim, so the bytes read as
// the plain form the design records.
func (a AAD) Bytes() []byte {
	return []byte(joinEscaped(a.TenantID, a.SubjectID, a.Table, a.Column, a.PK))
}

// String is the canonical encoding, as text.
func (a AAD) String() string { return string(a.Bytes()) }

// wrapAD is the associated data a subject's DEK keyset is wrapped under, in
// the same escaped encoding: ktiro.dek.v1|tenant_id|subject_id. It has three
// fields to a column AAD's five, so the two can never coincide, and the KEK
// and DEKs are different keys in any case.
func wrapAD(tenantID, subjectID string) []byte {
	return []byte(joinEscaped("ktiro.dek.v1", tenantID, subjectID))
}

var fieldEscaper = strings.NewReplacer(`\`, `\\`, `|`, `\|`)

func joinEscaped(fields ...string) string {
	var b strings.Builder
	for i, f := range fields {
		if i > 0 {
			b.WriteByte('|')
		}
		_, _ = fieldEscaper.WriteString(&b, f)
	}
	return b.String()
}
