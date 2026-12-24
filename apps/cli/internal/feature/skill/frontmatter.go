package skill

import (
	"bufio"
	"bytes"
	"fmt"
	"math"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

type frontmatterLine struct {
	indent  int
	content string
	lineNum int
}

// parseFrontmatter parses markdown frontmatter into a map[string]any.
// It supports nested maps, sequences, quoted and unquoted strings, numbers,
// booleans, inline arrays, and lenient unquoted colons in values.
func parseFrontmatter(content []byte) (map[string]any, error) {
	lines, err := preprocessFrontmatterLines(content)
	if err != nil {
		return nil, err
	}
	if len(lines) == 0 {
		return make(map[string]any), nil
	}

	idx := 0
	val, err := parseFrontmatterBlock(lines, &idx, lines[0].indent)
	if err != nil {
		return nil, err
	}

	m, ok := val.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("top-level frontmatter must be a key-value mapping")
	}
	return m, nil
}

func preprocessFrontmatterLines(content []byte) ([]frontmatterLine, error) {
	scanner := bufio.NewScanner(bytes.NewReader(content))
	var lines []frontmatterLine
	lineNum := 0

	for scanner.Scan() {
		lineNum++
		raw := scanner.Text()
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}

		// Count leading spaces for indentation
		indent := 0
		for _, r := range raw {
			if r == ' ' {
				indent++
			} else if r == '\t' {
				indent += 2
			} else {
				break
			}
		}

		// Strip trailing comments that are not inside quotes
		clean := stripFrontmatterComment(trimmed)
		clean = strings.TrimSpace(clean)
		if clean == "" {
			continue
		}

		lines = append(lines, frontmatterLine{
			indent:  indent,
			content: clean,
			lineNum: lineNum,
		})
	}

	return lines, scanner.Err()
}

func stripFrontmatterComment(line string) string {
	inDouble := false
	inSingle := false
	escaped := false

	for i, r := range line {
		if inDouble {
			if escaped {
				escaped = false
			} else if r == '\\' {
				escaped = true
			} else if r == '"' {
				inDouble = false
			}
		} else if inSingle {
			if r == '\'' {
				inSingle = false
			}
		} else {
			if r == '"' {
				inDouble = true
			} else if r == '\'' {
				inSingle = true
			} else if r == '#' {
				return line[:i]
			}
		}
	}
	return line
}

func parseFrontmatterBlock(lines []frontmatterLine, idx *int, baseIndent int) (any, error) {
	if *idx >= len(lines) {
		return make(map[string]any), nil
	}

	first := lines[*idx]
	if strings.HasPrefix(first.content, "- ") || first.content == "-" {
		return parseFrontmatterSequence(lines, idx, baseIndent)
	}
	return parseFrontmatterMapping(lines, idx, baseIndent)
}

func parseFrontmatterMapping(lines []frontmatterLine, idx *int, baseIndent int) (map[string]any, error) {
	result := make(map[string]any)

	for *idx < len(lines) {
		line := lines[*idx]
		if line.indent < baseIndent {
			break
		}
		colonIdx := findFrontmatterColon(line.content)
		if colonIdx == -1 {
			return nil, fmt.Errorf("line %d: expected key-value mapping, got %q", line.lineNum, line.content)
		}

		key := strings.TrimSpace(line.content[:colonIdx])
		key = strings.Trim(key, "\"'")
		rawVal := strings.TrimSpace(line.content[colonIdx+1:])
		*idx++

		if rawVal == "" {
			// Nested block (map, list, or multiline string)
			if *idx < len(lines) && lines[*idx].indent > line.indent {
				childIndent := lines[*idx].indent
				childVal, err := parseFrontmatterBlock(lines, idx, childIndent)
				if err != nil {
					return nil, err
				}
				result[key] = childVal
			} else {
				result[key] = ""
			}
			continue
		}

		// Handle block scalar indicator (| or >)
		if rawVal == "|" || rawVal == ">" {
			var sb strings.Builder
			for *idx < len(lines) && lines[*idx].indent > line.indent {
				if sb.Len() > 0 {
					sb.WriteString("\n")
				}
				sb.WriteString(lines[*idx].content)
				*idx++
			}
			result[key] = sb.String()
			continue
		}

		val, err := parseFrontmatterScalar(rawVal)
		if err != nil {
			return nil, fmt.Errorf("line %d: %w", line.lineNum, err)
		}
		result[key] = val
	}

	return result, nil
}

