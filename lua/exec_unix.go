//go:build unix && !ios

package lua

import "os"

func (st *State) osExecute(args []Value) []Value {
	v := argN(args, 0)
	if v == nil {
		return []Value{true}
	}
	command, ok := v.(string)
	if !ok {
		st.rtError("bad argument #1 to 'os.execute' (string expected, got %s)", st.typeNameOf(v))
	}
	cmd := shellCommand(command)
	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	return processResult(cmd.Run())
}
