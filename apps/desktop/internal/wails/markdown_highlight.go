//go:build desktop_wails

package wailsdesktop

import (
	"bytes"
	"html"
	"strings"
	"unicode"
	"unicode/utf8"
)

func isLineIndentStart(code string, idx int) bool {
	for j := idx - 1; j >= 0; j-- {
		if code[j] == '\n' {
			return true
		}
		if code[j] != ' ' && code[j] != '\t' {
			return false
		}
	}
	return true
}

func langUsesHashComments(lang string) bool {
	switch lang {
	case "py", "python", "sh", "bash", "zsh", "shell", "console", "yaml", "yml",
		"toml", "rb", "ruby", "pl", "perl", "r", "make", "makefile", "dockerfile",
		"docker", "tf", "hcl", "terraform", "ini", "conf", "nix", "elixir", "ex",
		"exs", "graphql", "gql", "cmake", "ps1", "powershell", "awk", "env", "dotenv":
		return true
	default:
		return false
	}
}

func langUsesSlashComments(lang string) bool {
	switch lang {
	case "py", "python", "yaml", "yml", "toml", "sh", "bash", "zsh", "shell",
		"sql", "md", "markdown", "text", "txt", "plain", "env", "dotenv", "ini",
		"make", "makefile", "dockerfile", "docker", "rb", "ruby", "r":
		return false
	default:
		return true
	}
}

func langSkipsHighlighting(lang string) bool {
	switch lang {
	case "text", "txt", "plain", "md", "markdown", "diff", "patch", "log", "csv", "tsv":
		return true
	default:
		return false
	}
}

func langUsesBlockComments(lang string) bool {
	switch lang {
	case "go", "js", "javascript", "ts", "typescript", "jsx", "tsx", "c", "h",
		"cpp", "cc", "cxx", "java", "kt", "kotlin", "swift", "rs", "rust",
		"css", "scss", "less", "cs", "csharp", "php", "dart", "scala", "sql":
		return true
	default:
		return false
	}
}

func writeCodeLinesHighlighted(buf *bytes.Buffer, code, lang string) {
	if code == "" {
		return
	}
	hlBuf := acquireBuffer()
	defer releaseBuffer(hlBuf)
	writeHighlightedCode(hlBuf, code, lang)
	// Split highlighted HTML per physical line while preserving spanning token classes.
	lines := strings.Split(hlBuf.String(), "\n")
	openClass := ""
	for i, ln := range lines {
		buf.WriteString(`<span class="code-line">`)
		if openClass != "" {
			buf.WriteString(`<span class="`)
			buf.WriteString(openClass)
			buf.WriteString(`">`)
		}
		buf.WriteString(ln)
		openClass = trackOpenSpanClass(openClass, ln)
		if openClass != "" {
			buf.WriteString(`</span>`)
		}
		buf.WriteString(`</span>`)
		if i+1 < len(lines) {
			buf.WriteByte('\n')
		}
	}
}

func trackOpenSpanClass(current, line string) string {
	cls := current
	rest := line
	for {
		openIdx := strings.Index(rest, `<span class="`)
		closeIdx := strings.Index(rest, `</span>`)
		if openIdx < 0 && closeIdx < 0 {
			break
		}
		if closeIdx >= 0 && (openIdx < 0 || closeIdx < openIdx) {
			cls = ""
			rest = rest[closeIdx+len("</span>"):]
			continue
		}
		after := rest[openIdx+len(`<span class="`):]
		q := strings.IndexByte(after, '"')
		if q < 0 {
			break
		}
		cls = after[:q]
		rest = after[q+1:]
	}
	return cls
}

