package main

import "fmt"

// Lexer turns Lua source into tokens.  It mirrors llex.c: one-character
// lookahead is enough for the parser, which keeps the current token plus the
// one returned by Peek.
type Lexer struct {
	name     string
	src      []byte
	pos      int
	line     int
	peeked   *Token
	strStart int
}

func NewLexer(chunkName string, src []byte) *Lexer {
	return &Lexer{name: chunkName, src: src, line: 1}
}

func (l *Lexer) Peek() Token {
	if l.peeked == nil {
		t := l.scan()
		l.peeked = &t
	}
	return *l.peeked
}

func (l *Lexer) Next() Token {
	if l.peeked != nil {
		t := *l.peeked
		l.peeked = nil
		return t
	}
	return l.scan()
}

func (l *Lexer) lexError(line int, format string, args ...any) {
	msg := fmt.Sprintf(format, args...)
	panic(&LuaError{Value: fmt.Sprintf("%s:%d: %s", chunkID(l.name), line, msg)})
}

func isNewlineByte(c byte) bool { return c == '\n' || c == '\r' }

// newline consumes one line break (\n, \r, \r\n or \n\r) and bumps the counter.
func (l *Lexer) newline() {
	c := l.src[l.pos]
	l.pos++
	if l.pos < len(l.src) {
		n := l.src[l.pos]
		if (n == '\n' || n == '\r') && n != c {
			l.pos++
		}
	}
	l.line++
}

func (l *Lexer) scan() Token {
	l.skipSpace()
	line := l.line
	if l.pos >= len(l.src) {
		return Token{Kind: TKEOF, Line: line, Text: "<eof>"}
	}
	c := l.src[l.pos]
	switch {
	case isDigit(c) || (c == '.' && l.pos+1 < len(l.src) && isDigit(l.src[l.pos+1])):
		return l.readNumber(line)
	case isAlpha(c) || c == '_':
		return l.readName(line)
	case c == '"' || c == '\'':
		return l.readShortString(c, line)
	case c == '[':
		sep := l.longBracketSep()
		if sep == 0 {
			l.lexError(line, "invalid long string delimiter")
		}
		if sep >= 2 {
			start := l.pos
			str := l.readLongString(sep, false, line)
			return Token{Kind: TKString, Line: l.line, S: str, Text: str, Raw: string(l.src[start:l.pos])}
		}
		l.pos++
		return Token{Kind: TKLBracket, Line: line, Text: "["}
	}
	return l.readSymbol(line)
}

func (l *Lexer) skipSpace() {
	for l.pos < len(l.src) {
		c := l.src[l.pos]
		if isNewlineByte(c) {
			l.newline()
			continue
		}
		if c == ' ' || c == '\t' || c == '\v' || c == '\f' {
			l.pos++
			continue
		}
		if c == '-' && l.pos+1 < len(l.src) && l.src[l.pos+1] == '-' {
			l.pos += 2
			if l.pos < len(l.src) && l.src[l.pos] == '[' {
				if sep := l.longBracketSep(); sep >= 2 {
					l.readLongString(sep, true, l.line)
					continue
				}
			}
			for l.pos < len(l.src) && !isNewlineByte(l.src[l.pos]) {
				l.pos++
			}
			continue
		}
		break
	}
}

// longBracketSep looks at l.src[l.pos] == '[' and returns 1 for a plain '[',
// 0 for a malformed long-bracket opener ("[=" without second bracket), and
// level+2 for a valid long bracket.
func (l *Lexer) longBracketSep() int {
	i := l.pos + 1
	count := 0
	for i < len(l.src) && l.src[i] == '=' {
		count++
		i++
	}
	if i < len(l.src) && l.src[i] == '[' {
		return count + 2
	}
	if count == 0 {
		return 1
	}
	return 0
}

