//go:build desktop || desktop_gio

package conversation

import (
	"image/color"
	"strings"
	"unicode"
	"unicode/utf8"

	"gioui.org/font"
	"gioui.org/unit"
	"gioui.org/x/richtext"
)

// TokenType represents a category of code token for syntax highlighting.
type TokenType uint8

const (
	TokenPlain TokenType = iota
	TokenKeyword
	TokenTypeIdent
	TokenString
	TokenComment
	TokenNumber
	TokenOperator
)

// Token represents a highlighted piece of source code text.
type Token struct {
	Type TokenType
	Text string
}

type MarkdownBlockKind uint8

const (
	MarkdownBlockText MarkdownBlockKind = iota
	MarkdownBlockCode
	// MarkdownBlockCallout is a contiguous blockquote group rendered as a
	// primary-tinted callout card in the transcript.
	MarkdownBlockCallout
)

type MarkdownBlock struct {
	Kind MarkdownBlockKind
	Lang string
	Code string
	Text string
}

// SplitMarkdownCodeBlocks partitions a markdown response into text blocks,
// fenced code blocks, and blockquote callouts. Blockquote lines (`> ...`) map
// to the primary-tinted callout card used by long-context responses.
func SplitMarkdownCodeBlocks(source string) []MarkdownBlock {
	lines := strings.Split(source, "\n")
	var blocks []MarkdownBlock
	var currentText []string
	var currentCode []string
	currentLang := ""
	inCode := false
	fenceChar := byte(0)

	flushText := func() {
		if len(currentText) == 0 {
			return
		}
		blocks = append(blocks, MarkdownBlock{
			Kind: MarkdownBlockText,
			Text: strings.Join(currentText, "\n"),
		})
		currentText = nil
	}

	for index := 0; index < len(lines); index++ {
		line := lines[index]
		trimmed := strings.TrimSpace(line)
		if !inCode {
			if strings.HasPrefix(trimmed, "```") || strings.HasPrefix(trimmed, "~~~") {
				inCode = true
				fenceChar = trimmed[0]
				currentLang = strings.TrimSpace(strings.TrimPrefix(strings.TrimPrefix(trimmed, "```"), "~~~"))
				flushText()
				continue
			}
			if calloutLine, ok := markdownBlockquoteLine(line); ok {
				flushText()
				calloutLines := []string{calloutLine}
				for index+1 < len(lines) {
					nextLine, nextOK := markdownBlockquoteLine(lines[index+1])
					if !nextOK {
						break
					}
					index++
					calloutLines = append(calloutLines, nextLine)
				}
				text := strings.TrimSpace(strings.Join(calloutLines, "\n"))
				if text != "" {
					blocks = append(blocks, MarkdownBlock{Kind: MarkdownBlockCallout, Text: text})
				}
				continue
			}
			currentText = append(currentText, line)
		} else {
			if (fenceChar == '`' && strings.HasPrefix(trimmed, "```")) ||
				(fenceChar == '~' && strings.HasPrefix(trimmed, "~~~")) {
				inCode = false
				blocks = append(blocks, MarkdownBlock{
					Kind: MarkdownBlockCode,
					Lang: currentLang,
					Code: strings.Join(currentCode, "\n"),
				})
				currentCode = nil
				currentLang = ""
				fenceChar = 0
				continue
			}
			currentCode = append(currentCode, line)
		}
	}

	if inCode && len(currentCode) > 0 {
		blocks = append(blocks, MarkdownBlock{
			Kind: MarkdownBlockCode,
			Lang: currentLang,
			Code: strings.Join(currentCode, "\n"),
		})
	} else if len(currentText) > 0 {
		blocks = append(blocks, MarkdownBlock{
			Kind: MarkdownBlockText,
			Text: strings.Join(currentText, "\n"),
		})
	}

	return blocks
}

func markdownBlockquoteLine(line string) (string, bool) {
	trimmedLeft := strings.TrimLeft(line, " \t")
	if !strings.HasPrefix(trimmedLeft, ">") {
		return "", false
	}
	content := strings.TrimPrefix(trimmedLeft, ">")
	if strings.HasPrefix(content, " ") {
		content = content[1:]
	}
	return content, true
}

