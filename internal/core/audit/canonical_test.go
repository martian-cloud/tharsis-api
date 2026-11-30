package audit

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestCanonicalize(t *testing.T) {
	tests := []struct {
		name    string
		input   string
		want    string
		wantErr string
	}{
		{
			// RFC 8785 section 3.2.3, without the floating-point numbers, which events never contain.
			name:  "rfc 8785 strings and literals",
			input: `{"string": "\u20ac$\u000F\u000aA'\u0042\u0022\u005c\\\"\/", "literals": [null, true, false]}`,
			want:  `{"literals":[null,true,false],"string":"€$\u000f\nA'B\"\\\\\"/"}`,
		},
		{
			// RFC 8785 section 3.2.3, sorting of object property names. The emoji (UTF-16 D83D DE00) sorts
			// before U+FB33, the reverse of their UTF-8 byte order.
			name: "rfc 8785 property name sorting",
			input: `{"\u20ac": "Euro Sign", "\r": "Carriage Return", "\ufb33": "Hebrew Letter Dalet With Dagesh",
				"1": "One", "\ud83d\ude00": "Emoji: Grinning Face", "\u0080": "Control",
				"\u00f6": "Latin Small Letter O With Diaeresis"}`,
			want: "{\"\\r\":\"Carriage Return\",\"1\":\"One\",\"\u0080\":\"Control\"," +
				"\"ö\":\"Latin Small Letter O With Diaeresis\",\"€\":\"Euro Sign\"," +
				"\"😀\":\"Emoji: Grinning Face\",\"\ufb33\":\"Hebrew Letter Dalet With Dagesh\"}",
		},
		{
			name:  "whitespace removed and nested objects sorted",
			input: "{ \"b\" : [ 1 , { \"y\": 2, \"x\": -3 } ], \"a\": {} }",
			want:  `{"a":{},"b":[1,{"x":-3,"y":2}]}`,
		},
		{
			name:  "html characters are not escaped",
			input: `{"a": "\u003c\u003e\u0026 </script>"}`,
			want:  `{"a":"<>& </script>"}`,
		},
		{
			name:  "control characters use two-character escapes where JSON has one",
			input: `{"a": "\b\f\n\r\t\u0001\u001f"}`,
			want:  `{"a":"\b\f\n\r\t\u0001\u001f"}`,
		},
		{
			name:  "negative zero",
			input: `[-0]`,
			want:  `[0]`,
		},
		{
			name:  "largest safe integer",
			input: `[9007199254740991, -9007199254740991]`,
			want:  `[9007199254740991,-9007199254740991]`,
		},
		{
			name:    "fractional numbers are rejected",
			input:   `[4.5]`,
			wantErr: "only integers",
		},
		{
			name:    "exponents are rejected",
			input:   `[1e3]`,
			wantErr: "only integers",
		},
		{
			name:    "integers beyond the safe range are rejected",
			input:   `[9007199254740992]`,
			wantErr: "safe integer range",
		},
		{
			name:    "trailing data is rejected",
			input:   `{} {}`,
			wantErr: "unexpected data",
		},
		{
			name:    "invalid json is rejected",
			input:   `{"a":`,
			wantErr: "invalid JSON",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, err := canonicalize([]byte(test.input))
			if test.wantErr != "" {
				require.Error(t, err)
				assert.Contains(t, err.Error(), test.wantErr)
				return
			}

			require.NoError(t, err)
			assert.Equal(t, test.want, string(got))

			// Canonical bytes are a fixed point.
			again, err := canonicalize(got)
			require.NoError(t, err)
			assert.Equal(t, string(got), string(again))
		})
	}
}
