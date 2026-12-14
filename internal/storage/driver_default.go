//go:build !modernc

package storage

// Driver SQLite thuần Go (WebAssembly qua wazero), không cần CGO nên build
// được ra .exe trên Windows. Dùng khi build không kèm tag "modernc".
import (
	_ "github.com/ncruces/go-sqlite3/driver"
	_ "github.com/ncruces/go-sqlite3/embed"
)

const driverName = "sqlite3"
