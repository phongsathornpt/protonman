//go:build desktop_wails

package wailsdesktop

import (
	"html"
	"strings"

	"github.com/phongsathornpt/protonman/apps/desktop/internal/terminalservice"
)

func isUnifiedDiff(text string) bool {
	return strings.HasPrefix(text, "@@ ") || strings.Contains(text, "\n@@ ") || strings.HasPrefix(text, "diff --git ") || strings.HasPrefix(text, "--- ")
}

func renderDiffHTML(source string) string {
	buf := acquireBuffer()
	defer releaseBuffer(buf)
	buf.WriteString(`<pre class="diff-view" tabindex="0" role="region" aria-label="Diff"><span class="diff-inner">`)
	rest := source
	rendered := 0
	omitted := 0
	for {
		line, next, ok := strings.Cut(rest, "\n")
		if !ok && line == "" {
			break
		}
		cls := "diff-ctx"
		switch {
		case strings.HasPrefix(line, "diff --git "), strings.HasPrefix(line, "index "), strings.HasPrefix(line, "--- "), strings.HasPrefix(line, "+++ "):
			cls = "diff-hdr"
		case strings.HasPrefix(line, "@@"):
			cls = "diff-hunk"
		case strings.HasPrefix(line, "+"):
			cls = "diff-add"
		case strings.HasPrefix(line, "-"):
			cls = "diff-del"
		}
		buf.WriteString(`<span class="diff-row `)
		buf.WriteString(cls)
		buf.WriteString(`">`)
		buf.WriteString(html.EscapeString(line))
		buf.WriteString("\n</span>")
		rendered++
		if !ok {
			break
		}
		if rendered >= maxDiffDisplayLines {
			if next != "" {
				omitted = 1 + strings.Count(next, "\n")
			}
			break
		}
		rest = next
	}
	if omitted > 0 {
		buf.WriteString(`<span class="diff-row diff-hdr">... `)
		buf.WriteString(itoa(omitted))
		buf.WriteString(` more lines omitted</span>`)
	}
	buf.WriteString(`</span></pre>`)
	return buf.String()
}

func terminalScreenToText(screen terminalservice.TerminalScreen, maxLines int) string {
	if maxLines <= 0 {
		maxLines = maxTerminalDisplayLines
	}
	total := len(screen.Scrollback) + len(screen.Viewport)
	if total == 0 {
		return ""
	}
	start := max(0, total-maxLines)
	buf := acquireBuffer()
	defer releaseBuffer(buf)
	for idx := start; idx < total; idx++ {
		var row []terminalservice.TerminalCell
		if idx < len(screen.Scrollback) {
			row = screen.Scrollback[idx]
		} else {
			row = screen.Viewport[idx-len(screen.Scrollback)]
		}
		lineStart := buf.Len()
		for _, cell := range row {
			if cell.Wide == 2 {
				continue
			}
			if cell.Text == "" {
				buf.WriteByte(' ')
			} else {
				buf.WriteString(cell.Text)
			}
		}
		// Trim trailing spaces to keep DOM text compact.
		b := buf.Bytes()
		end := len(b)
		for end > lineStart && b[end-1] == ' ' {
			end--
		}
		buf.Truncate(end)
		if idx+1 < total {
			buf.WriteByte('\n')
		}
	}
	return buf.String()
}

