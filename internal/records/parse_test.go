// Copyright 2026 Bitwise Media Group Ltd.
// SPDX-License-Identifier: MIT

package records

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	schemas "github.com/bitwise-media-group/ktiro/schemas/records"
)

func TestSplit(t *testing.T) {
	tests := []struct {
		name      string
		in        string
		front     string
		body      string
		bodyLine  int
		wantError string
	}{
		{"frontmatter and body", "---\na: 1\n---\n\n# T\n", "a: 1\n", "\n# T\n", 4, ""},
		{"empty frontmatter", "---\n---\nbody", "", "body", 3, ""},
		{"closing fence at EOF", "---\na: 1\n---", "a: 1\n", "", 4, ""},
		{"dashes inside a value are not a fence", "---\na: ---x\n---\n", "a: ---x\n", "", 4, ""},
		{"no opening fence", "# T\n", "", "", 0, "must start with a --- line"},
		{"fence not at byte 0", "\n---\na: 1\n---\n", "", "", 0, "must start with a --- line"},
		{"CRLF fence is not a fence", "---\r\na: 1\r\n---\r\n", "", "", 0, "must start with a --- line"},
		{"unclosed", "---\na: 1\n", "", "", 0, "never closed"},
		{"empty", "", "", "", 0, "must start with a --- line"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			front, body, line, err := Split([]byte(tt.in))
			if tt.wantError != "" {
				var se *SplitError
				if !errors.As(err, &se) || !strings.Contains(se.Error(), tt.wantError) {
					t.Fatalf("Split() error = %v, want a SplitError containing %q", err, tt.wantError)
				}
				return
			}
			if err != nil {
				t.Fatalf("Split() error = %v", err)
			}
			if string(front) != tt.front || string(body) != tt.body || line != tt.bodyLine {
				t.Errorf("Split() = %q, %q, %d; want %q, %q, %d", front, body, line, tt.front, tt.body, tt.bodyLine)
			}
		})
	}
}

func TestInvisible(t *testing.T) {
	tests := []struct {
		r    rune
		want bool
	}{
		{'a', false}, {' ', false}, {'\t', false}, {'\n', false}, {'é', false}, {'—', false}, {0x00A0, false},
		{'\r', true}, {0x00, true}, {0x7F, true}, {0x00AD, true}, {0x200B, true}, {0x200C, true}, {0x200D, true},
		{0x200E, true}, {0x200F, true}, {0x202A, true}, {0x202E, true}, {0x2060, true}, {0x2066, true},
		{0x2069, true}, {0xFEFF, true}, {0xFE0F, true}, {0xE0041, true}, {0xE0100, true}, {0x2028, true},
		{0x2029, true}, {0x3164, true}, {0x115F, true}, {0x180E, true},
	}
	for _, tt := range tests {
		if got := invisible(tt.r); got != tt.want {
			t.Errorf("invisible(U+%04X) = %v, want %v", tt.r, got, tt.want)
		}
	}
}

func TestStripCodeSpans(t *testing.T) {
	tests := []struct{ in, want string }{
		{"plain", "plain"},
		{"a `<!-- x -->` b", "a  b"},
		{"a ``x ` y`` b", "a  b"},
		{"unmatched ` <!--", "unmatched ` <!--"},
		{"`one` and `two`", " and "},
	}
	for _, tt := range tests {
		if got := stripCodeSpans(tt.in); got != tt.want {
			t.Errorf("stripCodeSpans(%q) = %q, want %q", tt.in, got, tt.want)
		}
	}
}

// validRecords returns the valid fixture's records by path.
func validRecords(t *testing.T) map[string][]byte {
	t.Helper()
	out := map[string][]byte{}
	for name, f := range archiveFS(t, readArchive(t, filepath.Join("testdata", "lint", "valid.txtar"))) {
		out[name] = f.Data
	}
	return out
}

