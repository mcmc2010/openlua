package main

// Env is an immutable linked binding chain.  Declaring a local prepends a new
// node; closures capture the chain as it existed when they were created, which
// gives Lua's per-declaration variable identity without a compiler.
type Env struct {
	name   string
	cell   *Value
	parent *Env
}

func (e *Env) lookup(name string) (*Value, bool) {
	for n := e; n != nil; n = n.parent {
		if n.name == name {
			return n.cell, true
		}
	}
	return nil, false
}

func (e *Env) bind(name string, v Value) *Env {
	cell := new(Value)
	*cell = v
	return &Env{name: name, cell: cell, parent: e}
}

func (e *Env) bindCell(name string, cell *Value) *Env {
	return &Env{name: name, cell: cell, parent: e}
}
