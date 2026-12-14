package lua

import "fmt"

// ---------------------------------------------------------------------------
// Compile-time symbol tables.  Lua 5.5 resolves global declarations and const
// assignments during parsing; this mirrors lparser.c's searchvar/buildvar.

type symKind uint8

const (
	symLocal       symKind = iota // regular local variable or parameter
	symConst                      // local <const>, or a named vararg table
	symClose                      // local <close>
	symGlobal                     // global variable declared with "global x"
	symGlobalConst                // "global<const> x" or "global<const> *"
)

type symbol struct {
	name string
	kind symKind
}

type labelDesc struct {
	name    string
	line    int
	nlocals int
	depth   int
	atEnd   bool
	stmt    *LabelStmt
}

type gotoDesc struct {
	name    string
	line    int
	nlocals int
	depth   int
}

type scope struct {
	depth        int
	entryNactive int
	entryTbc     int
	syms         []symbol
	collective   *symbol
	firstLabel   int
	firstGoto    int
}

type funcState struct {
	parent      *funcState
	tbcCount    int
	genForDepth int
	scopes      []*scope
	actives     []string
	labels      []*labelDesc
	gotos       []*gotoDesc
	isVararg    bool
	varargName  string
	loopDepth   int
	activeLocal int
}

func newFuncState(parent *funcState, isVararg bool, varargName string) *funcState {
	fs := &funcState{parent: parent, isVararg: isVararg, varargName: varargName}
	fs.pushScope()
	return fs
}

func (fs *funcState) pushScope() *scope {
	sc := &scope{
		depth:        len(fs.scopes),
		entryNactive: len(fs.actives),
		entryTbc:     fs.tbcCount,
		firstLabel:   len(fs.labels),
		firstGoto:    len(fs.gotos),
	}
	fs.scopes = append(fs.scopes, sc)
	return sc
}

// ---------------------------------------------------------------------------

type Parser struct {
	l        *Lexer
	cur      Token
	chunk    string
	fn       *funcState
	strs     map[string]string
	proto    *FuncProto
	depth    int
	prevLine int
}

// Parse compiles source into a block; syntax and semantic errors are returned
// as *LuaError so that load/pcall can catch them.
func Parse(chunkName string, src []byte) (block *Block, err error) {
	defer func() {
		if r := recover(); r != nil {
			if le, ok := r.(*LuaError); ok {
				err = le
				return
			}
			panic(r)
		}
	}()
	p := &Parser{l: NewLexer(chunkName, src), chunk: chunkName, strs: make(map[string]string)}
	srcText := string(src)
	if len(chunkName) > 0 && (chunkName[0] == '@' || chunkName[0] == '=') {
		srcText = ""
	}
	proto := &FuncProto{IsVararg: true, Name: "main chunk", Chunk: chunkName, Source: srcText}
	p.proto = proto
	p.next()
	p.fn = newFuncState(nil, true, "")
	block = &Block{Line: 1}
	block.Stmts = p.stmts()
	if p.cur.Kind != TKEOF {
		p.expected(TKEOF)
	}
	p.leaveScope()
	p.checkUndefinedGotos()
	last := p.prevLine
	if last < 1 {
		last = 1
	}
	proto.LastLine = last
	block.LastLine = last
	block.Source = srcText
	block.UpvalNames = proto.UpvalNames
	return block, nil
}

// ------------------------------------------------------------ token helpers

func (p *Parser) next() { p.prevLine = p.cur.Line; p.cur = p.l.Next() }
func (p *Parser) check(k TokenKind) bool {
	return p.cur.Kind == k
}
func (p *Parser) accept(k TokenKind) bool {
	if p.cur.Kind == k {
		p.next()
		return true
	}
	return false
}
func (p *Parser) expect(k TokenKind) Token {
	if p.cur.Kind != k {
		p.expected(k)
	}
	t := p.cur
	p.next()
	return t
}
func (p *Parser) expected(k TokenKind) {
	p.errorNear(fmt.Sprintf("%s expected", k.String()))
}
func (p *Parser) expectName() string {
	if p.cur.Kind != TKName {
		p.expected(TKName)
	}
	s := p.cur.S
	p.next()
	return s
}
func (p *Parser) errorNear(msg string) {
	SyntaxError(p.chunk, p.cur.Line, "%s near %s", msg, nearText(p.cur))
}
func (p *Parser) errorAt(line int, format string, args ...any) {
	SyntaxError(p.chunk, line, format, args...)
}