// readLongString consumes a long string/comment; sep is level+2.  The result
// excludes the delimiters and normalizes line breaks to '\n'.
func (l *Lexer) readLongString(sep int, isComment bool, startLine int) string {
	l.pos++ // '['
	for l.pos < len(l.src) && l.src[l.pos] == '=' {
		l.pos++
	}
	l.pos++ // '['
	if l.pos < len(l.src) && isNewlineByte(l.src[l.pos]) {
		l.newline() // Lua skips a first newline right after the opener
	}
	var buf []byte
	for {
		if l.pos >= len(l.src) {
			what := "string"
			if isComment {
				what = "comment"
			}
			l.lexError(l.line, "unfinished long %s (starting at line %d) near <eof>", what, startLine)
		}
		c := l.src[l.pos]
		if c == ']' {
			i := l.pos + 1
			cnt := 0
			for i < len(l.src) && l.src[i] == '=' {
				cnt++
				i++
			}
			if cnt+2 == sep && i < len(l.src) && l.src[i] == ']' {
				l.pos = i + 1
				return string(buf)
			}
			buf = append(buf, c)
			l.pos++
			continue
		}
		if isNewlineByte(c) {
			l.newline()
			buf = append(buf, '\n')
			continue
		}
		buf = append(buf, c)
		l.pos++
	}
}

// stringErr reports an error inside a short string, including the raw
// source text as Lua does ("... near '<buffer>'").
func (l *Lexer) stringErr(msg string, line int) {
	end := l.pos + 1
	if end > len(l.src) {
		end = len(l.src)
	}
	raw := string(l.src[l.strStart:end])
	l.lexError(line, "%s near '%s'", msg, raw)
}

func (l *Lexer) readShortString(quote byte, startLine int) Token {
	l.strStart = l.pos
	l.pos++ // opening quote
	var buf []byte
	for {
		if l.pos >= len(l.src) {
			l.lexError(l.line, "unfinished string near <eof>")
		}
		c := l.src[l.pos]
		if c == quote {
			l.pos++
			break
		}
		if isNewlineByte(c) {
			l.lexError(l.line, "unfinished string near '%c'", quote)
		}
		if c == '\\' {
			l.pos++
			l.readEscape(&buf)
			continue
		}
		buf = append(buf, c)
		l.pos++
	}
	_ = startLine
	return Token{Kind: TKString, Line: l.line, S: string(buf), Text: string(buf), Raw: string(l.src[l.strStart:l.pos])}
}

func (l *Lexer) readEscape(buf *[]byte) {
	if l.pos >= len(l.src) {
		l.lexError(l.line, "unfinished string near <eof>")
	}
	c := l.src[l.pos]
	switch c {
	case 'a':
		*buf = append(*buf, '\a')
		l.pos++
	case 'b':
		*buf = append(*buf, '\b')
		l.pos++
	case 'f':
		*buf = append(*buf, '\f')
		l.pos++
	case 'n':
		*buf = append(*buf, '\n')
		l.pos++
	case 'r':
		*buf = append(*buf, '\r')
		l.pos++
	case 't':
		*buf = append(*buf, '\t')
		l.pos++
	case 'v':
		*buf = append(*buf, '\v')
		l.pos++
	case '\\', '"', '\'':
		*buf = append(*buf, c)
		l.pos++
	case '\n', '\r':
		l.newline()
		*buf = append(*buf, '\n')
	case 'x':
		l.pos++
		h1 := l.readHexDigit()
		h2 := l.readHexDigit()
		*buf = append(*buf, byte(h1<<4|h2))
	case 'u':
		l.pos++
		if l.pos >= len(l.src) || l.src[l.pos] != '{' {
			l.stringErr("missing '{' in \\u{xxxx}", l.line)
		}
		l.pos++
		var r uint32
		nd := 0
		for l.pos < len(l.src) && isHexDigit(l.src[l.pos]) {
			if r > 0x7FFFFFFF>>4 {
				l.stringErr("UTF-8 value too large", l.line)
			}
			r = r<<4 | uint32(hexValue(l.src[l.pos]))
			l.pos++
			nd++
		}
		if nd == 0 {
			l.stringErr("hexadecimal digit expected", l.line)
		}
		if l.pos >= len(l.src) || l.src[l.pos] != '}' {
			l.stringErr("missing '}' in \\u{xxxx}", l.line)
		}
		l.pos++
		*buf = append(*buf, utf8Encode(r)...)
	case 'z':
		l.pos++
		for l.pos < len(l.src) {
			if isNewlineByte(l.src[l.pos]) {
				l.newline()
			} else if isSpaceByte(l.src[l.pos]) {
				l.pos++
			} else {
				break
			}
		}
	case '0', '1', '2', '3', '4', '5', '6', '7', '8', '9':
		r := 0
		n := 0
		for n < 3 && l.pos < len(l.src) && isDigit(l.src[l.pos]) {
			r = r*10 + int(l.src[l.pos]-'0')
			l.pos++
			n++
		}
		if r > 255 {
			l.stringErr("decimal escape too large", l.line)
		}
		*buf = append(*buf, byte(r))
	default:
		l.stringErr(fmt.Sprintf("invalid escape sequence '\\%c'", c), l.line)
	}
}

