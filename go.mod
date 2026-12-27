module sidetrack

go 1.26.0

require github.com/ncruces/go-sqlite3 v0.39.0

require (
	github.com/ncruces/go-sqlite3-wasm/v6 v6.8.35500 // indirect
	github.com/ncruces/julianday v1.0.0 // indirect
	golang.org/x/sys v0.51.0 // indirect
)

// The official GitHub mirror of the same code.
replace golang.org/x/sys => github.com/golang/sys v0.51.0
