package domain_test

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/shodo/gac/internal/authz/domain"
)

// TestParseAttributeValue_KindsAreInferredFromTheJSON verifies each JSON shape maps to the
// matching attribute kind so clients never state the kind explicitly.
func TestParseAttributeValue_KindsAreInferredFromTheJSON(t *testing.T) {
	// Setup
	cases := []struct {
		name string
		text string
		want domain.AttributeKind
	}{
		{"string", `"acme"`, domain.KindString},
		{"positive long", `42`, domain.KindLong},
		{"negative long", `-7`, domain.KindLong},
		{"boolean true", `true`, domain.KindBoolean},
		{"boolean false", `false`, domain.KindBoolean},
		{"set", `["a","b"]`, domain.KindSet},
		{"record", `{"country":"IT"}`, domain.KindRecord},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// Setup
			data := []byte(tc.text)

			// SUT
			value, err := domain.ParseAttributeValue(data)

			// Assert
			if err != nil {
				t.Fatalf("ParseAttributeValue(%s): %v", tc.text, err)
			}
			if value.Kind() != tc.want {
				t.Errorf("Kind() = %v, want %v", value.Kind(), tc.want)
			}
		})
	}
}

// TestParseAttributeValue_QuotedNumberStaysAString verifies only JSON syntax determines the kind,
// so a number inside quotes is not converted to a long.
func TestParseAttributeValue_QuotedNumberStaysAString(t *testing.T) {
	// Setup
	data := []byte(`"42"`)

	// SUT
	value, err := domain.ParseAttributeValue(data)

	// Assert
	if err != nil {
		t.Fatalf("ParseAttributeValue: %v", err)
	}
	if value.Kind() != domain.KindString {
		t.Fatalf("Kind() = %v, want string", value.Kind())
	}
	if text, ok := value.Text(); !ok || text != "42" {
		t.Errorf("Text() = %q, %v; want \"42\", true", text, ok)
	}
}

// TestParseAttributeValue_NullAndNonIntegerNumbersAreRejected verifies null and numbers that are not
// integer literals fail with "invalid attribute value" rather than being guessed or rounded.
func TestParseAttributeValue_NullAndNonIntegerNumbersAreRejected(t *testing.T) {
	// Setup
	texts := []string{"null", "3.0", "3e0", "1.5", "-0.0"}
	for _, text := range texts {
		t.Run(text, func(t *testing.T) {
			// Setup
			data := []byte(text)

			// SUT
			_, err := domain.ParseAttributeValue(data)

			// Assert
			if !errors.Is(err, domain.ErrInvalidAttributeValue) {
				t.Fatalf("ParseAttributeValue(%s) error = %v, want ErrInvalidAttributeValue", text, err)
			}
		})
	}
}

// TestParseAttributeValue_DuplicateFieldNameIsRejected verifies duplicate JSON object keys are
// refused at any nesting level, because encoding/json alone would keep the last silently.
func TestParseAttributeValue_DuplicateFieldNameIsRejected(t *testing.T) {
	// Setup
	texts := []string{`{"a":1,"a":2}`, `{"geo":{"a":1,"a":2}}`}
	for _, text := range texts {
		t.Run(text, func(t *testing.T) {
			// Setup
			data := []byte(text)

			// SUT
			_, err := domain.ParseAttributeValue(data)

			// Assert
			if !errors.Is(err, domain.ErrInvalidAttributeValue) {
				t.Fatalf("ParseAttributeValue(%s) error = %v, want ErrInvalidAttributeValue", text, err)
			}
		})
	}
}

func nestedRecordJSON(levels int) string {
	return strings.Repeat(`{"a":`, levels) + `"leaf"` + strings.Repeat(`}`, levels)
}