func (l *Lexer) readHexDigit() int {
	if l.pos >= len(l.src) || !isHexDigit(l.src[l.pos]) {
		l.stringErr("hexadecimal digit expected", l.line)
	}
	v := int(hexValue(l.src[l.pos]))
	l.pos++
	return v
}

// utf8Encode encodes a code point the way luaO_utf8esc does (up to 6 bytes,
// allowing values beyond the Unicode range as Lua does).
func utf8Encode(x uint32) []byte {
	if x < 0x80 {
		return []byte{byte(x)}
	}
	var tmp [6]byte
	n := 1
	mfb := uint32(0x3f)
	for {
		tmp[6-n] = 0x80 | byte(x&0x3f)
		n++
		x >>= 6
		mfb >>= 1
		if x <= mfb {
			break
		}
	}
	tmp[6-n] = byte(^mfb<<1) | byte(x)
	return append([]byte(nil), tmp[6-n:]...)
}

func (l *Lexer) readName(line int) Token {
	start := l.pos
	l.pos++
	for l.pos < len(l.src) {
		c := l.src[l.pos]
		if isAlpha(c) || isDigit(c) || c == '_' {
			l.pos++
			continue
		}
		break
	}
	name := string(l.src[start:l.pos])
	if k, ok := keywords[name]; ok {
		return Token{Kind: k, Line: line, Text: name}
	}
	return Token{Kind: TKName, Line: line, Text: name, S: name}
}

