// Package textutil provides shared helpers for text applets.
package textutil

import (
	"fmt"
	"strconv"
	"strings"
)

type Range struct {
	Start int
	End   int
}

// ParseRanges parses a comma-separated list of ranges (1-based, inclusive).
// Supports N, N-, -M, and N-M forms.
func ParseRanges(spec string) ([]Range, error) {
	if spec == "" {
		return nil, fmt.Errorf("missing range")
	}
	var ranges []Range
	parts := strings.Split(spec, ",")
	for _, part := range parts {
		if part == "" {
			return nil, fmt.Errorf("invalid range")
		}
		if strings.Contains(part, "-") {
			lo, hi, err := parseRangePart(part)
			if err != nil {
				return nil, err
			}
			ranges = append(ranges, Range{Start: lo, End: hi})
			continue
		}
		val, err := strconv.Atoi(part)
		if err != nil || val <= 0 {
			return nil, fmt.Errorf("invalid range")
		}
		ranges = append(ranges, Range{Start: val, End: val})
	}
	return ranges, nil
}

func parseRangePart(part string) (int, int, error) {
	if part == "-" {
		return 0, 0, fmt.Errorf("invalid range")
	}
	parts := strings.SplitN(part, "-", 2)
	if parts[0] == "" {
		hi, err := strconv.Atoi(parts[1])
		if err != nil || hi <= 0 {
			return 0, 0, fmt.Errorf("invalid range")
		}
		return 1, hi, nil
	}
	lo, err := strconv.Atoi(parts[0])
	if err != nil || lo <= 0 {
		return 0, 0, fmt.Errorf("invalid range")
	}
	if parts[1] == "" {
		return lo, 0, nil
	}
	hi, err := strconv.Atoi(parts[1])
	if err != nil || hi <= 0 {
		return 0, 0, fmt.Errorf("invalid range")
	}
	if hi < lo {
		return 0, 0, fmt.Errorf("invalid range")
	}
	return lo, hi, nil
}

// BuildFieldFunc builds a projection for delimited fields.
// Fields are 1-based, inclusive ranges. Delimiter is a rune.
func BuildFieldFunc(ranges []Range, delimiter rune, outputDelimiter string, suppress bool) func(line string) (string, bool) {
	return func(line string) (string, bool) {
		fields := strings.Split(line, string(delimiter))
		if suppress && len(fields) <= 1 {
			return "", false
		}
		if !suppress && len(fields) <= 1 {
			return line, true
		}
		selected := make([]string, 0, len(fields))
		for _, r := range ranges {
			start := r.Start
			end := r.End
			if start < 1 {
				start = 1
			}
			if end == 0 || end > len(fields) {
				end = len(fields)
			}
			if start > len(fields) {
				continue
			}
			for i := start; i <= end; i++ {
				selected = append(selected, fields[i-1])
			}
		}
		if outputDelimiter == "" {
			outputDelimiter = string(delimiter)
		}
		return strings.Join(selected, outputDelimiter), true
	}
}

// BuildCharFunc builds a projection for 1-based character/byte ranges.
func BuildCharFunc(ranges []Range) func(line string) string {
	return func(line string) string {
		var out strings.Builder
		runes := []rune(line)
		seen := make([]bool, len(runes)+1)
		for _, r := range ranges {
			start := r.Start
			end := r.End
			if start < 1 {
				start = 1
			}
			if end == 0 || end > len(runes) {
				end = len(runes)
			}
			if start > len(runes) {
				continue
			}
			for i := start; i <= end; i++ {
				if seen[i] {
					continue
				}
				seen[i] = true
				out.WriteRune(runes[i-1])
			}
		}
		return out.String()
	}
}

// NormalizeLine applies skip fields/characters for uniq-style comparisons.
func NormalizeLine(line string, skipFields, skipChars int) string {
	if skipFields > 0 {
		i := 0
		seen := 0
		// Skip leading blanks before first field
		for i < len(line) && (line[i] == ' ' || line[i] == '\t') {
			i++
		}
		for seen < skipFields && i < len(line) {
			// Skip the field (non-blank chars)
			for i < len(line) && line[i] != ' ' && line[i] != '\t' {
				i++
			}
			seen++
			if seen < skipFields {
				// Skip blanks between fields
				for i < len(line) && (line[i] == ' ' || line[i] == '\t') {
					i++
				}
			}
		}
		if seen < skipFields {
			return ""
		}
		line = line[i:]
	}
	if skipChars > 0 {
		runes := []rune(line)
		if skipChars >= len(runes) {
			return ""
		}
		line = string(runes[skipChars:])
	}
	return line
}

// ParseKeySpec parses sort -k spec (field[,char]).
func ParseKeySpec(spec string) (int, int, error) {
	if spec == "" {
		return 0, 0, fmt.Errorf("missing key")
	}
	parts := strings.SplitN(spec, ",", 2)
	field, err := strconv.Atoi(parts[0])
	if err != nil || field <= 0 {
		return 0, 0, fmt.Errorf("invalid key")
	}
	char := 0
	if len(parts) == 2 {
		if parts[1] == "" {
			return 0, 0, fmt.Errorf("invalid key")
		}
		char, err = strconv.Atoi(parts[1])
		if err != nil || char <= 0 {
			return 0, 0, fmt.Errorf("invalid key")
		}
	}
	return field, char, nil
}

