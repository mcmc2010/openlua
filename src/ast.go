package main

// AST for Lua 5.5.  The shapes follow lparser.c closely; compile-time checks
// (global declarations, const assignments, goto scopes) are performed while
// building these nodes, so the evaluator only sees valid programs.

type Node interface{ Line() int }

type baseNode struct{ line int }

func (b baseNode) Line() int { return b.line }

type Expr interface {
	Node
	exprNode()
}

type Stmt interface {
	Node
	stmtNode()
}

// ---------------------------------------------------------------- expressions

type LitExpr struct {
	baseNode
	Val Value // nil, bool, int64, float64 or string
}

type VarargExpr struct{ baseNode }

type NameExpr struct {
	baseNode
	Name   string
	Global bool
	Upval  bool
}

type IndexExpr struct {
	baseNode
	Obj Expr
	Key Expr
}

type CallExpr struct {
	baseNode
	Fn   Expr
	Args []Expr
}

type MethodCallExpr struct {
	baseNode
	Obj  Expr
	Name string
	Args []Expr
}

type FuncExpr struct {
	baseNode
	Proto *FuncProto
}

type TableField struct {
	Key   Expr // nil for positional fields
	Value Expr
	Line  int
}

type TableExpr struct {
	baseNode
	Fields []TableField
}

type BinExpr struct {
	baseNode
	Op   TokenKind
	X, Y Expr
}

type UnExpr struct {
	baseNode
	Op TokenKind
	X  Expr
}

type ParenExpr struct {
	baseNode
	X Expr
}

func (*LitExpr) exprNode()        {}
func (*VarargExpr) exprNode()     {}
func (*NameExpr) exprNode()       {}
func (*IndexExpr) exprNode()      {}
func (*CallExpr) exprNode()       {}
func (*MethodCallExpr) exprNode() {}
func (*FuncExpr) exprNode()       {}
func (*TableExpr) exprNode()      {}
func (*BinExpr) exprNode()        {}
func (*UnExpr) exprNode()         {}
func (*ParenExpr) exprNode()      {}

// ------------------------------------------------------------------ functions

type FuncProto struct {
	Params     []string
	IsVararg   bool
	VarargName string // named vararg table, e.g. "... args"
	IsMethod   bool
	Body       *Block
	Line       int
	LastLine   int
	Source     string
	Name       string
	Chunk      string
	UpvalNames []string
	Strip      bool
	NoDebug    bool
}

type Block struct {
	Stmts      []Stmt
	Line       int
	LastLine   int
	Source     string
	UpvalNames []string
}

// ----------------------------------------------------------------- statements

type LocalDecl struct {
	Name   string
	Attrib string // "", "const" or "close"
}

type LocalStmt struct {
	baseNode
	Decls []LocalDecl
	Exprs []Expr
}

type LocalFuncStmt struct {
	baseNode
	Name string
	Func *FuncExpr
}

type GlobalName struct {
	Name   string
	Attrib string
}

// GlobalDeclStmt is either "global<attrib> *" (Collective) or a list of named
// global declarations with optional initialization.
type GlobalDeclStmt struct {
	baseNode
	Collective bool
	Attrib     string
	Names      []GlobalName
	Exprs      []Expr
}

type GlobalFuncStmt struct {
	baseNode
	Name string
	Func *FuncExpr
}

type AssignStmt struct {
	baseNode
	Lhs []Expr
	Rhs []Expr
}

type CallStmt struct {
	baseNode
	Call Expr
}

type DoStmt struct {
	baseNode
	Body *Block
}

type WhileStmt struct {
	baseNode
	Cond Expr
	Body *Block
}

type RepeatStmt struct {
	baseNode
	Body *Block
	Cond Expr
}

type IfBranch struct {
	Cond Expr
	Body *Block
}

type IfStmt struct {
	baseNode
	Branches []IfBranch
	Else     *Block
}

type NumForStmt struct {
	baseNode
	Name  string
	Start Expr
	Limit Expr
	Step  Expr // nil means 1
	Body  *Block
}

type GenForStmt struct {
	baseNode
	Names []string
	Exprs []Expr
	Body  *Block
}

// FuncStmt is "function a.b:c() ... end"; Target is a Name/Index expression.
type FuncStmt struct {
	baseNode
	Target Expr
	Func   *FuncExpr
}

type ReturnStmt struct {
	baseNode
	Exprs  []Expr
	NoTail bool
}

type BreakStmt struct{ baseNode }

type GotoStmt struct {
	baseNode
	Label string
}

type LabelStmt struct {
	baseNode
	Name string
	End  bool
}

func (*LocalStmt) stmtNode()      {}
func (*LocalFuncStmt) stmtNode()  {}
func (*GlobalDeclStmt) stmtNode() {}
func (*GlobalFuncStmt) stmtNode() {}
func (*AssignStmt) stmtNode()     {}
func (*CallStmt) stmtNode()       {}
func (*DoStmt) stmtNode()         {}
func (*WhileStmt) stmtNode()      {}
func (*RepeatStmt) stmtNode()     {}
func (*IfStmt) stmtNode()         {}
func (*NumForStmt) stmtNode()     {}
func (*GenForStmt) stmtNode()     {}
func (*FuncStmt) stmtNode()       {}
func (*ReturnStmt) stmtNode()     {}
func (*BreakStmt) stmtNode()      {}
func (*GotoStmt) stmtNode()       {}
func (*LabelStmt) stmtNode()      {}