func isAlpha(c byte) bool {
	return (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || c == '_'
}

func (l *Lexer) readNumber(line int) Token {
	start := l.pos
	hex := false
	if l.src[l.pos] == '0' && l.pos+1 < len(l.src) &&
		(l.src[l.pos+1] == 'x' || l.src[l.pos+1] == 'X') {
		hex = true
		l.pos += 2
	}
	var expo byte = 'e'
	if hex {
		expo = 'p'
	}
	for l.pos < len(l.src) {
		c := l.src[l.pos]
		if c == expo || c == expo-32 { // e/E or p/P
			l.pos++
			if l.pos < len(l.src) && (l.src[l.pos] == '+' || l.src[l.pos] == '-') {
				l.pos++
			}
			continue
		}
		if isHexDigit(c) || c == '.' {
			l.pos++
			continue
		}
		break
	}
	if l.pos < len(l.src) && isAlpha(l.src[l.pos]) {
		l.pos++ // force the error message to show the offending letter
	}
	text := string(l.src[start:l.pos])
	v, ok := parseNumber(text)
	if !ok {
		l.lexError(line, "malformed number near '%s'", text)
	}
	kind := TKFloat
	if _, isInt := v.(int64); isInt {
		kind = TKInt
	}
	return Token{Kind: kind, Line: line, Text: text, N: v}
}

func (l *Lexer) readSymbol(line int) Token {
	c := l.src[l.pos]
	two := func(k TokenKind, text string) Token {
		l.pos += 2
		return Token{Kind: k, Line: line, Text: text}
	}
	switch c {
	case '+':
		l.pos++
		return Token{Kind: TKAdd, Line: line, Text: "+"}
	case '-':
		l.pos++
		return Token{Kind: TKSub, Line: line, Text: "-"}
	case '*':
		l.pos++
		return Token{Kind: TKMul, Line: line, Text: "*"}
	case '/':
		if l.pos+1 < len(l.src) && l.src[l.pos+1] == '/' {
			return two(TKIDiv, "//")
		}
		l.pos++
		return Token{Kind: TKDiv, Line: line, Text: "/"}
	case '%':
		l.pos++
		return Token{Kind: TKMod, Line: line, Text: "%"}
	case '^':
		l.pos++
		return Token{Kind: TKPow, Line: line, Text: "^"}
	case '#':
		l.pos++
		return Token{Kind: TKLength, Line: line, Text: "#"}
	case '&':
		l.pos++
		return Token{Kind: TKBitAnd, Line: line, Text: "&"}
	case '|':
		l.pos++
		return Token{Kind: TKBitOr, Line: line, Text: "|"}
	case '~':
		if l.pos+1 < len(l.src) && l.src[l.pos+1] == '=' {
			return two(TKNe, "~=")
		}
		l.pos++
		return Token{Kind: TKBitXor, Line: line, Text: "~"}
	case '<':
		if l.pos+1 < len(l.src) {
			switch l.src[l.pos+1] {
			case '=':
				return two(TKLe, "<=")
			case '<':
				return two(TKShl, "<<")
			}
		}
		l.pos++
		return Token{Kind: TKLt, Line: line, Text: "<"}
	case '>':
		if l.pos+1 < len(l.src) {
			switch l.src[l.pos+1] {
			case '=':
				return two(TKGe, ">=")
			case '>':
				return two(TKShr, ">>")
			}
		}
		l.pos++
		return Token{Kind: TKGt, Line: line, Text: ">"}
	case '=':
		if l.pos+1 < len(l.src) && l.src[l.pos+1] == '=' {
			return two(TKEq, "==")
		}
		l.pos++
		return Token{Kind: TKAssign, Line: line, Text: "="}
	case ':':
		if l.pos+1 < len(l.src) && l.src[l.pos+1] == ':' {
			return two(TKDbColon, "::")
		}
		l.pos++
		return Token{Kind: TKColon, Line: line, Text: ":"}
	case '.':
		if l.pos+1 < len(l.src) && l.src[l.pos+1] == '.' {
			if l.pos+2 < len(l.src) && l.src[l.pos+2] == '.' {
				l.pos += 3
				return Token{Kind: TKDots, Line: line, Text: "..."}
			}
			return two(TKConcat, "..")
		}
		l.pos++
		return Token{Kind: TKDot, Line: line, Text: "."}
	case '(':
		l.pos++
		return Token{Kind: TKLPar, Line: line, Text: "("}
	case ')':
		l.pos++
		return Token{Kind: TKRPar, Line: line, Text: ")"}
	case '{':
		l.pos++
		return Token{Kind: TKLBrace, Line: line, Text: "{"}
	case '}':
		l.pos++
		return Token{Kind: TKRBrace, Line: line, Text: "}"}
	case ']':
		l.pos++
		return Token{Kind: TKRBracket, Line: line, Text: "]"}
	case ';':
		l.pos++
		return Token{Kind: TKSemi, Line: line, Text: ";"}
	case ',':
		l.pos++
		return Token{Kind: TKComma, Line: line, Text: ","}
	}
	if c < 32 || c >= 127 {
		l.lexError(line, "unexpected symbol near '<\\%d>'", c)
	}
	l.lexError(line, "unexpected symbol near '%c'", c)
	return Token{}
}
