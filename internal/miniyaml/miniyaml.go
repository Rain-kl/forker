// Package miniyaml provides a small, pure-stdlib YAML subset parser for
// Forker .fork/ configuration files (manifest.yaml, ledger.yaml, gates.yaml).
//
// It intentionally rejects unsupported advanced YAML constructs (anchors `&`,
// aliases `*`, explicit tags `!`, tab indentation) with a descriptive error
// rather than silently mis-parsing.
package miniyaml

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

type token struct {
	lineNo int
	indent int
	text   string
}

var (
	keyValRe = regexp.MustCompile(`^([A-Za-z0-9_.\-/]+)\s*:(?:\s+(.*)|\s*)$`)
	intRe    = regexp.MustCompile(`^-?\d+$`)
	floatRe  = regexp.MustCompile(`^-?\d+\.\d+$`)
)

// Parse parses a YAML subset document into map[string]any, []any, or scalar values.
func Parse(src string) (any, error) {
	// Normalize CRLF -> LF
	src = strings.ReplaceAll(src, "\r\n", "\n")
	rawLines := strings.Split(src, "\n")
	tokens := make([]token, 0, len(rawLines))
	for i, raw := range rawLines {
		lineNo := i + 1
		// Reject tabs in leading indentation
		for _, r := range raw {
			if r == ' ' {
				continue
			}
			if r == '\t' {
				return nil, fmt.Errorf("第 %d 行: 缩进不支持 Tab，请改用空格", lineNo)
			}
			break
		}
		stripped := stripComment(raw)
		trimmed := strings.TrimSpace(stripped)
		if trimmed == "" || trimmed == "---" {
			continue
		}
		if trimmed == "..." {
			break
		}
		indent := len(stripped) - len(strings.TrimLeft(stripped, " "))
		tokens = append(tokens, token{lineNo: lineNo, indent: indent, text: strings.TrimLeft(stripped, " ")})
	}
	if len(tokens) == 0 {
		return nil, nil
	}
	p := &parser{tokens: tokens, rawLines: rawLines}
	val, err := p.parseNode(tokens[0].indent)
	if err != nil {
		return nil, err
	}
	if p.pos < len(p.tokens) {
		tk := p.tokens[p.pos]
		return nil, fmt.Errorf("第 %d 行: 意外内容 %q", tk.lineNo, tk.text)
	}
	return val, nil
}

type parser struct {
	tokens   []token
	rawLines []string
	pos      int
}

func (p *parser) parseNode(expectedIndent int) (any, error) {
	tk := p.tokens[p.pos]
	if tk.indent != expectedIndent {
		return nil, fmt.Errorf("第 %d 行: 缩进错误（期望 %d，实际 %d）", tk.lineNo, expectedIndent, tk.indent)
	}
	if tk.text == "-" || strings.HasPrefix(tk.text, "- ") {
		return p.parseSeq(expectedIndent)
	}
	return p.parseMap(expectedIndent)
}

func (p *parser) parseSeq(seqIndent int) ([]any, error) {
	items := []any{}
	for p.pos < len(p.tokens) {
		tk := p.tokens[p.pos]
		if tk.indent < seqIndent {
			break
		}
		if tk.indent > seqIndent {
			return nil, fmt.Errorf("第 %d 行: 列表项缩进异常", tk.lineNo)
		}
		if tk.text != "-" && !strings.HasPrefix(tk.text, "- ") {
			break
		}

		rest := ""
		if strings.HasPrefix(tk.text, "- ") {
			rest = strings.TrimLeft(tk.text[1:], " ")
		}
		p.pos++

		if rest == "" {
			if p.pos < len(p.tokens) && p.tokens[p.pos].indent > seqIndent {
				child, err := p.parseNode(p.tokens[p.pos].indent)
				if err != nil {
					return nil, err
				}
				items = append(items, child)
			} else {
				items = append(items, nil)
			}
			continue
		}

		if isBlockScalar(rest) {
			items = append(items, p.parseBlockScalar(rest, seqIndent, tk.lineNo))
			continue
		}

		if !strings.HasPrefix(rest, `"`) && !strings.HasPrefix(rest, `'`) {
			if m := keyValRe.FindStringSubmatch(rest); m != nil {
				offset := len(tk.text) - len(rest)
				itemIndent := seqIndent + offset
				key := m[1]
				rawVal := strings.TrimSpace(m[2])
				obj := map[string]any{}

				val, err := p.parseValue(rawVal, itemIndent, tk.lineNo)
				if err != nil {
					return nil, err
				}
				obj[key] = val

				if p.pos < len(p.tokens) && p.tokens[p.pos].indent == itemIndent {
					more, err := p.parseMap(itemIndent)
					if err != nil {
						return nil, err
					}
					for k, v := range more {
						if k == key {
							return nil, fmt.Errorf("第 %d 行的列表项含重复字段 %q", tk.lineNo, k)
						}
						obj[k] = v
					}
				}
				items = append(items, obj)
				continue
			}
		}

		val, err := parseScalar(rest, tk.lineNo)
		if err != nil {
			return nil, err
		}
		items = append(items, val)
	}
	return items, nil
}

