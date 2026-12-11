// Copyright The Prometheus Authors
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
// http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package parser

import (
	"sort"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// lexAll returns every item the lexer produces for input, up to and
// including EOF or the first error.
func lexAll(input string, unquotedUTF8Names, keywordThenNumber bool) []Item {
	l := Lexer{
		input:             input,
		state:             lexStatements,
		unquotedUTF8Names: unquotedUTF8Names,
		keywordThenNumber: keywordThenNumber,
	}
	var items []Item
	for {
		var it Item
		l.NextItem(&it)
		items = append(items, it)
		if it.Typ == EOF || it.Typ == ERROR {
			return items
		}
	}
}

// TestKeywordThenNumberLexesEveryKeyword runs every entry of the lexer's
// keyword table, in lower and upper case, followed by ".5". With
// UnquotedUTF8NamesKeywordThenNumber the items are the ones the lexer
// produces without unquoted UTF-8 names: the keyword, then the number .5.
// With EnableUnquotedUTF8Names alone the text is one name.
func TestKeywordThenNumberLexesEveryKeyword(t *testing.T) {
	keywords := make([]string, 0, len(key))
	for kw := range key {
		keywords = append(keywords, kw)
	}
	sort.Strings(keywords)
	require.Contains(t, keywords, "bool")
	require.Contains(t, keywords, "offset")
	require.Contains(t, keywords, "atan2")
	require.Contains(t, keywords, "inf")

	for _, kw := range keywords {
		for _, spelling := range []string{kw, strings.ToUpper(kw)} {
			input := spelling + ".5"
			t.Run(input, func(t *testing.T) {
				want := lexAll(input, false, false)
				require.Len(t, want, 3, "default lexing of %q", input)
				require.Equal(t, ItemType(NUMBER), want[1].Typ)
				require.Equal(t, ".5", want[1].Val)

				require.Equal(t, want, lexAll(input, true, true))

				upstream := lexAll(input, true, false)
				require.Len(t, upstream, 2)
				require.Equal(t, input, upstream[0].Val)
				require.NotEqual(t, want, upstream)
			})
		}
	}
}

func TestKeywordThenNumberParses(t *testing.T) {
	cerberus := NewParser(Options{EnableUnquotedUTF8Names: true, UnquotedUTF8NamesKeywordThenNumber: true})
	upstream := NewParser(Options{EnableUnquotedUTF8Names: true})
	def := NewParser(Options{})

	for _, tc := range []struct{ input, spaced string }{
		{"1 > bool.5", "1 > bool 0.5"},
		{"foo > bool.5", "foo > bool 0.5"},
		{"foo offset.5", "foo offset 0.5"},
		{"time() atan2.5", "time() atan2 0.5"},
		{"foo OFFSET.5", "foo offset 0.5"},
		{"foo > BOOL.5", "foo > bool 0.5"},
		{"foo > bool.5e3", "foo > bool 500"},
	} {
		t.Run(tc.input, func(t *testing.T) {
			want, err := def.ParseExpr(tc.input)
			require.NoError(t, err)
			spaced, err := def.ParseExpr(tc.spaced)
			require.NoError(t, err)
			require.Equal(t, spaced.String(), want.String())

			got, err := cerberus.ParseExpr(tc.input)
			require.NoError(t, err)
			require.Equal(t, want.String(), got.String())

			fromUpstream, err := upstream.ParseExpr(tc.input)
			if err == nil {
				require.NotEqual(t, want.String(), fromUpstream.String())
			}
		})
	}

	// A keyword followed by a dot and a letter, or a dotted name that only
	// contains a keyword, stays a name.
	for _, name := range []string{"bool.total", "offset.x5", "on.total", "Inf.total", "foo.bool.5", "boolean.5", "bool..5", "bool."} {
		t.Run(name, func(t *testing.T) {
			expr, err := cerberus.ParseExpr(name)
			require.NoError(t, err)
			require.Equal(t, name, expr.(*VectorSelector).Name)
		})
	}

	// The options leave the rest of EnableUnquotedUTF8Names alone, and do
	// nothing without it.
	for _, input := range []string{"sum by (service.name) (http.server.requests)", "温度{場所=\"東京\"}"} {
		want, err := upstream.ParseExpr(input)
		require.NoError(t, err)
		got, err := cerberus.ParseExpr(input)
		require.NoError(t, err)
		require.Equal(t, want.String(), got.String())
	}
	_, err := NewParser(Options{UnquotedUTF8NamesKeywordThenNumber: true}).ParseExpr("http.server.requests")
	require.Error(t, err)
}

// TestKeywordThenNumberPrinting checks that a grouping or matching label
// that would lex as a keyword and a number prints quoted, so the printed
// query parses back to the same expression.
func TestKeywordThenNumberPrinting(t *testing.T) {
	cerberus := NewParser(Options{EnableUnquotedUTF8Names: true, UnquotedUTF8NamesKeywordThenNumber: true})
	upstream := NewParser(Options{EnableUnquotedUTF8Names: true})
	for _, tc := range []struct{ input, cerberus, upstream string }{
		{`sum by ("bool.5") (foo)`, `sum by ("bool.5") (foo)`, `sum by (bool.5) (foo)`},
		{`sum without ("OFFSET.5", "on.x") (foo)`, `sum without ("OFFSET.5", on.x) (foo)`, `sum without (OFFSET.5, on.x) (foo)`},
		{`foo + on ("inf.5") group_left ("atan2.5") bar`, `foo + on ("inf.5") group_left ("atan2.5") bar`, `foo + on (inf.5) group_left (atan2.5) bar`},
		{`sum by ("service.name") (foo)`, `sum by (service.name) (foo)`, `sum by (service.name) (foo)`},
	} {
		t.Run(tc.input, func(t *testing.T) {
			expr, err := cerberus.ParseExpr(tc.input)
			require.NoError(t, err)
			require.Equal(t, tc.cerberus, expr.String())
			again, err := cerberus.ParseExpr(expr.String())
			require.NoError(t, err)
			require.Equal(t, expr.String(), again.String())

			expr, err = upstream.ParseExpr(tc.input)
			require.NoError(t, err)
			require.Equal(t, tc.upstream, expr.String())
		})
	}
}
