// Copyright 2026 Bitwise Media Group Ltd.
// SPDX-License-Identifier: MIT

package crypto

import (
	"errors"
	"testing"
)

func TestAADBytes(t *testing.T) {
	for name, tt := range map[string]struct {
		aad  AAD
		want string
	}{
		"plain": {
			AAD{TenantID: "t1", SubjectID: "s1", Table: "people", Column: "email", PK: "42"},
			"t1|s1|people|email|42",
		},
		"pipe escaped": {
			AAD{TenantID: "t|1", SubjectID: "s1", Table: "people", Column: "email", PK: "a|b"},
			`t\|1|s1|people|email|a\|b`,
		},
		"backslash escaped": {
			AAD{TenantID: `t\`, SubjectID: "s1", Table: "people", Column: "email", PK: `\|`},
			`t\\|s1|people|email|\\\|`,
		},
	} {
		if got := tt.aad.String(); got != tt.want {
			t.Errorf("%s: AAD = %q, want %q", name, got, tt.want)
		}
	}
}

func TestAADInjective(t *testing.T) {
	// Each pair would encode alike under a naive "|" join.
	for name, pair := range map[string][2]AAD{
		"pipe moves between fields": {
			{TenantID: "t", SubjectID: "s", Table: "a|b", Column: "c", PK: "1"},
			{TenantID: "t", SubjectID: "s", Table: "a", Column: "b|c", PK: "1"},
		},
		"pipe in tenant versus subject": {
			{TenantID: "t|s", SubjectID: "x", Table: "a", Column: "c", PK: "1"},
			{TenantID: "t", SubjectID: "s|x", Table: "a", Column: "c", PK: "1"},
		},
		"escape-like text": {
			{TenantID: `t\`, SubjectID: "s", Table: "a", Column: "c", PK: "1"},
			{TenantID: `t\|s`, SubjectID: "", Table: "a", Column: "c", PK: "1"},
		},
		"trailing backslash": {
			{TenantID: "t", SubjectID: "s", Table: "a", Column: `c\`, PK: "1"},
			{TenantID: "t", SubjectID: "s", Table: "a", Column: "c", PK: `\1`},
		},
	} {
		if a, b := pair[0].String(), pair[1].String(); a == b {
			t.Errorf("%s: %+v and %+v both encode as %q", name, pair[0], pair[1], a)
		}
	}
}

func TestAADValidate(t *testing.T) {
	full := AAD{TenantID: "t", SubjectID: "s", Table: "a", Column: "c", PK: "1"}
	if err := full.Validate(); err != nil {
		t.Fatalf("Validate(full) = %v", err)
	}
	for _, blank := range []func(*AAD){
		func(a *AAD) { a.TenantID = "" }, func(a *AAD) { a.SubjectID = "" },
		func(a *AAD) { a.Table = "" }, func(a *AAD) { a.Column = "" }, func(a *AAD) { a.PK = "" },
	} {
		a := full
		blank(&a)
		if err := a.Validate(); !errors.Is(err, ErrInvalidAAD) {
			t.Errorf("Validate(%+v) = %v, want ErrInvalidAAD", a, err)
		}
	}
}

func TestWrapADIsNotAColumnAAD(t *testing.T) {
	col := AAD{TenantID: "ktiro.dek.v1", SubjectID: "t", Table: "s", Column: "x", PK: "y"}
	if string(wrapAD("t", "s")) == col.String() {
		t.Fatal("wrap AD collides with a column AAD")
	}
	if got, want := string(wrapAD("t|1", "s")), `ktiro.dek.v1|t\|1|s`; got != want {
		t.Errorf("wrapAD = %q, want %q", got, want)
	}
}
