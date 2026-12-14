module cronflow

go 1.22.2

require (
	github.com/go-chi/chi/v5 v5.0.12
	github.com/gorilla/websocket v1.5.3
	github.com/ncruces/go-sqlite3 v0.17.1
	github.com/robfig/cron/v3 v3.0.1
)

require (
	github.com/ncruces/julianday v1.0.0 // indirect
	github.com/tetratelabs/wazero v1.7.3 // indirect
	golang.org/x/sys v0.22.0 // indirect
)

replace golang.org/x/sys => github.com/golang/sys v0.22.0

replace golang.org/x/crypto => github.com/golang/crypto v0.25.0

replace golang.org/x/sync => github.com/golang/sync v0.7.0

replace golang.org/x/text => github.com/golang/text v0.16.0

replace lukechampine.com/adiantum => github.com/lukechampine/adiantum v1.1.1