func nearText(t Token) string {
	switch t.Kind {
	case TKString:
		s := t.Raw
		if len(s) > 30 {
			s = s[:27] + "..."
		}
		return "'" + s + "'"
	case TKInt, TKFloat, TKName:
		s := t.Text
		if len(s) > 30 {
			s = s[:27] + "..."
		}
		return "'" + s + "'"
	}
	return t.Kind.String()
}

func blockFollow(k TokenKind) bool {
	switch k {
	case TKEOF, TKEnd, TKElse, TKElseif, TKUntil:
		return true
	}
	return false
}

// -------------------------------------------------------------- symbol table

func (p *Parser) currentScope() *scope {
	return p.fn.scopes[len(p.fn.scopes)-1]
}

func (p *Parser) declare(s symbol) {
	if s.kind == symLocal || s.kind == symConst || s.kind == symClose {
		p.fn.activeLocal++
		if p.fn.activeLocal > 200 {
			p.errorAt(p.cur.Line, "too many local variables (limit is 200) in function at line %d", p.proto.Line)
		}
	}
	sc := p.currentScope()
	sc.syms = append(sc.syms, s)
	p.fn.actives = append(p.fn.actives, s.name)
}

func (p *Parser) addCollective(kind symKind) {
	s := symbol{name: "*", kind: kind}
	p.currentScope().collective = &s
	p.declare(s)
}

// lookup resolves a name following Lua 5.5's global-declaration rules.
// It returns the declaration kind and reports undeclared names when an
// explicit "global" declaration removed the implicit global-by-default state.
func (p *Parser) lookup(name string, line int) symbol {
	s, _ := p.lookupOwner(name, line)
	return s
}

func (p *Parser) lookupOwner(name string, line int) (symbol, *funcState) {
	var explicit bool
	var coll *symbol
	if s, owner, ok := p.lookupIn(p.fn, name, &explicit, &coll); ok {
		if name != "_ENV" && (s.kind == symGlobal || s.kind == symGlobalConst) {
			p.checkEnvGlobal(name, line)
		}
		return s, owner
	}
	if name == "_ENV" { // chunk-level upvalue; never a free name
		return symbol{name: name, kind: symLocal}, nil
	}
	if coll != nil {
		p.checkEnvGlobal(name, line)
		return symbol{name: name, kind: coll.kind}, nil
	}
	if explicit {
		p.errorAt(line, "variable '%s' not declared", name)
	}
	p.checkEnvGlobal(name, line)
	return symbol{name: name, kind: symGlobal}, nil
}

func (p *Parser) checkEnvGlobal(name string, line int) {
	es, _ := p.lookupOwner("_ENV", line)
	if es.kind == symGlobal || es.kind == symGlobalConst {
		p.errorAt(line, "_ENV is global when accessing variable '%s'", name)
	}
}

func (p *Parser) lookupIn(fs *funcState, name string, explicit *bool, coll **symbol) (symbol, *funcState, bool) {
	for i := len(fs.scopes) - 1; i >= 0; i-- {
		sc := fs.scopes[i]
		for j := len(sc.syms) - 1; j >= 0; j-- {
			s := sc.syms[j]
			if s.kind == symGlobal || s.kind == symGlobalConst {
				*explicit = true
			}
			if s.name == name {
				return s, fs, true
			}
		}
		if sc.collective != nil {
			*explicit = true
			if *coll == nil {
				c := *sc.collective
				*coll = &c
			}
		}
	}
	if fs.parent != nil {
		return p.lookupIn(fs.parent, name, explicit, coll)
	}
	return symbol{}, nil, false
}

func (p *Parser) checkAssignable(e Expr) {
	switch v := e.(type) {
	case *NameExpr:
		s := p.lookup(v.Name, v.Line())
		if s.kind == symConst || s.kind == symClose || s.kind == symGlobalConst {
			p.errorAt(v.Line(), "attempt to assign to const variable '%s'", v.Name)
		}
	case *IndexExpr:
		// table fields are always assignable
	default:
		p.errorAt(e.Line(), "syntax error")
	}
}

