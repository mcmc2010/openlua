package main

import "fmt"

// TokenKind identifies a lexical token.  The set mirrors llex.h of Lua 5.5.0.
type TokenKind uint8

const (
	TKEOF TokenKind = iota
	TKName
	TKInt
	TKFloat
	TKString

	// reserved words (Lua 5.5 has no reserved word "global" in the default
	// build: LUA_COMPAT_GLOBAL makes it contextual, like the C lexer does)
	TKAnd
	TKBreak
	TKDo
	TKElse
	TKElseif
	TKEnd
	TKFalse
	TKFor
	TKFunction
	TKGoto
	TKIf
	TKIn
	TKLocal
	TKNil
	TKNot
	TKOr
	TKRepeat
	TKReturn
	TKThen
	TKTrue
	TKUntil
	TKWhile

	// symbols
	TKIDiv    // //
	TKConcat  // ..
	TKDots    // ...
	TKEq      // ==
	TKGe      // >=
	TKLe      // <=
	TKNe      // ~=
	TKShl     // <<
	TKShr     // >>
	TKDbColon // ::
	TKAdd
	TKSub
	TKMul
	TKDiv
	TKMod
	TKPow
	TKLength
	TKBitAnd
	TKBitOr
	TKBitXor
	TKLt
	TKGt
	TKAssign
	TKLPar
	TKRPar
	TKLBrace
	TKRBrace
	TKLBracket
	TKRBracket
	TKSemi
	TKColon
	TKComma
	TKDot
)

var keywords = map[string]TokenKind{
	"and": TKAnd, "break": TKBreak, "do": TKDo, "else": TKElse,
	"elseif": TKElseif, "end": TKEnd, "false": TKFalse, "for": TKFor,
	"function": TKFunction, "goto": TKGoto, "if": TKIf, "in": TKIn,
	"local": TKLocal, "nil": TKNil, "not": TKNot, "or": TKOr,
	"repeat": TKRepeat, "return": TKReturn, "then": TKThen,
	"true": TKTrue, "until": TKUntil, "while": TKWhile,
}

var tokenNames = map[TokenKind]string{
	TKEOF: "<eof>", TKName: "<name>", TKInt: "<number>", TKFloat: "<number>",
	TKString: "<string>",
	TKAnd:    "'and'", TKBreak: "'break'", TKDo: "'do'", TKElse: "'else'",
	TKElseif: "'elseif'", TKEnd: "'end'", TKFalse: "'false'", TKFor: "'for'",
	TKFunction: "'function'", TKGoto: "'goto'", TKIf: "'if'", TKIn: "'in'",
	TKLocal: "'local'", TKNil: "'nil'", TKNot: "'not'", TKOr: "'or'",
	TKRepeat: "'repeat'", TKReturn: "'return'", TKThen: "'then'",
	TKTrue: "'true'", TKUntil: "'until'", TKWhile: "'while'",
	TKIDiv: "'//'", TKConcat: "'..'", TKDots: "'...'", TKEq: "'=='",
	TKGe: "'>='", TKLe: "'<='", TKNe: "'~='", TKShl: "'<<'", TKShr: "'>>'",
	TKDbColon: "'::'", TKAdd: "'+'", TKSub: "'-'", TKMul: "'*'",
	TKDiv: "'/'", TKMod: "'%'", TKPow: "'^'", TKLength: "'#'",
	TKBitAnd: "'&'", TKBitOr: "'|'", TKBitXor: "'~'", TKLt: "'<'",
	TKGt: "'>'", TKAssign: "'='", TKLPar: "'('", TKRPar: "')'",
	TKLBrace: "'{'", TKRBrace: "'}'", TKLBracket: "'['",
	TKRBracket: "']'", TKSemi: "';'", TKColon: "':'", TKComma: "','",
	TKDot: "'.'",
}

func (k TokenKind) String() string {
	if s, ok := tokenNames[k]; ok {
		return s
	}
	return fmt.Sprintf("<token %d>", int(k))
}

// Token is one lexical token.  Text is the source spelling (used in error
// messages); S is the decoded value for names and strings; N is the parsed
// value for numeric tokens.
type Token struct {
	Kind TokenKind
	Line int
	Text string
	Raw  string
	S    string
	N    Value
}
