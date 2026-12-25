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
	doubleQuote     = '"'
	escapeBackslash = '\\'
	unicodeEscape   = 'u'
	hexDigitZero    = '0'
	hexDigitNine    = '9'
	hexLowerA       = 'a'
	hexLowerF       = 'f'
	hexUpperA       = 'A'
	hexUpperF       = 'F'

	malformedJSONMessage      = "%w: malformed JSON"
	invalidSurrogateMessage   = "%w: unpaired UTF-16 surrogate escape"
	integerBase               = 10
	int64Bits                 = 64
	hexBase                   = 16
	hexLetterOffset           = 10
	hexDigitsPerCodeUnit      = 4
	unicodeEscapePrefixLength = 2

	highSurrogateMin = 0xD800
	highSurrogateMax = 0xDBFF
	lowSurrogateMin  = 0xDC00
	lowSurrogateMax  = 0xDFFF
)

var integerLiteralRegexp = regexp.MustCompile(`^-?(0|[1-9][0-9]*)$`)

// ParseAttributeValue parses a JSON text into an attribute value, inferring its kind.
func ParseAttributeValue(data []byte) (AttributeValue, error) {
	if !utf8.Valid(data) {
		return AttributeValue{}, fmt.Errorf("%w: must be valid UTF-8", ErrInvalidAttributeValue)
	}
	if err := checkUTF16Surrogates(data); err != nil {
		return AttributeValue{}, err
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

// checkUTF16Surrogates rejects unpaired UTF-16 surrogate escapes before encoding/json can
// silently replace them with U+FFFD.
func checkUTF16Surrogates(data []byte) error {
	inString := false
	for i := 0; i < len(data); i++ {
		b := data[i]
		if !inString {
			if b == doubleQuote {
				inString = true
			}
			continue
		}
		switch b {
		case doubleQuote:
			inString = false
		case escapeBackslash:
			i++
			if i >= len(data) {
				return nil
			}
			if data[i] != unicodeEscape {
				continue
			}
			highStart := i + 1
			codeUnit, ok := parseCodeUnit(data, highStart)
			if !ok {
				return nil
			}
			switch {
			case codeUnit >= lowSurrogateMin && codeUnit <= lowSurrogateMax:
				return fmt.Errorf(invalidSurrogateMessage, ErrInvalidAttributeValue)
			case codeUnit >= highSurrogateMin && codeUnit <= highSurrogateMax:
				lowEscapeStart := highStart + hexDigitsPerCodeUnit
				if lowEscapeStart+1 >= len(data) ||
					data[lowEscapeStart] != escapeBackslash ||
					data[lowEscapeStart+1] != unicodeEscape {
					return fmt.Errorf(invalidSurrogateMessage, ErrInvalidAttributeValue)
				}
				lowStart := lowEscapeStart + unicodeEscapePrefixLength
				low, ok := parseCodeUnit(data, lowStart)
				if !ok || low < lowSurrogateMin || low > lowSurrogateMax {
					return fmt.Errorf(invalidSurrogateMessage, ErrInvalidAttributeValue)
				}
				i = lowStart + hexDigitsPerCodeUnit - 1
			default:
				i = highStart + hexDigitsPerCodeUnit - 1
			}
		}
	}
	return nil
}

func parseCodeUnit(data []byte, start int) (rune, bool) {
	if start < 0 || start+hexDigitsPerCodeUnit > len(data) {
		return 0, false
	}
	var codeUnit rune
	for _, b := range data[start : start+hexDigitsPerCodeUnit] {
		digit, ok := hexDigitValue(b)
		if !ok {
			return 0, false
		}
		codeUnit = codeUnit*hexBase + digit
	}
	return codeUnit, true
}

func hexDigitValue(b byte) (rune, bool) {
	switch {
	case b >= hexDigitZero && b <= hexDigitNine:
		return rune(b - hexDigitZero), true
	case b >= hexLowerA && b <= hexLowerF:
		return rune(b-hexLowerA) + hexLetterOffset, true
	case b >= hexUpperA && b <= hexUpperF:
		return rune(b-hexUpperA) + hexLetterOffset, true
	default:
		return 0, false
	}
}

func parseAttributeValue(dec *json.Decoder, recordDepth int) (AttributeValue, error) {
	token, err := dec.Token()
	if err != nil {
		if errors.Is(err, io.EOF) {
			return AttributeValue{}, fmt.Errorf("%w: unexpected end of JSON", ErrInvalidAttributeValue)
		}
		return AttributeValue{}, fmt.Errorf(malformedJSONMessage, ErrInvalidAttributeValue)
	}
	return parseTokenValue(dec, token, recordDepth)
}

func parseTokenValue(dec *json.Decoder, token json.Token, recordDepth int) (AttributeValue, error) {
	switch t := token.(type) {
	case json.Delim:
		switch t {
		case jsonSetOpen:
			return parseSetValue(dec, recordDepth)
		case jsonRecordOpen:
			nextDepth := recordDepth + 1
			if nextDepth > maxRecordDepth {
				return AttributeValue{}, recordTooDeepError()
			}
			return parseRecordValue(dec, nextDepth)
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

func parseSetValue(dec *json.Decoder, recordDepth int) (AttributeValue, error) {
	elements := make([]AttributeValue, 0)
	for dec.More() {
		token, err := dec.Token()
		if err != nil {
			return AttributeValue{}, fmt.Errorf(malformedJSONMessage, ErrInvalidAttributeValue)
		}
		if delim, ok := token.(json.Delim); ok && (delim == jsonSetOpen || delim == jsonRecordOpen) {
			return AttributeValue{}, fmt.Errorf("%w: set elements must be scalars", ErrInvalidAttributeValue)
		}
		element, err := parseTokenValue(dec, token, recordDepth)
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

func parseRecordValue(dec *json.Decoder, recordDepth int) (AttributeValue, error) {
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