// ------------------------------------------------------------------- scopes

func (p *Parser) leaveScope() {
	fs := p.fn
	sc := fs.scopes[len(fs.scopes)-1]
	fs.scopes = fs.scopes[:len(fs.scopes)-1]
	for _, lb := range fs.labels[sc.firstLabel:] {
		if lb.atEnd {
			lb.nlocals = sc.entryNactive
			if lb.stmt != nil {
				lb.stmt.End = true
			}
		}
	}
	for gi := sc.firstGoto; gi < len(fs.gotos); {
		gt := fs.gotos[gi]
		if lb := findLabel(fs.labels, sc.firstLabel, gt.name); lb != nil {
			if gt.nlocals < lb.nlocals {
				vname := "*"
				if gt.nlocals < len(fs.actives) {
					vname = fs.actives[gt.nlocals]
				}
				p.errorAt(gt.line, "<goto %s> at line %d jumps into the scope of '%s'",
					gt.name, gt.line, vname)
			}
			fs.gotos = append(fs.gotos[:gi], fs.gotos[gi+1:]...)
			continue
		}
		if gt.nlocals > sc.entryNactive {
			gt.nlocals = sc.entryNactive
		}
		gi++
	}
	for _, sym := range sc.syms {
		if sym.kind == symLocal || sym.kind == symConst || sym.kind == symClose {
			fs.activeLocal--
		}
	}
	fs.labels = fs.labels[:sc.firstLabel]
	fs.actives = fs.actives[:sc.entryNactive]
	fs.tbcCount = sc.entryTbc
}

func findLabel(labels []*labelDesc, from int, name string) *labelDesc {
	for i := len(labels) - 1; i >= from; i-- {
		if labels[i].name == name {
			return labels[i]
		}
	}
	return nil
}

func (p *Parser) addLabel(name string, line int, stmt *LabelStmt) {
	sc := p.currentScope()
	p.fn.labels = append(p.fn.labels, &labelDesc{
		name: name, line: line, nlocals: len(p.fn.actives), depth: sc.depth, atEnd: true, stmt: stmt,
	})
}

func (p *Parser) addGoto(name string, line int) {
	sc := p.currentScope()
	p.fn.gotos = append(p.fn.gotos, &gotoDesc{
		name: name, line: line, nlocals: len(p.fn.actives), depth: sc.depth,
	})
}

func (p *Parser) clearEndLabels() {
	sc := p.currentScope()
	for _, lb := range p.fn.labels[sc.firstLabel:] {
		lb.atEnd = false
	}
}

func (p *Parser) checkRepeatedLabel(name string, line int) {
	for _, lb := range p.fn.labels {
		if lb.name == name {
			p.errorAt(line, "label '%s' already defined on line %d", name, lb.line)
		}
	}
}

func (p *Parser) checkUndefinedGotos() {
	for _, gt := range p.fn.gotos {
		p.errorAt(gt.line, "no visible label '%s' for <goto> at line %d", gt.name, gt.line)
	}
}

// ---------------------------------------------------------------- statements

func (p *Parser) stmts() []Stmt {
	var out []Stmt
	for !blockFollow(p.cur.Kind) {
		if p.check(TKReturn) {
			out = append(out, p.retStat())
			break
		}
		if st := p.statement(); st != nil {
			out = append(out, st)
		}
	}
	return out
}

