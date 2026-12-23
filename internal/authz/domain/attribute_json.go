package domain

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"regexp"
	"sort"
	"strconv"
	"unicode/utf8"
)

const (
	jsonTrue        = "true"
	jsonFalse       = "false"
	jsonFieldColon  = ':'
	jsonComma       = ','
	jsonSetOpen     = '['
	jsonSetClose    = ']'
	jsonRecordOpen  = '{'
	jsonRecordClose = '}'

	malformedJSONMessage = "%w: malformed JSON"
	integerBase          = 10
	int64Bits            = 64
)

var integerLiteralRegexp = regexp.MustCompile(`^-?(0|[1-9][0-9]*)$`)

// ParseAttributeValue parses a JSON text into an attribute value, inferring its kind.
func ParseAttributeValue(data []byte) (AttributeValue, error) {
	if !utf8.Valid(data) {
		return AttributeValue{}, fmt.Errorf("%w: must be valid UTF-8", ErrInvalidAttributeValue)
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	value, err := parseAttributeValue(dec, 0)
	if err != nil {
		return AttributeValue{}, err
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		if err == nil {
			return AttributeValue{}, fmt.Errorf("%w: unexpected trailing data", ErrInvalidAttributeValue)
		}
		return AttributeValue{}, fmt.Errorf(malformedJSONMessage, ErrInvalidAttributeValue)
	}
	return value, nil
}

func parseAttributeValue(dec *json.Decoder, depth int) (AttributeValue, error) {
	token, err := dec.Token()
	if err != nil {
		if errors.Is(err, io.EOF) {
			return AttributeValue{}, fmt.Errorf("%w: unexpected end of JSON", ErrInvalidAttributeValue)
		}
		return AttributeValue{}, fmt.Errorf(malformedJSONMessage, ErrInvalidAttributeValue)
	}
	switch t := token.(type) {
	case json.Delim:
		switch t {
		case jsonSetOpen:
			return parseSetValue(dec, depth)
		case jsonRecordOpen:
			return parseRecordValue(dec, depth)
		default:
			return AttributeValue{}, fmt.Errorf("%w: unexpected delimiter", ErrInvalidAttributeValue)
		}
	case string:
		return NewStringValue(t)
	case json.Number:
		return parseLongValue(t)
	case bool:
		return NewBooleanValue(t), nil
	case nil:
		return AttributeValue{}, fmt.Errorf("%w: null is not a valid attribute value", ErrInvalidAttributeValue)
	default:
		return AttributeValue{}, fmt.Errorf("%w: unsupported JSON token", ErrInvalidAttributeValue)
	}
}

func parseSetValue(dec *json.Decoder, depth int) (AttributeValue, error) {
	elements := make([]AttributeValue, 0)
	for dec.More() {
		element, err := parseAttributeValue(dec, depth)
		if err != nil {
			return AttributeValue{}, err
		}
		elements = append(elements, element)
	}
	if _, err := dec.Token(); err != nil {
		return AttributeValue{}, fmt.Errorf(malformedJSONMessage, ErrInvalidAttributeValue)
	}
	return NewSetValue(elements...)
}

func parseRecordValue(dec *json.Decoder, depth int) (AttributeValue, error) {
	recordDepth := depth + 1
	if recordDepth > maxRecordDepth {
		return AttributeValue{}, fmt.Errorf("%w: record must be nested at most %d levels deep", ErrInvalidAttributeValue, maxRecordDepth)
	}
	fields := make(map[AttributeName]AttributeValue)
	seen := make(map[string]struct{})
	for dec.More() {
		token, err := dec.Token()
		if err != nil {
			return AttributeValue{}, fmt.Errorf(malformedJSONMessage, ErrInvalidAttributeValue)
		}
		fieldName, ok := token.(string)
		if !ok {
			return AttributeValue{}, fmt.Errorf("%w: field name must be a string", ErrInvalidAttributeValue)
		}
		if _, duplicate := seen[fieldName]; duplicate {
			return AttributeValue{}, fmt.Errorf("%w: duplicate field name", ErrInvalidAttributeValue)
		}
		seen[fieldName] = struct{}{}
		name, err := NewAttributeName(fieldName)
		if err != nil {
			return AttributeValue{}, fmt.Errorf("%w: field name is invalid", ErrInvalidAttributeValue)
		}
		value, err := parseAttributeValue(dec, recordDepth)
		if err != nil {
			return AttributeValue{}, err
		}
		fields[name] = value
	}
	if _, err := dec.Token(); err != nil {
		return AttributeValue{}, fmt.Errorf(malformedJSONMessage, ErrInvalidAttributeValue)
	}
	return NewRecordValue(fields)
}

func parseLongValue(number json.Number) (AttributeValue, error) {
	text := number.String()
	if !integerLiteralRegexp.MatchString(text) {
		return AttributeValue{}, fmt.Errorf("%w: number must be an integer literal", ErrInvalidAttributeValue)
	}
	n, err := strconv.ParseInt(text, integerBase, int64Bits)
	if err != nil {
		return AttributeValue{}, fmt.Errorf("%w: integer is out of range", ErrInvalidAttributeValue)
	}
	return NewLongValue(n)
}

// MarshalJSON returns the canonical compact JSON form of the attribute value.
func (v AttributeValue) MarshalJSON() ([]byte, error) {
	return appendValueJSON(nil, v)
}

func appendValueJSON(dst []byte, v AttributeValue) ([]byte, error) {
	switch v.kind {
	case KindString:
		data, err := json.Marshal(v.text)
		if err != nil {
			return nil, fmt.Errorf("marshaling string attribute value: %w", err)
		}
		return append(dst, data...), nil
	case KindLong:
		return strconv.AppendInt(dst, v.long, integerBase), nil
	case KindBoolean:
		if v.boolean {
			return append(dst, jsonTrue...), nil
		}
		return append(dst, jsonFalse...), nil
	case KindSet:
		dst = append(dst, jsonSetOpen)
		for i, element := range v.elements {
			if i > 0 {
				dst = append(dst, jsonComma)
			}
			var err error
			dst, err = appendValueJSON(dst, element)
			if err != nil {
				return nil, err
			}
		}
		return append(dst, jsonSetClose), nil
	case KindRecord:
		names := make([]AttributeName, 0, len(v.fields))
		for name := range v.fields {
			names = append(names, name)
		}
		sort.Slice(names, func(i, j int) bool {
			return names[i].name < names[j].name
		})
		dst = append(dst, jsonRecordOpen)
		for i, name := range names {
			if i > 0 {
				dst = append(dst, jsonComma)
			}
			encodedName, err := json.Marshal(name.name)
			if err != nil {
				return nil, fmt.Errorf("marshaling record field name: %w", err)
			}
			dst = append(dst, encodedName...)
			dst = append(dst, jsonFieldColon)
			dst, err = appendValueJSON(dst, v.fields[name])
			if err != nil {
				return nil, err
			}
		}
		return append(dst, jsonRecordClose), nil
	default:
		return nil, fmt.Errorf("%w: unknown attribute kind", ErrInvalidAttributeValue)
	}
}
