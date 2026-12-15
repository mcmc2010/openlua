package luaweb

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"strconv"

	"openlua/lua"
)

var jsonNull = &lua.Userdata{Light: true}

func jsonTypeName(v lua.Value) string {
	switch v.(type) {
	case nil:
		return "nil"
	case bool:
		return "boolean"
	case int64, float64:
		return "number"
	case string:
		return "string"
	case *lua.Table:
		return "table"
	case *lua.Closure, *lua.GoFunction:
		return "function"
	case *lua.Userdata:
		return "userdata"
	case *lua.Coroutine:
		return "thread"
	}
	return "unknown"
}

func encodeJSONValue(buf *bytes.Buffer, v lua.Value, depth int) error {
	if depth > 100 {
		return fmt.Errorf("nesting too deep")
	}
	switch x := v.(type) {
	case nil:
		buf.WriteString("null")
	case bool:
		if x {
			buf.WriteString("true")
		} else {
			buf.WriteString("false")
		}
	case int64:
		buf.WriteString(strconv.FormatInt(x, 10))
	case float64:
		if math.IsNaN(x) || math.IsInf(x, 0) {
			return fmt.Errorf("cannot encode non-finite number")
		}
		b, err := json.Marshal(x)
		if err != nil {
			return err
		}
		buf.Write(b)
	case string:
		b, err := json.Marshal(x)
		if err != nil {
			return err
		}
		buf.Write(b)
	case *lua.Table:
		return encodeJSONTable(buf, x, depth)
	case *lua.Userdata:
		if x == jsonNull {
			buf.WriteString("null")
			return nil
		}
		return fmt.Errorf("cannot encode userdata as JSON")
	default:
		return fmt.Errorf("cannot encode %s as JSON", jsonTypeName(v))
	}
	return nil
}

func encodeJSONTable(buf *bytes.Buffer, t *lua.Table, depth int) error {
	type entry struct {
		k lua.Value
		v lua.Value
	}
	var entries []entry
	var prev lua.Value
	for {
		k, v, found, invalid := t.Next(prev)
		if invalid {
			return fmt.Errorf("table has an invalid key")
		}
		if !found {
			break
		}
		entries = append(entries, entry{k, v})
		prev = k
	}
	if len(entries) == 0 {
		buf.WriteString("{}")
		return nil
	}

	isArray := true
	var max int64
	for _, e := range entries {
		i, ok := e.k.(int64)
		if !ok || i < 1 {
			isArray = false
			break
		}
		if i > max {
			max = i
		}
	}
	if isArray && max == int64(len(entries)) {
		buf.WriteByte('[')
		for i := int64(1); i <= max; i++ {
			if i > 1 {
				buf.WriteByte(',')
			}
			if err := encodeJSONValue(buf, t.RawGet(i), depth+1); err != nil {
				return err
			}
		}
		buf.WriteByte(']')
		return nil
	}

	buf.WriteByte('{')
	for idx, e := range entries {
		key, ok := e.k.(string)
		if !ok {
			return fmt.Errorf("JSON object keys must be strings (got %s)", jsonTypeName(e.k))
		}
		if idx > 0 {
			buf.WriteByte(',')
		}
		kb, err := json.Marshal(key)
		if err != nil {
			return err
		}
		buf.Write(kb)
		buf.WriteByte(':')
		if err := encodeJSONValue(buf, e.v, depth+1); err != nil {
			return err
		}
	}
	buf.WriteByte('}')
	return nil
}

func setJSONContentType(res *webResponse) {
	if res.headers == nil {
		res.headers = make(http.Header)
	}
	if res.headers.Get("Content-Type") == "" {
		res.headers.Set("Content-Type", "application/json; charset=utf-8")
	}
}

func responseJson(st *lua.State, args []lua.Value) []lua.Value {
	res := responseFrom(st, lua.Arg(args, 0))
	var buf bytes.Buffer
	if err := encodeJSONValue(&buf, lua.Arg(args, 1), 0); err != nil {
		st.RaiseError("bad argument #1 to 'Json': %v", err)
	}
	res.body.Reset()
	res.body.WriteString(buf.String())
	setJSONContentType(res)
	return nil
}

func responseJsonString(st *lua.State, args []lua.Value) []lua.Value {
	res := responseFrom(st, lua.Arg(args, 0))
	text := lua.StringArg(st, args, 1)
	res.body.Reset()
	res.body.WriteString(text)
	setJSONContentType(res)
	return nil
}