func (p *Parser) statement() Stmt {
	p.depth++
	if p.depth > 200 {
		p.errorAt(p.cur.Line, "chunk has too many syntax levels")
	}
	defer func() { p.depth-- }()
	line := p.cur.Line
	if p.cur.Kind != TKSemi && p.cur.Kind != TKDbColon {
		p.clearEndLabels()
	}
	switch p.cur.Kind {
	case TKSemi:
		p.next()
		return nil
	case TKIf:
		return p.ifStat(line)
	case TKWhile:
		return p.whileStat(line)
	case TKDo:
		p.next()
		body := p.blockNoEnd()
		p.expect(TKEnd)
		return &DoStmt{baseNode{line}, body}
	case TKFor:
		return p.forStat(line)
	case TKRepeat:
		return p.repeatStat(line)
	case TKFunction:
		return p.funcStat(line)
	case TKLocal:
		return p.localStat(line)
	case TKBreak:
		p.next()
		if p.fn.loopDepth == 0 {
			p.errorAt(line, "break outside loop")
		}
		return &BreakStmt{baseNode{line}}
	case TKGoto:
		p.next()
		name := p.expectName()
		p.addGoto(name, line)
		return &GotoStmt{baseNode{line}, name}
	case TKDbColon:
		p.next()
		name := p.expectName()
		p.expect(TKDbColon)
		p.checkRepeatedLabel(name, line)
		ls := &LabelStmt{baseNode{line}, name, false}
		p.addLabel(name, line, ls)
		return ls
	case TKName:
		if p.cur.S == "global" {
			switch p.l.Peek().Kind {
			case TKLt, TKName, TKMul, TKFunction:
				return p.globalStat(line)
			}
		}
		return p.exprStat(line)
	}
	return p.exprStat(line)
}

func (p *Parser) retStat() Stmt {
	line := p.cur.Line
	p.clearEndLabels()
	p.next() // return
	var exprs []Expr
	if !blockFollow(p.cur.Kind) && !p.check(TKSemi) {
		exprs = p.exprList()
		if len(exprs) > 254 {
			p.errorAt(line, "too many returns (limit is 255)")
		}
	}
	p.accept(TKSemi)
	return &ReturnStmt{baseNode{line}, exprs, p.fn.tbcCount > 0 || p.fn.genForDepth > 0}
}

func (p *Parser) blockNoEnd() *Block {
	line := p.cur.Line
	p.fn.pushScope()
	sts := p.stmts()
	b := &Block{Line: line, Stmts: sts}
	p.leaveScope()
	return b
}

func (p *Parser) ifStat(line int) Stmt {
	p.next() // if
	var branches []IfBranch
	var elseBlock *Block
	for {
		cond := p.expr()
		p.expect(TKThen)
		body := p.blockNoEnd()
		branches = append(branches, IfBranch{Cond: cond, Body: body})
		if p.accept(TKElseif) {
			continue
		}
		if p.accept(TKElse) {
			elseBlock = p.blockNoEnd()
		}
		p.expect(TKEnd)
		break
	}
	return &IfStmt{baseNode{line}, branches, elseBlock}
}

func (p *Parser) whileStat(line int) Stmt {
	p.next() // while
	cond := p.expr()
	p.expect(TKDo)
	p.fn.loopDepth++
	body := p.blockNoEnd()
	p.fn.loopDepth--
	p.expect(TKEnd)
	return &WhileStmt{baseNode{line}, cond, body}
}

func (p *Parser) repeatStat(line int) Stmt {
	p.next() // repeat
	p.fn.pushScope()
	p.fn.loopDepth++
	sts := p.stmts()
	p.clearEndLabels()
	p.expect(TKUntil)
	cond := p.expr()
	p.fn.loopDepth--
	p.leaveScope()
	return &RepeatStmt{baseNode{line}, &Block{Line: line, Stmts: sts}, cond}
}

func (p *Parser) forStat(line int) Stmt {
	p.next() // for
	name := p.expectName()
	if p.accept(TKAssign) {
		start := p.expr()
		p.expect(TKComma)
		limit := p.expr()
		var step Expr
		if p.accept(TKComma) {
			step = p.expr()
		}
		p.expect(TKDo)
		p.fn.pushScope()
		p.declare(symbol{name: name, kind: symConst})
		p.fn.loopDepth++
		body := p.blockNoEnd()
		p.fn.loopDepth--
		p.expect(TKEnd)
		p.leaveScope()
		return &NumForStmt{baseNode{line}, name, start, limit, step, body}
	}
	names := []string{name}
	for p.accept(TKComma) {
		names = append(names, p.expectName())
	}
	p.expect(TKIn)
	exprs := p.exprList()
	p.expect(TKDo)
	p.fn.pushScope()
	for i, n := range names {
		kind := symLocal
		if i == 0 {
			kind = symConst
		}
		p.declare(symbol{name: n, kind: kind})
	}
	p.fn.loopDepth++
	p.fn.genForDepth++
	body := p.blockNoEnd()
	p.fn.genForDepth--
	p.fn.loopDepth--
	p.expect(TKEnd)
	p.leaveScope()
	return &GenForStmt{baseNode{line}, names, exprs, body}
}