var goKeywords = map[string]bool{
	"break": true, "default": true, "func": true, "interface": true, "select": true,
	"case": true, "defer": true, "go": true, "map": true, "struct": true,
	"chan": true, "else": true, "goto": true, "package": true, "switch": true,
	"const": true, "fallthrough": true, "if": true, "range": true, "type": true,
	"continue": true, "for": true, "import": true, "return": true, "var": true,
	"nil": true, "true": true, "false": true, "iota": true,
}

var goTypes = map[string]bool{
	"string": true, "int": true, "int64": true, "int32": true, "int16": true, "int8": true,
	"uint": true, "uint64": true, "uint32": true, "uint16": true, "uint8": true,
	"uintptr": true, "byte": true, "rune": true, "bool": true,
	"float64": true, "float32": true, "complex64": true, "complex128": true,
	"error": true, "any": true,
}

var rustKeywords = map[string]bool{
	"as": true, "break": true, "const": true, "continue": true, "crate": true,
	"else": true, "enum": true, "extern": true, "false": true, "fn": true,
	"for": true, "if": true, "impl": true, "in": true, "let": true,
	"loop": true, "match": true, "mod": true, "move": true, "mut": true,
	"pub": true, "ref": true, "return": true, "self": true, "Self": true,
	"static": true, "struct": true, "super": true, "trait": true, "true": true,
	"type": true, "unsafe": true, "use": true, "where": true, "while": true,
	"async": true, "await": true, "dyn": true,
}

var rustTypes = map[string]bool{
	"i8": true, "i16": true, "i32": true, "i64": true, "i128": true, "isize": true,
	"u8": true, "u16": true, "u32": true, "u64": true, "u128": true, "usize": true,
	"f32": true, "f64": true, "bool": true, "char": true, "str": true,
	"String": true, "Vec": true, "Option": true, "Some": true, "None": true,
	"Result": true, "Ok": true, "Err": true, "Box": true,
}

var pythonKeywords = map[string]bool{
	"and": true, "as": true, "assert": true, "async": true, "await": true,
	"break": true, "class": true, "continue": true, "def": true, "del": true,
	"elif": true, "else": true, "except": true, "finally": true, "for": true,
	"from": true, "global": true, "if": true, "import": true, "in": true,
	"is": true, "lambda": true, "nonlocal": true, "not": true, "or": true,
	"pass": true, "raise": true, "return": true, "try": true, "while": true,
	"with": true, "yield": true, "True": true, "False": true, "None": true,
}

var pythonTypes = map[string]bool{
	"int": true, "float": true, "str": true, "bool": true, "list": true,
	"dict": true, "set": true, "tuple": true, "bytes": true, "self": true,
}

var tsKeywords = map[string]bool{
	"break": true, "case": true, "catch": true, "class": true, "const": true,
	"continue": true, "debugger": true, "default": true, "delete": true, "do": true,
	"else": true, "export": true, "extends": true, "finally": true, "for": true,
	"function": true, "if": true, "import": true, "in": true, "instanceof": true,
	"new": true, "return": true, "super": true, "switch": true, "this": true,
	"throw": true, "try": true, "typeof": true, "var": true, "void": true,
	"while": true, "with": true, "yield": true, "let": true, "static": true,
	"async": true, "await": true, "true": true, "false": true, "null": true,
	"undefined": true, "from": true, "as": true,
}

var tsTypes = map[string]bool{
	"string": true, "number": true, "boolean": true, "any": true, "void": true,
	"never": true, "unknown": true, "Promise": true, "Array": true, "Record": true,
	"type": true, "interface": true,
}

var bashKeywords = map[string]bool{
	"if": true, "then": true, "else": true, "elif": true, "fi": true,
	"case": true, "esac": true, "for": true, "while": true, "until": true,
	"do": true, "done": true, "in": true, "function": true, "select": true,
	"time": true, "return": true, "exit": true, "echo": true, "local": true,
	"export": true,
}

var jsonKeywords = map[string]bool{
	"true": true, "false": true, "null": true,
}

var sqlKeywords = map[string]bool{
	"select": true, "from": true, "where": true, "insert": true, "into": true,
	"update": true, "delete": true, "create": true, "table": true, "drop": true,
	"alter": true, "join": true, "left": true, "right": true, "inner": true,
	"outer": true, "on": true, "group": true, "by": true, "order": true,
	"asc": true, "desc": true, "limit": true, "offset": true, "and": true,
	"or": true, "not": true, "in": true, "is": true, "null": true, "as": true,
	"having": true, "union": true,
}