// ExtractKey extracts the key starting at field/char for sort/uniq.
func ExtractKey(line string, field, char int, sep string) string {
	if field <= 0 {
		return line
	}
	var fields []string
	if sep == "" {
		fields = strings.Fields(line)
	} else {
		fields = strings.Split(line, sep)
	}
	if field > len(fields) {
		return ""
	}
	key := fields[field-1]
	if char > 0 {
		runes := []rune(key)
		if char > len(runes) {
			return ""
		}
		key = string(runes[char-1:])
	}
	return key
}

// ParseSet expands a tr-style set with ranges (e.g. a-z) and backslash
// escapes (\n, \t, \0NNN). Escapes are decoded before ranges are expanded,
// so "\n-\r" is a valid range.
func ParseSet(spec string) ([]rune, error) {
	var out []rune
	runes := []rune(spec)
	for i := 0; i < len(runes); {
		// Check for POSIX character classes: [:alnum:], [:alpha:], etc.
		if runes[i] == '[' && i+1 < len(runes) && runes[i+1] == ':' {
			end := -1
			for j := i + 2; j+1 < len(runes); j++ {
				if runes[j] == ':' && runes[j+1] == ']' {
					end = j
					break
				}
			}
			if end > 0 {
				className := string(runes[i+2 : end])
				chars := posixClass(className)
				if chars != nil {
					out = append(out, chars...)
					i = end + 2 // skip past :]
					continue
				}
			}
		}
		start := readSetRune(runes, &i)
		if i+1 < len(runes) && runes[i] == '-' {
			i++ // skip '-'
			end := readSetRune(runes, &i)
			if end < start {
				return nil, fmt.Errorf("invalid range")
			}
			for r := start; r <= end; r++ {
				out = append(out, r)
			}
			continue
		}
		out = append(out, start)
	}
	return out, nil
}

// readSetRune consumes one element of a set, decoding backslash escapes.
func readSetRune(runes []rune, i *int) rune {
	if *i < len(runes) && runes[*i] == '\\' && *i+1 < len(runes) {
		*i++
		c := runes[*i]
		*i++
		switch c {
		case 'n':
			return '\n'
		case 't':
			return '\t'
		case 'r':
			return '\r'
		case 'v':
			return '\v'
		case 'f':
			return '\f'
		case 'a':
			return '\a'
		case 'b':
			return '\b'
		case '0', '1', '2', '3', '4', '5', '6', '7':
			value := int(c - '0')
			for n := 0; n < 2 && *i < len(runes) && runes[*i] >= '0' && runes[*i] <= '7'; n++ {
				value = value*8 + int(runes[*i]-'0')
				*i++
			}
			return rune(value)
		default:
			return c // escape desconocido: carácter literal
		}
	}
	r := runes[*i]
	*i++
	return r
}

func posixClass(name string) []rune {
	switch name {
	case "alnum":
		var r []rune
		for i := '0'; i <= '9'; i++ {
			r = append(r, i)
		}
		for i := 'A'; i <= 'Z'; i++ {
			r = append(r, i)
		}
		for i := 'a'; i <= 'z'; i++ {
			r = append(r, i)
		}
		return r
	case "alpha":
		var r []rune
		for i := 'A'; i <= 'Z'; i++ {
			r = append(r, i)
		}
		for i := 'a'; i <= 'z'; i++ {
			r = append(r, i)
		}
		return r
	case "digit":
		var r []rune
		for i := '0'; i <= '9'; i++ {
			r = append(r, i)
		}
		return r
	case "lower":
		var r []rune
		for i := 'a'; i <= 'z'; i++ {
			r = append(r, i)
		}
		return r
	case "upper":
		var r []rune
		for i := 'A'; i <= 'Z'; i++ {
			r = append(r, i)
		}
		return r
	case "space":
		return []rune{' ', '\t', '\n', '\r', '\f', '\v'}
	case "blank":
		return []rune{' ', '\t'}
	case "print":
		var r []rune
		for i := rune(32); i < 127; i++ {
			r = append(r, i)
		}
		return r
	case "graph":
		var r []rune
		for i := rune(33); i < 127; i++ {
			r = append(r, i)
		}
		return r
	case "cntrl":
		var r []rune
		for i := rune(0); i < 32; i++ {
			r = append(r, i)
		}
		r = append(r, 127)
		return r
	case "punct":
		var r []rune
		for i := rune(33); i < 48; i++ {
			r = append(r, i)
		}
		for i := rune(58); i < 65; i++ {
			r = append(r, i)
		}
		for i := rune(91); i < 97; i++ {
			r = append(r, i)
		}
		for i := rune(123); i < 127; i++ {
			r = append(r, i)
		}
		return r
	case "xdigit":
		var r []rune
		for i := '0'; i <= '9'; i++ {
			r = append(r, i)
		}
		for i := 'A'; i <= 'F'; i++ {
			r = append(r, i)
		}
		for i := 'a'; i <= 'f'; i++ {
			r = append(r, i)
		}
		return r
	}
	return nil
}

// ComplementSet returns the complement of the set across bytes 0-255.
func ComplementSet(set map[rune]bool) []rune {
	out := make([]rune, 0, 256)
	for i := 0; i < 256; i++ {
		r := rune(i)
		if !set[r] {
			out = append(out, r)
		}
	}
	return out
}