func (p *Parser) localStat(line int) Stmt {
	p.next() // local
	if p.accept(TKFunction) {
		name := p.expectName()
		p.declare(symbol{name: name, kind: symLocal})
		fn := p.funcBody(name, false)
		return &LocalFuncStmt{baseNode{line}, name, fn}
	}
	defAttrib := ""
	if p.check(TKLt) {
		defAttrib = p.attrib()
	}
	var decls []LocalDecl
	closeSeen := false
	for {
		name := p.expectName()
		att := defAttrib
		if p.check(TKLt) {
			att = p.attrib()
		}
		if att == "close" {
			if closeSeen {
				p.errorAt(line, "multiple to-be-closed variables in local list")
			}
			closeSeen = true
		}
		decls = append(decls, LocalDecl{Name: name, Attrib: att})
		if !p.accept(TKComma) {
			break
		}
	}
	var exprs []Expr
	if p.accept(TKAssign) {
		exprs = p.exprList()
	}
	for _, d := range decls {
		kind := symLocal
		switch d.Attrib {
		case "const":
			kind = symConst
		case "close":
			kind = symClose
			p.fn.tbcCount++
		}
		p.declare(symbol{name: d.Name, kind: kind})
	}
	return &LocalStmt{baseNode{line}, decls, exprs}
}

func (p *Parser) attrib() string {
	line := p.cur.Line
	p.expect(TKLt)
	name := p.expectName()
	p.expect(TKGt)
	if name != "const" && name != "close" {
		p.errorAt(line, "unknown attribute '%s'", name)
	}
	return name
}

func (p *Parser) globalStat(line int) Stmt {
	p.next() // global
	if p.accept(TKFunction) {
		name := p.expectName()
		p.declare(symbol{name: name, kind: symGlobal})
		fn := p.funcBody(name, false)
		return &GlobalFuncStmt{baseNode{line}, name, fn}
	}
	defAttrib := ""
	if p.check(TKLt) {
		defAttrib = p.attrib()
		if defAttrib == "close" {
			p.errorAt(line, "global variables cannot be to-be-closed")
		}
	}
	if p.accept(TKMul) {
		kind := symGlobal
		if defAttrib == "const" {
			kind = symGlobalConst
		}
		p.addCollective(kind)
		return &GlobalDeclStmt{baseNode{line}, true, defAttrib, nil, nil}
	}
	var names []GlobalName
	for {
		name := p.expectName()
		att := defAttrib
		if p.check(TKLt) {
			att = p.attrib()
			if att == "close" {
				p.errorAt(line, "global variables cannot be to-be-closed")
			}
		}
		names = append(names, GlobalName{Name: name, Attrib: att})
		if !p.accept(TKComma) {
			break
		}
	}
	var exprs []Expr
	if p.accept(TKAssign) {
		exprs = p.exprList()
	}
	for _, n := range names {
		kind := symGlobal
		if n.Attrib == "const" {
			kind = symGlobalConst
		}
		p.declare(symbol{name: n.Name, kind: kind})
	}
	return &GlobalDeclStmt{baseNode{line}, false, defAttrib, names, exprs}
}

func (p *Parser) funcStat(line int) Stmt {
	p.next() // function
	name := p.expectName()
	sym, _ := p.lookupOwner(name, line)
	var target Expr = &NameExpr{baseNode{line}, name, sym.kind == symGlobal || sym.kind == symGlobalConst, false}
	for p.accept(TKDot) {
		key := p.expectName()
		target = &IndexExpr{baseNode{line}, target, &LitExpr{baseNode{line}, key}}
	}
	isMethod := false
	if p.accept(TKColon) {
		key := p.expectName()
		target = &IndexExpr{baseNode{line}, target, &LitExpr{baseNode{line}, key}}
		isMethod = true
	}
	fn := p.funcBody(name, isMethod)
	if isMethod {
		fn.Proto.IsMethod = true
	}
	p.checkAssignable(target)
	return &FuncStmt{baseNode{line}, target, fn}
}

