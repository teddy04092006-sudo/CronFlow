// Package cronflow nhúng toàn bộ giao diện web vào file thực thi.
package cronflow

import (
	"embed"
	"io/fs"
)

//go:embed web/*
var embedded embed.FS

// WebFS trả về thư mục web/ đã nhúng, gốc tại web/.
func WebFS() fs.FS {
	sub, err := fs.Sub(embedded, "web")
	if err != nil {
		panic(err)
	}
	return sub
}