func ClassifyWord(word, lang string) TokenType {
	return classifyWordWithLang(word, strings.ToLower(lang))
}

func classifyWordWithLang(word, lowerLang string) TokenType {
	switch lowerLang {
	case "go", "golang":
		if goKeywords[word] {
			return TokenKeyword
		}
		if goTypes[word] {
			return TokenTypeIdent
		}
	case "rust", "rs":
		if rustKeywords[word] {
			return TokenKeyword
		}
		if rustTypes[word] {
			return TokenTypeIdent
		}
	case "python", "py":
		if pythonKeywords[word] {
			return TokenKeyword
		}
		if pythonTypes[word] {
			return TokenTypeIdent
		}
	case "javascript", "js", "typescript", "ts", "jsx", "tsx":
		if tsKeywords[word] {
			return TokenKeyword
		}
		if tsTypes[word] {
			return TokenTypeIdent
		}
	case "bash", "sh", "shell", "zsh":
		if bashKeywords[word] {
			return TokenKeyword
		}
	case "json":
		if jsonKeywords[word] {
			return TokenKeyword
		}
	case "sql":
		if sqlKeywords[strings.ToLower(word)] {
			return TokenKeyword
		}
	default:
		if goKeywords[word] || rustKeywords[word] || pythonKeywords[word] || tsKeywords[word] {
			return TokenKeyword
		}
		if goTypes[word] || rustTypes[word] || pythonTypes[word] || tsTypes[word] {
			return TokenTypeIdent
		}
	}

	return TokenPlain
}

// HasRunePrefix reports whether runes[index:] begins with prefix. Comparing runes
// directly avoids allocating a copy of the remaining line for every token, which
// made comment detection quadratic in the line length.
func HasRunePrefix(runes []rune, index int, prefix []rune) bool {
	if index < 0 || index+len(prefix) > len(runes) {
		return false
	}
	for offset, expected := range prefix {
		if runes[index+offset] != expected {
			return false
		}
	}
	return true
}