func (p *Parser) exprStat(line int) Stmt {
	e := p.suffixedExpr()
	if isCallExpr(e) && !p.check(TKAssign) && !p.check(TKComma) {
		return &CallStmt{baseNode{line}, e}
	}
	lhs := []Expr{e}
	for p.accept(TKComma) {
		lhs = append(lhs, p.suffixedExpr())
	}
	if len(lhs) > 200 {
		p.errorAt(line, "too many variables in assignment")
	}
	p.expect(TKAssign)
	for _, l := range lhs {
		p.checkAssignable(l)
	}
	rhs := p.exprList()
	return &AssignStmt{baseNode{line}, lhs, rhs}
}

func isCallExpr(e Expr) bool {
	switch e.(type) {
	case *CallExpr, *MethodCallExpr:
		return true
	}
	return false
}

// --------------------------------------------------------------- expressions

func (p *Parser) exprList() []Expr {
	list := p.exprListInner()
	if len(list) > 255 {
		p.errorAt(p.cur.Line, "function or expression needs too many registers")
	}
	return list
}

func (p *Parser) exprListInner() []Expr {
	list := []Expr{p.expr()}
	for p.accept(TKComma) {
		list = append(list, p.expr())
	}
	return list
}

func (p *Parser) expr() Expr { return p.subExpr(0) }

var binPriority = map[TokenKind][2]int{
	TKOr:  {1, 1},
	TKAnd: {2, 2},
	TKLt:  {3, 3}, TKGt: {3, 3}, TKLe: {3, 3}, TKGe: {3, 3}, TKNe: {3, 3}, TKEq: {3, 3},
	TKBitOr:  {4, 4},
	TKBitXor: {5, 5},
	TKBitAnd: {6, 6},
	TKShl:    {7, 7}, TKShr: {7, 7},
	TKConcat: {9, 8},
	TKAdd:    {10, 10}, TKSub: {10, 10},
	TKMul: {11, 11}, TKDiv: {11, 11}, TKIDiv: {11, 11}, TKMod: {11, 11},
	TKPow: {14, 13},
}

const unaryPriority = 12

func (p *Parser) subExpr(limit int) Expr {
	p.depth++
	if p.depth > 200 {
		p.errorAt(p.cur.Line, "chunk has too many syntax levels")
	}
	defer func() { p.depth-- }()
	line := p.cur.Line
	var e Expr
	switch p.cur.Kind {
	case TKNot, TKSub, TKLength, TKBitXor:
		op := p.cur.Kind
		p.next()
		e = &UnExpr{baseNode{line}, op, p.subExpr(unaryPriority)}
	default:
		e = p.simpleExpr()
	}
	for {
		pri, ok := binPriority[p.cur.Kind]
		if !ok || pri[0] <= limit {
			break
		}
		op := p.cur.Kind
		opLine := p.cur.Line
		p.next()
		rhs := p.subExpr(pri[1])
		e = &BinExpr{baseNode{opLine}, op, e, rhs}
	}
	return e
}

func (p *Parser) simpleExpr() Expr {
	line := p.cur.Line
	switch p.cur.Kind {
	case TKNil:
		p.next()
		return &LitExpr{baseNode{line}, nil}
	case TKTrue:
		p.next()
		return &LitExpr{baseNode{line}, true}
	case TKFalse:
		p.next()
		return &LitExpr{baseNode{line}, false}
	case TKInt, TKFloat:
		v := p.cur.N
		p.next()
		return &LitExpr{baseNode{line}, v}
	case TKString:
		s := p.strPool(p.cur.S)
		p.next()
		return &LitExpr{baseNode{line}, s}
	case TKDots:
		if !p.fn.isVararg {
			p.errorAt(line, "cannot use '...' outside a vararg function")
		}
		p.next()
		return &VarargExpr{baseNode{line}}
	case TKLBrace:
		return p.tableCons()
	case TKFunction:
		p.next()
		return p.funcBody("", false)
	}
	return p.suffixedExpr()
}