func (p *parser) parseMap(mapIndent int) (map[string]any, error) {
	obj := map[string]any{}
	for p.pos < len(p.tokens) {
		tk := p.tokens[p.pos]
		if tk.indent < mapIndent {
			break
		}
		if tk.indent > mapIndent {
			return nil, fmt.Errorf("第 %d 行: 映射缩进异常", tk.lineNo)
		}
		if tk.text == "-" || strings.HasPrefix(tk.text, "- ") {
			break
		}

		m := keyValRe.FindStringSubmatch(tk.text)
		if m == nil {
			return nil, fmt.Errorf("第 %d 行: 无法解析映射项 %q", tk.lineNo, tk.text)
		}
		key := m[1]
		if _, exists := obj[key]; exists {
			return nil, fmt.Errorf("第 %d 行: 重复字段 %q", tk.lineNo, key)
		}
		rawVal := strings.TrimSpace(m[2])
		p.pos++

		val, err := p.parseValue(rawVal, mapIndent, tk.lineNo)
		if err != nil {
			return nil, err
		}
		obj[key] = val
	}
	return obj, nil
}

func (p *parser) parseValue(rawVal string, parentIndent, lineNo int) (any, error) {
	if rawVal == "" {
		if p.pos < len(p.tokens) && p.tokens[p.pos].indent > parentIndent {
			return p.parseNode(p.tokens[p.pos].indent)
		}
		return nil, nil
	}
	if isBlockScalar(rawVal) {
		return p.parseBlockScalar(rawVal, parentIndent, lineNo), nil
	}
	return parseScalar(rawVal, lineNo)
}

func (p *parser) parseBlockScalar(style string, parentIndent, headerLineNo int) string {
	fold := strings.HasPrefix(style, ">")
	chomp := "clip"
	if strings.HasSuffix(style, "-") {
		chomp = "strip"
	} else if strings.HasSuffix(style, "+") {
		chomp = "keep"
	}

	var collected []string
	blockIndent := -1
	nextIdx := headerLineNo // 0-based index right after header line
	for nextIdx < len(p.rawLines) {
		rl := p.rawLines[nextIdx]
		if strings.TrimSpace(rl) == "" {
			if blockIndent >= 0 {
				collected = append(collected, "")
			}
			nextIdx++
			continue
		}
		ind := len(rl) - len(strings.TrimLeft(rl, " "))
		if ind <= parentIndent {
			break
		}
		if blockIndent < 0 {
			blockIndent = ind
		}
		if len(rl) >= blockIndent {
			collected = append(collected, rl[blockIndent:])
		} else {
			collected = append(collected, "")
		}
		nextIdx++
	}

	for p.pos < len(p.tokens) && p.tokens[p.pos].lineNo <= nextIdx {
		p.pos++
	}

	trailingEmpties := 0
	for len(collected) > 0 && collected[len(collected)-1] == "" {
		collected = collected[:len(collected)-1]
		trailingEmpties++
	}

	var body string
	if fold {
		var b strings.Builder
		for i, line := range collected {
			if line == "" {
				b.WriteByte('\n')
			} else if i > 0 && collected[i-1] != "" {
				b.WriteByte(' ')
				b.WriteString(line)
			} else {
				b.WriteString(line)
			}
		}
		body = b.String()
	} else {
		body = strings.Join(collected, "\n")
	}

	if body == "" && chomp != "keep" {
		return ""
	}
	switch chomp {
	case "strip":
		return body
	case "keep":
		return body + strings.Repeat("\n", trailingEmpties+1)
	default:
		return body + "\n"
	}
}

