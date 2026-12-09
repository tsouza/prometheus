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
	"errors"
	"runtime/debug"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/prometheus/prometheus/promql/parser/posrange"
)

// deepNestingLevels is how deeply the chains below nest: a million levels, a
// query of a few megabytes, which an HTTP form body of default size admits.
const deepNestingLevels = 1 << 20

// deepNestingMaxStack caps the goroutine stack while a deep chain is parsed.
// Checking or typing the chain with one call per level needs far more, so a
// per-level recursion fails the test instead of passing on the default
// stack limit.
const deepNestingMaxStack = 16 << 20

func TestParseDeeplyNestedParenAndUnaryChains(t *testing.T) {
	for _, tc := range []struct {
		name  string
		input string
		want  ValueType
	}{
		{"parens", strings.Repeat("(", deepNestingLevels) + "foo" + strings.Repeat(")", deepNestingLevels), ValueTypeVector},
		{"unary", strings.Repeat("-", deepNestingLevels) + "foo", ValueTypeVector},
		{"unary over parens", strings.Repeat("-(", deepNestingLevels) + "foo" + strings.Repeat(")", deepNestingLevels), ValueTypeVector},
		{"parens over a scalar", strings.Repeat("(", deepNestingLevels) + "1" + strings.Repeat(")", deepNestingLevels), ValueTypeScalar},
	} {
		t.Run(tc.name, func(t *testing.T) {
			defer debug.SetMaxStack(debug.SetMaxStack(deepNestingMaxStack))
			expr, err := NewParser(Options{}).ParseExpr(tc.input)
			require.NoError(t, err)
			require.Equal(t, tc.want, expr.Type())
		})
	}
}

func TestParseDeeplyNestedUnaryChainError(t *testing.T) {
	input := strings.Repeat("-", deepNestingLevels) + `"s"`
	defer debug.SetMaxStack(debug.SetMaxStack(deepNestingMaxStack))
	_, err := NewParser(Options{}).ParseExpr(input)
	var errs ParseErrors
	require.True(t, errors.As(err, &errs), "unexpected error %v", err)
	require.Len(t, errs, deepNestingLevels)
	// The innermost unary expression's error comes first, as the per-level
	// check raises them.
	require.Equal(t, posrange.PositionRange{Start: deepNestingLevels - 1, End: deepNestingLevels + 3}, errs[0].PositionRange)
	require.Equal(t, posrange.PositionRange{Start: 0, End: deepNestingLevels + 3}, errs[len(errs)-1].PositionRange)
}

// TestParseParenUnaryChainErrorOrder pins the errors a chain of parentheses
// and unary expressions raises, in the order the per-level check raises them.
func TestParseParenUnaryChainErrorOrder(t *testing.T) {
	const unaryTypeErr = "parse error: unary expression only allowed on expressions of type scalar or instant vector, got "
	for _, tc := range []struct {
		input string
		want  []string
	}{
		{`-(-"s")`, []string{`1:3: ` + unaryTypeErr + `"string"`, `1:1: ` + unaryTypeErr + `"string"`}},
		{`+(-(+test[5m]))`, []string{`1:5: ` + unaryTypeErr + `"range vector"`, `1:3: ` + unaryTypeErr + `"range vector"`, `1:1: ` + unaryTypeErr + `"range vector"`}},
		{`-(((-"s")))`, []string{`1:5: ` + unaryTypeErr + `"string"`, `1:1: ` + unaryTypeErr + `"string"`}},
		{`-(-{})`, []string{`1:4: parse error: vector selector must contain at least one non-empty matcher`}},
	} {
		t.Run(tc.input, func(t *testing.T) {
			_, err := NewParser(Options{}).ParseExpr(tc.input)
			var errs ParseErrors
			require.True(t, errors.As(err, &errs), "unexpected error %v", err)
			got := make([]string, 0, len(errs))
			for _, e := range errs {
				got = append(got, e.Error())
			}
			require.Equal(t, tc.want, got)
		})
	}
}