func (p *Parser) primaryExpr() Expr {
	line := p.cur.Line
	switch p.cur.Kind {
	case TKName:
		name := p.cur.S
		sym, owner := p.lookupOwner(name, line)
		p.noteUpval(name, sym, owner)
		p.next()
		global := sym.kind == symGlobal || sym.kind == symGlobalConst
		upval := !global && owner != nil && owner != p.fn
		return &NameExpr{baseNode{line}, name, global, upval}
	case TKLPar:
		p.next()
		e := p.expr()
		p.expect(TKRPar)
		return &ParenExpr{baseNode{line}, e}
	}
	p.errorNear("unexpected symbol")
	return nil
}

func (p *Parser) suffixedExpr() Expr {
	e := p.primaryExpr()
	for {
		switch p.cur.Kind {
		case TKDot:
			line := p.cur.Line
			p.next()
			key := p.expectName()
			e = &IndexExpr{baseNode{line}, e, &LitExpr{baseNode{line}, key}}
		case TKLBracket:
			line := p.cur.Line
			p.next()
			k := p.expr()
			p.expect(TKRBracket)
			e = &IndexExpr{baseNode{line}, e, k}
		case TKColon:
			line := p.cur.Line
			p.next()
			name := p.expectName()
			args := p.callArgs()
			e = &MethodCallExpr{baseNode{line}, e, name, args}
		case TKLPar, TKLBrace, TKString:
			line := p.cur.Line
			args := p.callArgs()
			e = &CallExpr{baseNode{line}, e, args}
		default:
			return e
		}
	}
}

func (p *Parser) callArgs() []Expr {
	switch p.cur.Kind {
	case TKLPar:
		p.next()
		var args []Expr
		if !p.check(TKRPar) {
			args = p.exprList()
		}
		p.expect(TKRPar)
		return args
	case TKLBrace:
		return []Expr{p.tableCons()}
	case TKString:
		line := p.cur.Line
		s := p.strPool(p.cur.S)
		p.next()
		return []Expr{&LitExpr{baseNode{line}, s}}
	}
	p.expected(TKLPar)
	return nil
}

func (p *Parser) tableCons() Expr {
	line := p.cur.Line
	p.expect(TKLBrace)
	var fields []TableField
	for !p.check(TKRBrace) {
		switch {
		case p.check(TKLBracket):
			kline := p.cur.Line
			p.next()
			k := p.expr()
			p.expect(TKRBracket)
			p.expect(TKAssign)
			v := p.expr()
			fields = append(fields, TableField{Key: k, Value: v, Line: kline})
		case p.check(TKName) && p.l.Peek().Kind == TKAssign:
			nline := p.cur.Line
			name := p.cur.S
			p.next() // name
			p.next() // =
			v := p.expr()
			fields = append(fields, TableField{
				Key: &LitExpr{baseNode{nline}, name}, Value: v, Line: nline,
			})
		default:
			v := p.expr()
			fields = append(fields, TableField{Value: v, Line: v.Line()})
		}
		if p.accept(TKComma) || p.accept(TKSemi) {
			if p.check(TKRBrace) {
				break
			}
			continue
		}
		break
	}
	p.expect(TKRBrace)
	return &TableExpr{baseNode{line}, fields}
}

func (p *Parser) funcBody(name string, selfParam bool) *FuncExpr {
	line := p.cur.Line
	p.expect(TKLPar)
	var params []string
	if selfParam {
		params = append(params, "self")
	}
	isVararg := false
	varargName := ""
	if !p.check(TKRPar) {
		for {
			if p.check(TKDots) {
				isVararg = true
				p.next()
				if p.check(TKName) {
					varargName = p.cur.S
					p.next()
				}
				break
			}
			params = append(params, p.expectName())
			if !p.accept(TKComma) {
				break
			}
		}
	}
	p.expect(TKRPar)
	proto := &FuncProto{
		Params: params, IsVararg: isVararg, VarargName: varargName,
		Line: line, Name: name, Chunk: p.chunk,
	}
	old := p.fn
	oldProto := p.proto
	fs := newFuncState(old, isVararg, varargName)
	p.fn = fs
	p.proto = proto
	for _, prm := range params {
		p.declare(symbol{name: prm, kind: symLocal})
	}
	if varargName != "" {
		p.declare(symbol{name: varargName, kind: symConst})
	}
	fs.pushScope()
	body := &Block{Line: p.cur.Line}
	body.Stmts = p.stmts()
	endLine := p.cur.Line
	p.expect(TKEnd)
	p.leaveScope() // body
	p.leaveScope() // parameter scope
	p.checkUndefinedGotos()
	p.fn = old
	p.proto = oldProto
	proto.Body = body
	proto.LastLine = endLine
	proto.Source = p.proto.Source
	return &FuncExpr{baseNode{line}, proto}
}