func isBlockScalar(s string) bool {
	switch s {
	case ">", "|", ">-", "|-", ">+", "|+":
		return true
	default:
		return false
	}
}

func stripComment(line string) string {
	inSingle := false
	inDouble := false
	escaped := false
	for i := 0; i < len(line); i++ {
		ch := line[i]
		if escaped {
			escaped = false
			continue
		}
		if inDouble && ch == '\\' {
			escaped = true
			continue
		}
		if ch == '\'' && !inDouble {
			inSingle = !inSingle
		} else if ch == '"' && !inSingle {
			inDouble = !inDouble
		} else if ch == '#' && !inSingle && !inDouble {
			if i == 0 || line[i-1] == ' ' || line[i-1] == '\t' {
				return strings.TrimRight(line[:i], " \t")
			}
		}
	}
	return strings.TrimRight(line, " \t")
}

func parseScalar(raw string, lineNo int) (any, error) {
	s := strings.TrimSpace(raw)
	switch s {
	case "", "null", "Null", "NULL", "~":
		return nil, nil
	case "true", "True", "TRUE":
		return true, nil
	case "false", "False", "FALSE":
		return false, nil
	case "[]":
		return []any{}, nil
	case "{}":
		return map[string]any{}, nil
	}
	if strings.HasPrefix(s, "&") || strings.HasPrefix(s, "*") || strings.HasPrefix(s, "!") {
		return nil, fmt.Errorf("第 %d 行: 暂不支持 YAML 高级语法 %q", lineNo, s)
	}
	if strings.HasPrefix(s, "[") && strings.HasSuffix(s, "]") {
		return parseInlineList(s[1:len(s)-1], lineNo)
	}
	if len(s) >= 2 && s[0] == '\'' && s[len(s)-1] == '\'' {
		return strings.ReplaceAll(s[1:len(s)-1], "''", "'"), nil
	}
	if len(s) >= 2 && s[0] == '"' && s[len(s)-1] == '"' {
		inner := s[1 : len(s)-1]
		r := strings.NewReplacer(
			`\\`, "\x00",
			`\"`, `"`,
			`\n`, "\n",
			`\t`, "\t",
			`\r`, "\r",
		)
		return strings.ReplaceAll(r.Replace(inner), "\x00", `\`), nil
	}
	if intRe.MatchString(s) {
		n, err := strconv.ParseInt(s, 10, 64)
		if err == nil {
			return n, nil
		}
	}
	if floatRe.MatchString(s) {
		f, err := strconv.ParseFloat(s, 64)
		if err == nil {
			return f, nil
		}
	}
	return s, nil
}

func parseInlineList(inner string, lineNo int) ([]any, error) {
	items := []any{}
	var buf strings.Builder
	inSingle := false
	inDouble := false
	escaped := false

	flush := func() error {
		tok := strings.TrimSpace(buf.String())
		buf.Reset()
		if tok == "" {
			return nil
		}
		v, err := parseScalar(tok, lineNo)
		if err != nil {
			return err
		}
		items = append(items, v)
		return nil
	}

	for i := 0; i < len(inner); i++ {
		ch := inner[i]
		if escaped {
			buf.WriteByte(ch)
			escaped = false
			continue
		}
		if inDouble && ch == '\\' {
			buf.WriteByte(ch)
			escaped = true
			continue
		}
		if ch == '\'' && !inDouble {
			inSingle = !inSingle
			buf.WriteByte(ch)
		} else if ch == '"' && !inSingle {
			inDouble = !inDouble
			buf.WriteByte(ch)
		} else if ch == ',' && !inSingle && !inDouble {
			if err := flush(); err != nil {
				return nil, err
			}
		} else {
			buf.WriteByte(ch)
		}
	}
	if err := flush(); err != nil {
		return nil, err
	}
	return items, nil
}