// TestParseAttributeValue_JSONRecordNestedTooDeepIsRejected verifies a JSON record of 32 levels is
// parsed while 33 and 100000 levels fail with the depth rule instead of a malformed-JSON error, so
// the work stays bounded and the failure names the rule.
func TestParseAttributeValue_JSONRecordNestedTooDeepIsRejected(t *testing.T) {
	cases := []struct {
		name    string
		levels  int
		wantErr bool
	}{
		{"32 levels accepted", 32, false},
		{"33 levels rejected", 33, true},
		{"100000 levels rejected", 100000, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// Setup
			data := []byte(nestedRecordJSON(tc.levels))

			// SUT
			value, err := domain.ParseAttributeValue(data)

			// Assert
			if !tc.wantErr {
				if err != nil {
					t.Fatalf("ParseAttributeValue(%d levels): %v", tc.levels, err)
				}
				if value.Kind() != domain.KindRecord {
					t.Errorf("Kind() = %v, want record", value.Kind())
				}
				return
			}
			if !errors.Is(err, domain.ErrInvalidAttributeValue) {
				t.Fatalf("ParseAttributeValue error = %v, want ErrInvalidAttributeValue", err)
			}
			if !strings.Contains(err.Error(), "record: must be nested at most 32 levels") {
				t.Errorf("ParseAttributeValue error = %v, want the depth rule", err)
			}
			if strings.Contains(err.Error(), "malformed JSON") {
				t.Errorf("ParseAttributeValue error = %v, must not be a malformed-JSON error", err)
			}
		})
	}
}

// TestParseAttributeValue_MalformedJSONIsRejected verifies incomplete JSON, empty text and trailing
// data fail with "invalid attribute value".
func TestParseAttributeValue_MalformedJSONIsRejected(t *testing.T) {
	// Setup
	texts := []string{"{", "", "1 2"}
	for _, text := range texts {
		t.Run(text, func(t *testing.T) {
			// Setup
			data := []byte(text)

			// SUT
			_, err := domain.ParseAttributeValue(data)

			// Assert
			if !errors.Is(err, domain.ErrInvalidAttributeValue) {
				t.Fatalf("ParseAttributeValue(%q) error = %v, want ErrInvalidAttributeValue", text, err)
			}
		})
	}
}

// TestParseAttributeValue_UnpairedSurrogateEscapeIsRejected verifies lone UTF-16 surrogate escapes
// are refused instead of being replaced with U+FFFD, while valid pairs and U+FFFD are accepted.
func TestParseAttributeValue_UnpairedSurrogateEscapeIsRejected(t *testing.T) {
	cases := []struct {
		name    string
		text    string
		wantErr bool
		want    string
	}{
		{"lone high surrogate", `"\ud800"`, true, ""},
		{"lone low surrogate", `"\udc00"`, true, ""},
		{"high surrogate followed by text", `"\ud800x"`, true, ""},
		{"surrogate pair", `"\ud83d\ude00"`, false, "😀"},
		{"replacement character escape", `"\ufffd"`, false, "\ufffd"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// Setup
			data := []byte(tc.text)

			// SUT
			value, err := domain.ParseAttributeValue(data)

			// Assert
			if tc.wantErr {
				if !errors.Is(err, domain.ErrInvalidAttributeValue) {
					t.Fatalf("ParseAttributeValue(%s) error = %v, want ErrInvalidAttributeValue", tc.text, err)
				}
				return
			}
			if err != nil {
				t.Fatalf("ParseAttributeValue(%s): %v", tc.text, err)
			}
			if value.Kind() != domain.KindString {
				t.Fatalf("Kind() = %v, want string", value.Kind())
			}
			if text, ok := value.Text(); !ok || text != tc.want {
				t.Errorf("Text() = %q, %v; want %q, true", text, ok, tc.want)
			}
		})
	}
}

// TestParseAttributeValue_InvalidRecordFieldNameIsInvalidValue verifies a record field name that
// breaks the attribute name rules fails as an invalid attribute value, not as an invalid name.
func TestParseAttributeValue_InvalidRecordFieldNameIsInvalidValue(t *testing.T) {
	// Setup
	data := []byte(`{"cost-center":"x"}`)

	// SUT
	_, err := domain.ParseAttributeValue(data)

	// Assert
	if !errors.Is(err, domain.ErrInvalidAttributeValue) {
		t.Fatalf("ParseAttributeValue error = %v, want ErrInvalidAttributeValue", err)
	}
	if errors.Is(err, domain.ErrInvalidAttributeName) {
		t.Errorf("ParseAttributeValue error = %v, must not match ErrInvalidAttributeName", err)
	}
}