func parseFrontmatterSequence(lines []frontmatterLine, idx *int, baseIndent int) ([]any, error) {
	var result []any

	for *idx < len(lines) {
		line := lines[*idx]
		if line.indent < baseIndent {
			break
		}

		if !strings.HasPrefix(line.content, "- ") && line.content != "-" {
			break
		}

		itemContent := strings.TrimSpace(strings.TrimPrefix(line.content, "-"))
		*idx++

		if itemContent == "" {
			// Sub-block item
			if *idx < len(lines) && lines[*idx].indent > line.indent {
				childVal, err := parseFrontmatterBlock(lines, idx, lines[*idx].indent)
				if err != nil {
					return nil, err
				}
				result = append(result, childVal)
			} else {
				result = append(result, nil)
			}
			continue
		}

		// If itemContent is a nested key: value pair
		if colonIdx := findFrontmatterColon(itemContent); colonIdx != -1 {
			k := strings.TrimSpace(itemContent[:colonIdx])
			k = strings.Trim(k, "\"'")
			vStr := strings.TrimSpace(itemContent[colonIdx+1:])
			subMap := make(map[string]any)
			if vStr == "" && *idx < len(lines) && lines[*idx].indent > line.indent {
				childVal, err := parseFrontmatterBlock(lines, idx, lines[*idx].indent)
				if err != nil {
					return nil, err
				}
				subMap[k] = childVal
			} else {
				v, err := parseFrontmatterScalar(vStr)
				if err != nil {
					return nil, err
				}
				subMap[k] = v
			}
			result = append(result, subMap)
			continue
		}

		val, err := parseFrontmatterScalar(itemContent)
		if err != nil {
			return nil, fmt.Errorf("line %d: %w", line.lineNum, err)
		}
		result = append(result, val)
	}

	return result, nil
}

func findFrontmatterColon(s string) int {
	inDouble := false
	inSingle := false
	escaped := false

	for i, r := range s {
		if inDouble {
			if escaped {
				escaped = false
			} else if r == '\\' {
				escaped = true
			} else if r == '"' {
				inDouble = false
			}
		} else if inSingle {
			if r == '\'' {
				inSingle = false
			}
		} else {
			if r == '"' {
				inDouble = true
			} else if r == '\'' {
				inSingle = true
			} else if r == ':' {
				if i+1 == len(s) {
					return i
				}
				if next, _ := utf8.DecodeRuneInString(s[i+1:]); unicode.IsSpace(next) {
					return i
				}
			}
		}
	}
	return -1
}

func parseFrontmatterScalar(val string) (any, error) {
	val = strings.TrimSpace(val)
	if val == "" {
		return "", nil
	}

	// Boolean
	if val == "true" {
		return true, nil
	}
	if val == "false" {
		return false, nil
	}

	// Quoted string (double quotes)
	if strings.HasPrefix(val, "\"") && strings.HasSuffix(val, "\"") && len(val) >= 2 {
		unquoted, err := strconv.Unquote(val)
		if err == nil {
			return unquoted, nil
		}
		return val[1 : len(val)-1], nil
	}

	// Quoted string (single quotes)
	if strings.HasPrefix(val, "'") && strings.HasSuffix(val, "'") && len(val) >= 2 {
		return val[1 : len(val)-1], nil
	}

	// Empty array
	if val == "[]" {
		return []any{}, nil
	}

	// Empty map
	if val == "{}" {
		return make(map[string]any), nil
	}

	// Inline array: [a, b, c]
	if strings.HasPrefix(val, "[") && strings.HasSuffix(val, "]") {
		inner := strings.TrimSpace(val[1 : len(val)-1])
		if inner == "" {
			return []any{}, nil
		}
		rawParts := splitInlineFrontmatterArray(inner)
		var arr []any
		for _, p := range rawParts {
			trimmed := strings.TrimSpace(p)
			if trimmed == "" {
				continue
			}
			item, err := parseFrontmatterScalar(trimmed)
			if err != nil {
				return nil, err
			}
			arr = append(arr, item)
		}
		return arr, nil
	}

	// Integer
	if num, err := strconv.ParseInt(val, 10, 64); err == nil {
		if num >= math.MinInt && num <= math.MaxInt {
			return int(num), nil
		}
		return num, nil
	}

	// Fallback to raw string
	return val, nil
}

func splitInlineFrontmatterArray(inner string) []string {
	var parts []string
	var inDouble, inSingle, escaped bool
	start := 0
	for i := 0; i < len(inner); i++ {
		ch := inner[i]
		if inDouble {
			if escaped {
				escaped = false
			} else if ch == '\\' {
				escaped = true
			} else if ch == '"' {
				inDouble = false
			}
			continue
		}
		if inSingle {
			if ch == '\'' {
				inSingle = false
			}
			continue
		}
		switch ch {
		case '"':
			inDouble = true
		case '\'':
			inSingle = true
		case ',':
			parts = append(parts, inner[start:i])
			start = i + 1
		}
	}
	parts = append(parts, inner[start:])
	return parts
}