func TestParseDispatch(t *testing.T) {
	recs := validRecords(t)
	tests := []struct {
		path string
		kind string
	}{
		{"intents/0001-export-invoices/intent.md", KindIntent},
		{"intents/0001-export-invoices/plan.md", KindPlan},
		{"intents/0001-export-invoices/hil/002-interruption.md", KindInterruption},
		{"intents/0001-export-invoices/hil/001-gate.md", KindGate},
	}
	for _, tt := range tests {
		t.Run(tt.kind, func(t *testing.T) {
			rec, err := Parse(tt.path, recs[tt.path])
			if err != nil {
				t.Fatalf("Parse() error = %v", err)
			}
			if rec.RecordKind() != tt.kind {
				t.Errorf("RecordKind() = %s, want %s", rec.RecordKind(), tt.kind)
			}
		})
	}
}

func TestParseTyped(t *testing.T) {
	recs := validRecords(t)
	const dir = "intents/0001-export-invoices/"
	tests := []struct {
		name  string
		parse func() (string, error)
		want  string
	}{
		{"intent", func() (string, error) {
			in, err := ParseIntent("f.md", recs[dir+"intent.md"])
			if err != nil {
				return "", err
			}
			return fmt.Sprintln(in.ID, in.Value.Amount, in.Sizing.Turns, in.OutcomeIDs()), nil
		}, "0001 42000 140 [O1 O2]"},
		{"plan", func() (string, error) {
			p, err := ParsePlan("f.md", recs[dir+"plan.md"])
			if err != nil {
				return "", err
			}
			return fmt.Sprintln(p.Author.Agent, len(p.Slices), p.Slices[1].DependsOn, p.Assessment.PSuccess), nil
		}, "planner 2 [S1] 0.86"},
		{"interruption", func() (string, error) {
			q, err := ParseInterruption("f.md", recs[dir+"hil/002-interruption.md"])
			if err != nil {
				return "", err
			}
			return fmt.Sprintln(q.MultiSelectOn(), q.OtherAllowed(), *q.Confidence, q.Answer.Choices), nil
		}, "false false 0.4 [Store only]"},
		{"gate", func() (string, error) {
			g, err := ParseGate("f.md", recs[dir+"hil/003-gate.md"])
			if err != nil {
				return "", err
			}
			return fmt.Sprintln(g.Passed(), g.Decision.Evidence["impact"], GateTitle(g.Gate)), nil
		}, "true minimal Plan approved"},
		{"intent parser refuses a plan", func() (string, error) {
			_, err := ParseIntent("f.md", recs[dir+"plan.md"])
			return "", err
		}, "error"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := tt.parse()
			got = strings.TrimSuffix(got, "\n")
			if err != nil {
				got = "error"
			}
			if got != tt.want {
				t.Errorf("got %q (%v), want %q", got, err, tt.want)
			}
		})
	}
}

func TestParseErrors(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want string
	}{
		{"unknown kind", "---\nkind: Manifest\n---\n", "f.md:2: error: kind: unknown record kind \"Manifest\""},
		{"no kind", "---\na: 1\n---\n", "f.md:1: error: kind: unknown record kind \"\""},
		{"not a mapping", "---\n[1, 2]\n---\n", "f.md:1: error: kind: unknown record kind"},
		{"NaN", "---\nkind: Intent\nx: .nan\n---\n", "f.md:2: error: frontmatter: NaN is not a JSON number"},
		{"invalid UTF-8", "---\nkind: Intent\ntitle: \xff\n---\n", "f.md:3: error: the line is not valid UTF-8"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec, err := Parse("f.md", []byte(tt.in))
			if rec != nil || err == nil {
				t.Fatalf("Parse() = %v, %v; want an error", rec, err)
			}
			var ds Diagnostics
			if !errors.As(err, &ds) || !ds.HasErrors() {
				t.Fatalf("error %T is not Diagnostics with errors", err)
			}
			if !strings.Contains(err.Error(), tt.want) {
				t.Errorf("error = %q, want it to contain %q", err, tt.want)
			}
		})
	}
}

func TestCheckKeepsWarnings(t *testing.T) {
	in := "---\napiVersion: ktiro.bitwisemedia.uk/v1alpha1\nkind: Intent\nid: \"0001\"\nslug: a\ntitle: A\n" +
		"product: ktiro\nauthor: sub_01JDX3K9Q4T8V2M6N0P5R7S1WZ\n---\n\n# A\n\n## Request\n"
	rec, ds := Check("intent.md", []byte(in))
	if rec == nil || ds.HasErrors() || len(ds.Warnings()) != 1 {
		t.Fatalf("Check() = %v, %v; want the record and one warning", rec, ds)
	}
	if _, err := Parse("intent.md", []byte(in)); err != nil {
		t.Errorf("Parse() error = %v; warnings must not fail it", err)
	}
}

