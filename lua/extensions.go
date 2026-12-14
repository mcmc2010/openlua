package lua

// libOpeners are standard-library extensions registered by importing
// extension packages (for example openlua/extensions/lua_io).
var libOpeners []func(*State)

// RegisterLib registers an extension library opener.  It is called from
// extension package init functions and run by OpenLibs.
func RegisterLib(fn func(*State)) {
	if fn != nil {
		libOpeners = append(libOpeners, fn)
	}
}

func (st *State) openExtensions() {
	for _, fn := range libOpeners {
		fn(st)
	}
}