// TokenizeLine parses a single line of source code into syntax tokens.
func TokenizeLine(line, lang string) []Token {
	lowerLang := strings.ToLower(lang)
	commentPrefix := "//"
	switch lowerLang {
	case "python", "py", "bash", "sh", "shell", "zsh", "yaml", "yml", "toml", "dockerfile", "ruby", "rb", "perl":
		commentPrefix = "#"
	case "sql":
		commentPrefix = "--"
	}

	tokens := make([]Token, 0, 8)
	idx := 0
	n := len(line)
	for idx < n {
		if line[idx] < utf8.RuneSelf {
			if line[idx] == ' ' || line[idx] == '\t' || line[idx] == '\r' || line[idx] == '\n' || line[idx] == '\v' || line[idx] == '\f' {
				start := idx
				for idx < n {
					c := line[idx]
					if c == ' ' || c == '\t' || c == '\r' || c == '\n' || c == '\v' || c == '\f' {
						idx++
						continue
					}
					if c < utf8.RuneSelf {
						break
					}
					r, size := utf8.DecodeRuneInString(line[idx:])
					if !unicode.IsSpace(r) {
						break
					}
					idx += size
				}
				tokens = append(tokens, Token{Type: TokenPlain, Text: line[start:idx]})
				continue
			}
		}
		r, size := utf8.DecodeRuneInString(line[idx:])
		if unicode.IsSpace(r) {
			start := idx
			for idx < n {
				next, nextSize := utf8.DecodeRuneInString(line[idx:])
				if !unicode.IsSpace(next) {
					break
				}
				idx += nextSize
			}
			tokens = append(tokens, Token{Type: TokenPlain, Text: line[start:idx]})
			continue
		}

		if strings.HasPrefix(line[idx:], commentPrefix) {
			tokens = append(tokens, Token{Type: TokenComment, Text: line[idx:]})
			break
		}

		if line[idx] == '"' || line[idx] == '\'' || line[idx] == '`' {
			quote := line[idx]
			start := idx
			idx++
			for idx < n {
				if line[idx] == '\\' && quote != '`' && idx+1 < n {
					idx += 2
					continue
				}
				if line[idx] == quote {
					idx++
					break
				}
				idx++
			}
			tokens = append(tokens, Token{Type: TokenString, Text: line[start:idx]})
			continue
		}

		nextAfter := byte(0)
		if idx+1 < n {
			nextAfter = line[idx+1]
		}
		if unicode.IsDigit(r) || (r == '.' && unicode.IsDigit(rune(nextAfter))) {
			start := idx
			if r == '0' && idx+1 < n && (line[idx+1] == 'x' || line[idx+1] == 'X') {
				idx += 2
				for idx < n {
					c := line[idx]
					if (c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F') || c == '_' {
						idx++
						continue
					}
					break
				}
			} else {
				for idx < n {
					c := line[idx]
					if c >= utf8.RuneSelf {
						rr, rrSize := utf8.DecodeRuneInString(line[idx:])
						if !unicode.IsDigit(rr) {
							break
						}
						idx += rrSize
						continue
					}
					if (c >= '0' && c <= '9') || c == '.' || c == '_' || c == 'e' || c == 'E' {
						idx++
						continue
					}
					if (c == '+' || c == '-') && idx > 0 && (line[idx-1] == 'e' || line[idx-1] == 'E') {
						idx++
						continue
					}
					break
				}
			}
			tokens = append(tokens, Token{Type: TokenNumber, Text: line[start:idx]})
			continue
		}

		if unicode.IsLetter(r) || r == '_' {
			start := idx
			idx += size
			for idx < n {
				next, nextSize := utf8.DecodeRuneInString(line[idx:])
				if !unicode.IsLetter(next) && !unicode.IsDigit(next) && next != '_' {
					break
				}
				idx += nextSize
			}
			word := line[start:idx]
			tokenType := classifyWordWithLang(word, lowerLang)
			tokens = append(tokens, Token{Type: tokenType, Text: word})
			continue
		}

		if idx+1 < n {
			two := line[idx : idx+2]
			switch two {
			case ":=", "==", "!=", "<=", ">=", "&&", "||", "->", "=>", "+=", "-=", "*=", "/=", "::", "??":
				tokens = append(tokens, Token{Type: TokenOperator, Text: two})
				idx += 2
				continue
			}
		}

		tokens = append(tokens, Token{Type: TokenPlain, Text: line[idx : idx+size]})
		idx += size
	}

	return tokens
}

// TokenizeCode splits code into lines and tokenizes each line.
func TokenizeCode(code, lang string) [][]Token {
	lines := strings.Split(code, "\n")
	result := make([][]Token, len(lines))
	for i, line := range lines {
		result[i] = TokenizeLine(line, lang)
	}
	return result
}

// SyntaxTheme defines fonts and colors for syntax highlighting.
type SyntaxTheme struct {
	Font      font.Font
	FontSize  unit.Sp
	Plain     color.NRGBA
	Keyword   color.NRGBA
	TypeIdent color.NRGBA
	String    color.NRGBA
	Comment   color.NRGBA
	Number    color.NRGBA
	Operator  color.NRGBA
}

func (st SyntaxTheme) TokenColor(kind TokenType) color.NRGBA {
	switch kind {
	case TokenKeyword:
		return st.Keyword
	case TokenTypeIdent:
		return st.TypeIdent
	case TokenString:
		return st.String
	case TokenComment:
		return st.Comment
	case TokenNumber:
		return st.Number
	case TokenOperator:
		return st.Operator
	default:
		return st.Plain
	}
}

// HighlightCodeSpans converts source code into syntax-highlighted richtext spans.
func HighlightCodeSpans(st SyntaxTheme, lang, code string) []richtext.SpanStyle {
	tokensByLine := TokenizeCode(code, lang)
	var spans []richtext.SpanStyle
	for lineIdx, lineTokens := range tokensByLine {
		if lineIdx > 0 {
			spans = append(spans, richtext.SpanStyle{
				Font:    st.Font,
				Size:    st.FontSize,
				Color:   st.Plain,
				Content: "\n",
			})
		}
		for _, tok := range lineTokens {
			c := st.TokenColor(tok.Type)
			content := strings.ReplaceAll(tok.Text, "\t", "    ")
			spans = append(spans, richtext.SpanStyle{
				Font:    st.Font,
				Size:    st.FontSize,
				Color:   c,
				Content: content,
			})
		}
	}
	return spans
}