func TestDiagnosticsOutput(t *testing.T) {
	ds := Diagnostics{
		{Path: "b.md", Line: 2, Severity: SeverityWarning, Message: "w"},
		{Path: "a.md", Line: 10, Severity: SeverityError, Message: "e2"},
		{Path: "a.md", Line: 9, Severity: SeverityError, Message: "e1"},
		{Path: "a", Severity: SeverityError, Message: "dir"},
		{Path: "a.md", Line: 9, Severity: SeverityError, Message: "e1"},
	}
	ds.Sort()
	var text bytes.Buffer
	if err := ds.WriteText(&text); err != nil {
		t.Fatal(err)
	}
	const want = "a: error: dir\na.md:9: error: e1\na.md:10: error: e2\nb.md:2: warning: w\n"
	if text.String() != want {
		t.Errorf("WriteText() = %q, want %q", text.String(), want)
	}
	var js bytes.Buffer
	if err := ds.WriteJSON(&js); err != nil {
		t.Fatal(err)
	}
	var r Report
	if err := json.Unmarshal(js.Bytes(), &r); err != nil {
		t.Fatal(err)
	}
	if r.Errors != 3 || r.Warnings != 1 || len(r.Diagnostics) != 4 ||
		!strings.Contains(js.String(), `"severity": "warning"`) {
		t.Errorf("WriteJSON() = %s", js.String())
	}
}

func TestDigest(t *testing.T) {
	const want = "sha256:e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855"
	if got := Digest(nil); got != want {
		t.Errorf("Digest(nil) = %s, want %s", got, want)
	}
}

// TestEmbeddedSchemaIDs checks that the URLs schemas/records exports are the
// embedded files' $id values, so references between them resolve.
func TestEmbeddedSchemaIDs(t *testing.T) {
	for url, raw := range rawSchemas {
		var doc struct {
			ID string `json:"$id"`
		}
		if err := json.Unmarshal(raw, &doc); err != nil {
			t.Fatal(err)
		}
		if doc.ID != url {
			t.Errorf("$id = %s, want %s", doc.ID, url)
		}
	}
	if len(rawSchemas) != 8 || rawSchemas[schemas.EvidenceURL] == nil {
		t.Errorf("rawSchemas = %d schemas, want all eight record kinds", len(rawSchemas))
	}
	if _, err := recordSchemas(); err != nil {
		t.Fatal(err)
	}
}

// FuzzParse feeds arbitrary bytes to Split and Check, which must never
// panic. Whenever a record parses, its Render must parse to the same record
// and render again to the same bytes.
func FuzzParse(f *testing.F) {
	for _, file := range []string{
		"lint/valid.txtar", "lint/schema.txtar", "lint/body.txtar", "lint/runs.txtar", "lint/policy.txtar",
		"lint/deployments.txtar", "render/input.txtar",
	} {
		for _, a := range readArchive(f, filepath.Join("testdata", file)) {
			f.Add([]byte(a.data))
		}
	}
	f.Add([]byte("---\n---\n"))
	f.Add([]byte("---\nkind: Intent\n"))
	f.Fuzz(func(t *testing.T, data []byte) {
		_, _, _, _ = Split(data)
		rec, err := Parse("f.md", data)
		if err != nil {
			return
		}
		once, err := Render(rec)
		if err != nil {
			t.Fatalf("Render() error = %v", err)
		}
		rec2, err := Parse("f.md", once)
		if err != nil {
			t.Fatalf("Parse(Render()) error = %v\n%s", err, once)
		}
		if !sameRecord(rec, rec2) {
			t.Fatalf("Parse(Render(r)) differs from r:\n%s", once)
		}
		twice, err := Render(rec2)
		if err != nil || !bytes.Equal(once, twice) {
			t.Fatalf("Render is not stable (%v):\n%s\n---\n%s", err, once, twice)
		}
	})
}
