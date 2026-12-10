package tr_test

import (
	"testing"

	"goblin/pkg/applets/tr"
	"goblin/pkg/core"
	"goblin/pkg/testutil"
)

func TestTr(t *testing.T) {
	tests := []testutil.AppletTestCase{
		{
			Name:     "basic",
			Args:     []string{"a-z", "A-Z"},
			Input:    "hello\n",
			WantCode: core.ExitSuccess,
			WantOut:  "HELLO\n",
		},
		{
			Name:     "delete",
			Args:     []string{"-d", "aeiou"},
			Input:    "hello\n",
			WantCode: core.ExitSuccess,
			WantOut:  "hll\n",
		},
		{
			Name:     "squeeze",
			Args:     []string{"-s", "a", "a"},
			Input:    "aaab\n",
			WantCode: core.ExitSuccess,
			WantOut:  "ab\n",
		},
		{
			Name:     "complement_delete",
			Args:     []string{"-cd", "a"},
			Input:    "abca\n",
			WantCode: core.ExitSuccess,
			WantOut:  "aa",
		},
		{
			Name:     "newline_to_space",
			Args:     []string{`\n`, " "},
			Input:    "a\nb\n",
			WantCode: core.ExitSuccess,
			WantOut:  "a b ",
		},
		{
			Name:     "delete_newline",
			Args:     []string{"-d", `\n`},
			Input:    "a\nb\n",
			WantCode: core.ExitSuccess,
			WantOut:  "ab",
		},
		{
			Name:     "octal",
			Args:     []string{`\101`, "X"},
			Input:    "A\n",
			WantCode: core.ExitSuccess,
			WantOut:  "X\n",
		},
		{
			Name:     "class_translate_keeps_bracket",
			Args:     []string{"[:digit:]", "X"},
			Input:    "a1]b\n",
			WantCode: core.ExitSuccess,
			WantOut:  "aX]b\n",
		},
		{
			Name:     "class_delete_keeps_bracket",
			Args:     []string{"-d", "[:digit:]"},
			Input:    "a1]b\n",
			WantCode: core.ExitSuccess,
			WantOut:  "a]b\n",
		},
		{
			Name:     "squeeze_single_set",
			Args:     []string{"-s", "a"},
			Input:    "aaab\n",
			WantCode: core.ExitSuccess,
			WantOut:  "ab\n",
		},
	}

	testutil.RunAppletTests(t, tr.Run, tests)
}