// TestParseAttributeValue_SetElementsMustBeScalarsAreRejectedAtOnce verifies a set element that
// starts with `[` or `{` is rejected by the set parser before recursing, so the failure names the
// set-element rule instead of a nested malformed-JSON or duplicate-field error and deeply nested
// arrays cannot exhaust the stack.
func TestParseAttributeValue_SetElementsMustBeScalarsAreRejectedAtOnce(t *testing.T) {
	// Setup
	cases := []struct {
		name string
		text string
	}{
		{"deeply nested set", strings.Repeat("[", 100000)},
		{"nested record", `[{"a":1,"a":2}]`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// Setup
			data := []byte(tc.text)

			// SUT
			_, err := domain.ParseAttributeValue(data)

			// Assert
			if !errors.Is(err, domain.ErrInvalidAttributeValue) {
				t.Fatalf("ParseAttributeValue error = %v, want ErrInvalidAttributeValue", err)
			}
			if !strings.Contains(err.Error(), "set elements must be scalars") {
				t.Errorf("ParseAttributeValue error = %v, want set-element rejection", err)
			}
		})
	}
}

// TestParseAttributeValue_CanonicalForm verifies a parsed value is written as compact JSON with
// sorted set elements and sorted record fields.
func TestParseAttributeValue_CanonicalForm(t *testing.T) {
	// Setup
	value, err := domain.ParseAttributeValue([]byte(`{ "b" : ["y","x"], "a" : 1 }`))
	if err != nil {
		t.Fatalf("ParseAttributeValue: %v", err)
	}

	// SUT
	data, err := json.Marshal(value)

	// Assert
	if err != nil {
		t.Fatalf("MarshalJSON: %v", err)
	}
	if got, want := string(data), `{"a":1,"b":["x","y"]}`; got != want {
		t.Errorf("JSON = %s, want %s", got, want)
	}
}

// TestParseAttributeValue_RoundTrip verifies the canonical JSON form of a valid value of each kind
// parses back to an equal value.
func TestParseAttributeValue_RoundTrip(t *testing.T) {
	// Setup
	nested := mustRecordValue(t, map[domain.AttributeName]domain.AttributeValue{
		mustAttributeName(t, "country"): mustStringValue(t, "IT"),
	})
	cases := []struct {
		name  string
		value domain.AttributeValue
	}{
		{"string", mustStringValue(t, "R&D")},
		{"long", mustLongValue(t, -42)},
		{"boolean true", domain.NewBooleanValue(true)},
		{"boolean false", domain.NewBooleanValue(false)},
		{"set", mustSetValue(t, mustStringValue(t, "a"), mustStringValue(t, "b"))},
		{"record", nested},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// Setup
			original := tc.value
			data, err := json.Marshal(original)
			if err != nil {
				t.Fatalf("MarshalJSON: %v", err)
			}

			// SUT
			parsed, err := domain.ParseAttributeValue(data)

			// Assert
			if err != nil {
				t.Fatalf("ParseAttributeValue(%s): %v", data, err)
			}
			if !parsed.Equal(original) {
				t.Errorf("parsed value = %s, want equal to original", data)
			}
		})
	}
}

// TestParseAttributeValue_InvalidUTF8IsRejected verifies raw bytes that are not valid UTF-8 fail
// instead of being silently replaced with U+FFFD by encoding/json.
func TestParseAttributeValue_InvalidUTF8IsRejected(t *testing.T) {
	// Setup
	raw := []byte{'"', 0xff, '"'}

	// SUT
	_, err := domain.ParseAttributeValue(raw)

	// Assert
	if !errors.Is(err, domain.ErrInvalidAttributeValue) {
		t.Fatalf("ParseAttributeValue with invalid UTF-8 error = %v, want ErrInvalidAttributeValue", err)
	}
}

// TestParseAttributeValue_LongBeyondSafeRangeIsRejected verifies a long just past 2^53-1 is refused
// because JSON clients such as JavaScript cannot represent it exactly.
func TestParseAttributeValue_LongBeyondSafeRangeIsRejected(t *testing.T) {
	// Setup
	data := []byte(`9007199254740992`)

	// SUT
	_, err := domain.ParseAttributeValue(data)

	// Assert
	if !errors.Is(err, domain.ErrInvalidAttributeValue) {
		t.Fatalf("ParseAttributeValue(%s) error = %v, want ErrInvalidAttributeValue", data, err)
	}
}