// writeHighlightedCode emits compact <span class="t-*"> tokens only up to
// maxSyntaxHighlightBytes / maxSyntaxTokens; larger blocks fall back to a
// single escaped text node to keep WebKit DOM memory bounded.
func writeHighlightedCode(buf *bytes.Buffer, code, lang string) {
	normLang := strings.ToLower(strings.TrimSpace(lang))
	if len(code) > maxSyntaxHighlightBytes || langSkipsHighlighting(normLang) {
		buf.WriteString(html.EscapeString(code))
		return
	}
	hashComments := langUsesHashComments(normLang)
	slashComments := langUsesSlashComments(normLang)
	blockComments := langUsesBlockComments(normLang)
	dashComments := normLang == "sql"
	tokens := 0
	i := 0
	n := len(code)
	for i < n {
		if tokens >= maxSyntaxTokens {
			buf.WriteString(html.EscapeString(code[i:]))
			return
		}
		c := code[i]
		// Block comments (/* ... */).
		if blockComments && c == '/' && i+1 < n && code[i+1] == '*' {
			end := strings.Index(code[i+2:], "*/")
			if end < 0 {
				writeToken(buf, "t-c", code[i:])
				return
			}
			writeToken(buf, "t-c", code[i:i+2+end+2])
			i += 2 + end + 2
			tokens++
			continue
		}
		// Line comments (language-aware; supports indented # comments).
		if slashComments && c == '/' && i+1 < n && code[i+1] == '/' {
			end := strings.IndexByte(code[i:], '\n')
			if end < 0 {
				end = n - i
			}
			writeToken(buf, "t-c", code[i:i+end])
			i += end
			tokens++
			continue
		}
		if hashComments && c == '#' && isLineIndentStart(code, i) {
			end := strings.IndexByte(code[i:], '\n')
			if end < 0 {
				end = n - i
			}
			writeToken(buf, "t-c", code[i:i+end])
			i += end
			tokens++
			continue
		}
		if dashComments && c == '-' && i+1 < n && code[i+1] == '-' {
			end := strings.IndexByte(code[i:], '\n')
			if end < 0 {
				end = n - i
			}
			writeToken(buf, "t-c", code[i:i+end])
			i += end
			tokens++
			continue
		}
		// Strings (require same-line closing quote for ' and " so apostrophes / lifetimes never bleed).
		if c == '"' || c == '\'' || c == '`' {
			j := i + 1
			closed := false
			for j < n {
				ch := code[j]
				if ch == '\n' && c != '`' {
					break
				}
				if ch == '\\' && c != '`' && j+1 < n {
					j += 2
					continue
				}
				if ch == c {
					j++
					closed = true
					break
				}
				j++
			}
			if closed {
				writeToken(buf, "t-s", code[i:j])
				i = j
				tokens++
				continue
			}
			buf.WriteByte(c)
			i++
			continue
		}
		// Numbers
		if c >= '0' && c <= '9' {
			j := i + 1
			for j < n && ((code[j] >= '0' && code[j] <= '9') || code[j] == '.' || code[j] == 'x' || (code[j] >= 'a' && code[j] <= 'f') || (code[j] >= 'A' && code[j] <= 'F')) {
				j++
			}
			writeToken(buf, "t-n", code[i:j])
			i = j
			tokens++
			continue
		}
		// Identifiers / keywords / types / function calls
		r, size := utf8.DecodeRuneInString(code[i:])
		if unicode.IsLetter(r) || r == '_' {
			j := i + size
			for j < n {
				nr, ns := utf8.DecodeRuneInString(code[j:])
				if !unicode.IsLetter(nr) && !unicode.IsDigit(nr) && nr != '_' {
					break
				}
				j += ns
			}
			word := code[i:j]
			switch {
			case isCodeKeywordForLang(word, normLang):
				writeToken(buf, "t-k", word)
				tokens++
			case normLang != "" && j < n && code[j] == '(' && normLang != "json" && normLang != "yaml" && normLang != "yml":
				writeToken(buf, "t-f", word)
				tokens++
			case normLang != "" && isCodeTypeToken(word, normLang):
				writeToken(buf, "t-t", word)
				tokens++
			default:
				buf.WriteString(html.EscapeString(word))
			}
			i = j
			continue
		}
		buf.WriteString(html.EscapeString(code[i : i+size]))
		i += size
	}
}

func writeToken(buf *bytes.Buffer, cls, text string) {
	buf.WriteString(`<span class="`)
	buf.WriteString(cls)
	buf.WriteString(`">`)
	buf.WriteString(html.EscapeString(text))
	buf.WriteString(`</span>`)
}

func isCodeTypeToken(word, lang string) bool {
	if lang == "json" || lang == "yaml" || lang == "yml" || lang == "sh" || lang == "bash" || lang == "zsh" || lang == "shell" {
		return false
	}
	switch word {
	case "string", "bool", "byte", "rune", "error", "any", "int", "int8", "int16", "int32", "int64",
		"uint", "uint8", "uint16", "uint32", "uint64", "float32", "float64", "number", "boolean",
		"void", "never", "unknown", "String", "Vec", "Option", "Result", "Promise", "Map", "Set":
		return true
	}
	r, size := utf8.DecodeRuneInString(word)
	if !unicode.IsUpper(r) || size >= len(word) {
		return false
	}
	hasLower := false
	for _, ch := range word[size:] {
		if unicode.IsLower(ch) {
			hasLower = true
			break
		}
	}
	return hasLower
}

func isCodeKeywordForLang(word, lang string) bool {
	switch lang {
	case "json":
		return word == "true" || word == "false" || word == "null"
	case "yaml", "yml":
		return word == "true" || word == "false" || word == "null"
	case "sh", "bash", "zsh", "shell", "console":
		switch word {
		case "if", "then", "else", "elif", "fi", "for", "in", "do", "done", "case", "esac", "while", "export", "return", "local", "function":
			return true
		}
		return false
	case "sql":
		switch strings.ToLower(word) {
		case "select", "from", "where", "insert", "into", "values", "update", "set", "delete", "join", "left", "right", "inner", "on", "group", "by", "order", "limit", "as", "and", "or", "not", "null", "true", "false", "create", "table", "index":
			return true
		}
		return false
	case "py", "python":
		switch word {
		case "def", "class", "return", "if", "elif", "else", "for", "in", "while", "import", "from", "as", "try", "except", "finally", "with", "async", "await", "yield", "pass", "break", "continue", "True", "False", "None", "and", "or", "not", "lambda", "match", "case":
			return true
		}
		return false
	default:
		return isCodeKeyword(word)
	}
}

func isCodeKeyword(word string) bool {
	switch word {
	case "func", "return", "if", "else", "for", "range", "switch", "case", "default",
		"break", "continue", "defer", "go", "select", "chan", "type", "struct",
		"interface", "map", "package", "import", "var", "const", "true", "false", "nil",
		"def", "class", "async", "await", "let", "function", "export", "from", "try", "catch",
		"fn", "pub", "mut", "impl", "match", "where", "enum", "use":
		return true
	default:
		return false
	}
}
