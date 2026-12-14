//go:build modernc

package storage

// Driver modernc.org/sqlite (thuần Go, không CGO). Build bằng:
//   go build -tags modernc ./cmd/cronflow
import _ "modernc.org/sqlite"

const driverName = "sqlite"
