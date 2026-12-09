// go.mod
//
// Declares the Go module and its two libraries: go-sql-driver/mysql
// (database driver) and golang.org/x/crypto (bcrypt).

module dominoes

go 1.22

require (
	github.com/go-sql-driver/mysql v1.8.1
	golang.org/x/crypto v0.31.0
)

require filippo.io/edwards25519 v1.1.0 // indirect
