package audit

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"sort"
	"strconv"
	"strings"
	"unicode/utf16"
	"unicode/utf8"
)

// maxSafeInteger is the largest integer an IEEE-754 double represents exactly (2^53 - 1). RFC 8785 serializes
// numbers as ECMAScript does, which for integers in this range is plain decimal.
const maxSafeInteger = 1<<53 - 1

// canonicalize returns the RFC 8785 (JCS) form of a JSON document: object members sorted by the UTF-16 code
// units of their names, no insignificant whitespace, and strings escaped minimally.
//
// Events are canonicalized once, when they are written, and those exact bytes are stored, hashed and exported;
// verifiers hash the stored bytes and never re-serialize. So this only has to be deterministic for the values
// events contain. It supports every JSON value except non-integer numbers and integers outside the
// IEEE-754 safe range, which events never contain, and rejects those rather than risk serializing them
// differently from other JCS implementations.
func canonicalize(data []byte) ([]byte, error) {
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()

	var value any
	if err := decoder.Decode(&value); err != nil {
		return nil, fmt.Errorf("invalid JSON: %w", err)
	}

	if _, err := decoder.Token(); err != io.EOF {
		return nil, fmt.Errorf("invalid JSON: unexpected data after the top-level value")
	}

	var buf bytes.Buffer
	if err := writeCanonical(&buf, value); err != nil {
		return nil, err
	}

	return buf.Bytes(), nil
}

func writeCanonical(buf *bytes.Buffer, value any) error {
	switch v := value.(type) {
	case nil:
		buf.WriteString("null")
	case bool:
		buf.WriteString(strconv.FormatBool(v))
	case json.Number:
		return writeCanonicalNumber(buf, v)
	case string:
		return writeCanonicalString(buf, v)
	case []any:
		buf.WriteByte('[')
		for i, item := range v {
			if i > 0 {
				buf.WriteByte(',')
			}
			if err := writeCanonical(buf, item); err != nil {
				return err
			}
		}
		buf.WriteByte(']')
	case map[string]any:
		keys := make([]string, 0, len(v))
		for key := range v {
			keys = append(keys, key)
		}
		sort.Slice(keys, func(i, j int) bool { return lessUTF16(keys[i], keys[j]) })

		buf.WriteByte('{')
		for i, key := range keys {
			if i > 0 {
				buf.WriteByte(',')
			}
			if err := writeCanonicalString(buf, key); err != nil {
				return err
			}
			buf.WriteByte(':')
			if err := writeCanonical(buf, v[key]); err != nil {
				return err
			}
		}
		buf.WriteByte('}')
	default:
		return fmt.Errorf("unsupported JSON value of type %T", value)
	}

	return nil
}

func writeCanonicalNumber(buf *bytes.Buffer, number json.Number) error {
	if strings.ContainsAny(number.String(), ".eE") {
		return fmt.Errorf("unsupported number %s: only integers can be canonicalized", number)
	}

	n, err := strconv.ParseInt(number.String(), 10, 64)
	if err != nil || n > maxSafeInteger || n < -maxSafeInteger {
		return fmt.Errorf("unsupported number %s: outside the IEEE-754 safe integer range", number)
	}

	// FormatInt also turns "-0" into "0", as ECMAScript does.
	buf.WriteString(strconv.FormatInt(n, 10))
	return nil
}

// writeCanonicalString writes s as RFC 8785 requires: only the quotation mark, the reverse solidus and control
// characters are escaped, using the two-character escapes where JSON has one and lowercase \u00xx otherwise.
// Everything else, including non-ASCII characters, is written as UTF-8.
func writeCanonicalString(buf *bytes.Buffer, s string) error {
	if !utf8.ValidString(s) {
		return fmt.Errorf("string is not valid UTF-8")
	}

	buf.WriteByte('"')
	for _, r := range s {
		switch r {
		case '"':
			buf.WriteString(`\"`)
		case '\\':
			buf.WriteString(`\\`)
		case '\b':
			buf.WriteString(`\b`)
		case '\f':
			buf.WriteString(`\f`)
		case '\n':
			buf.WriteString(`\n`)
		case '\r':
			buf.WriteString(`\r`)
		case '\t':
			buf.WriteString(`\t`)
		default:
			if r < 0x20 {
				fmt.Fprintf(buf, `\u%04x`, r)
			} else {
				buf.WriteRune(r)
			}
		}
	}
	buf.WriteByte('"')

	return nil
}

// lessUTF16 orders strings by their UTF-16 code units, as RFC 8785 sorts object member names. This differs
// from byte (UTF-8) order only for characters above U+FFFF, which sort before U+E000 through U+FFFF.
func lessUTF16(a, b string) bool {
	ua := utf16.Encode([]rune(a))
	ub := utf16.Encode([]rune(b))

	for i := 0; i < len(ua) && i < len(ub); i++ {
		if ua[i] != ub[i] {
			return ua[i] < ub[i]
		}
	}

	return len(ua) < len(ub)
}
