//go:build !cgo || !openlua_capi

package main

// The real C ABI lives in capi.go and is compiled with:
//
//	go build -tags openlua_capi -buildmode=c-shared ./cmd/libopenlua
//
// This stub keeps `go build ./...` and `go test ./...` working on default
// builds where cgo or the openlua_capi tag is absent.
func main() {}