func (p *Parser) strPool(s string) string {
	if t, ok := p.strs[s]; ok {
		return t
	}
	p.strs[s] = s
	return s
}

func (p *Parser) noteUpval(name string, sym symbol, owner *funcState) {
	var up string
	switch sym.kind {
	case symLocal, symConst, symClose:
		if owner == p.fn {
			return
		}
		up = name
	default:
		up = "_ENV"
	}
	if name == "_ENV" && owner == nil {
		up = "_ENV"
	}
	if p.proto == nil {
		return
	}
	for _, u := range p.proto.UpvalNames {
		if u == up {
			return
		}
	}
	p.proto.UpvalNames = append(p.proto.UpvalNames, up)
	if len(p.proto.UpvalNames) > 255 {
		p.errorAt(p.cur.Line, "too many upvalues (limit is 255) in function at line %d", p.proto.Line)
	}
}

// markStrippedBlock removes debug information from a parsed tree: every nested
// function prototype is marked as stripped so the debug library reports
// "(temporary)" locals, "(no name)" upvalues and no line information.
func markStrippedBlock(b *Block) {
	if b == nil {
		return
	}
	for _, s := range b.Stmts {
		markStrippedStmt(s)
	}
}

func markStrippedStmt(s Stmt) {
	switch x := s.(type) {
	case *LocalStmt:
		for _, e := range x.Exprs {
			markStrippedExpr(e)
		}
	case *LocalFuncStmt:
		markStrippedExpr(x.Func)
	case *GlobalDeclStmt:
		for _, e := range x.Exprs {
			markStrippedExpr(e)
		}
	case *GlobalFuncStmt:
		markStrippedExpr(x.Func)
	case *AssignStmt:
		for _, e := range x.Lhs {
			markStrippedExpr(e)
		}
		for _, e := range x.Rhs {
			markStrippedExpr(e)
		}
	case *CallStmt:
		markStrippedExpr(x.Call)
	case *DoStmt:
		markStrippedBlock(x.Body)
	case *WhileStmt:
		markStrippedExpr(x.Cond)
		markStrippedBlock(x.Body)
	case *RepeatStmt:
		markStrippedBlock(x.Body)
		markStrippedExpr(x.Cond)
	case *IfStmt:
		for _, br := range x.Branches {
			markStrippedExpr(br.Cond)
			markStrippedBlock(br.Body)
		}
		markStrippedBlock(x.Else)
	case *NumForStmt:
		markStrippedExpr(x.Start)
		markStrippedExpr(x.Limit)
		markStrippedExpr(x.Step)
		markStrippedBlock(x.Body)
	case *GenForStmt:
		for _, e := range x.Exprs {
			markStrippedExpr(e)
		}
		markStrippedBlock(x.Body)
	case *FuncStmt:
		markStrippedExpr(x.Func)
	case *ReturnStmt:
		for _, e := range x.Exprs {
			markStrippedExpr(e)
		}
	}
}

func markStrippedExpr(e Expr) {
	switch x := e.(type) {
	case *FuncExpr:
		x.Proto.Strip = true
		x.Proto.NoDebug = true
		markStrippedBlock(x.Proto.Body)
	case *IndexExpr:
		markStrippedExpr(x.Obj)
		markStrippedExpr(x.Key)
	case *CallExpr:
		markStrippedExpr(x.Fn)
		for _, a := range x.Args {
			markStrippedExpr(a)
		}
	case *MethodCallExpr:
		markStrippedExpr(x.Obj)
		for _, a := range x.Args {
			markStrippedExpr(a)
		}
	case *TableExpr:
		for _, f := range x.Fields {
			markStrippedExpr(f.Key)
			markStrippedExpr(f.Value)
		}
	case *BinExpr:
		markStrippedExpr(x.X)
		markStrippedExpr(x.Y)
	case *UnExpr:
		markStrippedExpr(x.X)
	case *ParenExpr:
		markStrippedExpr(x.X)
	}
}
