//go:build !unix && !windows && !js && !ios

package lua

func (st *State) osExecute(args []Value) []Value {
	if argN(args, 0) == nil {
		return []Value{false}
	}
	return []Value{nil, "not supported"}
}