// terminalScreenToHTML renders a bounded tail of terminalservice.TerminalScreen into safe
// escaped HTML with run-length coalesced SGR color spans (0 KB JS).
func terminalScreenToHTML(screen terminalservice.TerminalScreen, maxLines int) string {
	if maxLines <= 0 {
		maxLines = maxTerminalDisplayLines
	}
	total := len(screen.Scrollback) + len(screen.Viewport)
	if total == 0 {
		return ""
	}
	start := max(0, total-maxLines)
	buf := acquireBuffer()
	defer releaseBuffer(buf)

	var prevStyle terminalservice.TerminalStyle
	var prevCursor bool
	var cachedClass, cachedInline string
	for idx := start; idx < total; idx++ {
		var row []terminalservice.TerminalCell
		inViewport := idx >= len(screen.Scrollback)
		vpRow := idx - len(screen.Scrollback)
		if !inViewport {
			row = screen.Scrollback[idx]
		} else {
			row = screen.Viewport[vpRow]
		}
		cursorRow := screen.CursorVisible && inViewport && vpRow == screen.CursorY
		// Find last non-empty visible cell so trailing blanks are trimmed cleanly.
		last := len(row) - 1
		for last >= 0 {
			c := row[last]
			if c.Wide == 2 || (c.Text != "" && c.Text != " ") || c.Style.BG.Kind != terminalservice.TerminalColorDefault {
				break
			}
			last--
		}
		if cursorRow && screen.CursorX > last {
			last = screen.CursorX
		}
		var openClass, openInline string
		hasSpan := false
		for ci := 0; ci <= last; ci++ {
			var cell terminalservice.TerminalCell
			if ci < len(row) {
				cell = row[ci]
			}
			if cell.Wide == 2 {
				continue
			}
			isCursor := cursorRow && ci == screen.CursorX
			if ci == 0 || cell.Style != prevStyle || isCursor != prevCursor {
				cachedClass, cachedInline = terminalStyleAttrs(cell.Style)
				if isCursor {
					if cachedClass != "" {
						cachedClass += " t-cur"
					} else {
						cachedClass = "t-cur"
					}
				}
				prevStyle = cell.Style
				prevCursor = isCursor
			}
			cls, inline := cachedClass, cachedInline
			if cls != openClass || inline != openInline {
				if hasSpan {
					buf.WriteString("</span>")
					hasSpan = false
				}
				if cls != "" || inline != "" {
					buf.WriteString("<span")
					if cls != "" {
						buf.WriteString(` class="`)
						buf.WriteString(cls)
						buf.WriteByte('"')
					}
					if inline != "" {
						buf.WriteString(` style="`)
						buf.WriteString(inline)
						buf.WriteByte('"')
					}
					buf.WriteByte('>')
					hasSpan = true
				}
				openClass, openInline = cls, inline
			}
			if cell.Text == "" {
				buf.WriteByte(' ')
			} else {
				buf.WriteString(html.EscapeString(cell.Text))
			}
		}
		if hasSpan {
			buf.WriteString("</span>")
		}
		if idx+1 < total {
			buf.WriteByte('\n')
		}
	}
	return buf.String()
}

func terminalStyleAttrs(st terminalservice.TerminalStyle) (string, string) {
	var classes []string
	var inline []string
	fg := st.FG
	bg := st.BG
	if st.Reverse {
		if fg.Kind == terminalservice.TerminalColorDefault && bg.Kind == terminalservice.TerminalColorDefault {
			classes = append(classes, "t-rev")
		} else {
			fg, bg = bg, fg
		}
	}
	switch fg.Kind {
	case terminalservice.TerminalColorIndex:
		if fg.Index < 16 {
			classes = append(classes, "tf-"+itoa(int(fg.Index)))
		}
	case terminalservice.TerminalColorRGB:
		inline = append(inline, "color:rgb("+itoa(int(fg.R))+","+itoa(int(fg.G))+","+itoa(int(fg.B))+")")
	}
	switch bg.Kind {
	case terminalservice.TerminalColorIndex:
		if bg.Index < 16 {
			classes = append(classes, "tb-"+itoa(int(bg.Index)))
		}
	case terminalservice.TerminalColorRGB:
		inline = append(inline, "background:rgb("+itoa(int(bg.R))+","+itoa(int(bg.G))+","+itoa(int(bg.B))+")")
	}
	if st.Bold {
		classes = append(classes, "t-bold")
	}
	if st.Dim {
		classes = append(classes, "t-dim")
	}
	if st.Italic {
		classes = append(classes, "t-it")
	}
	if st.Underline {
		classes = append(classes, "t-ul")
	}
	return strings.Join(classes, " "), strings.Join(inline, ";")
}
