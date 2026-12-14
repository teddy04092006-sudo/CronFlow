# make build        -> CronFlow.exe cho Windows (driver SQLite mac dinh, khong CGO)
# make build-modernc-> dung modernc.org/sqlite (can go get modernc.org/sqlite truoc)
# make test | run | clean
EXE := CronFlow.exe
LDFLAGS := -s -w

build:
	CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -trimpath -ldflags="$(LDFLAGS)" -o $(EXE) ./cmd/cronflow

build-modernc:
	CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -tags modernc -trimpath -ldflags="$(LDFLAGS)" -o $(EXE) ./cmd/cronflow

run:
	go run ./cmd/cronflow

test:
	go vet ./... && go test ./...

clean:
	rm -f $(EXE) cronflow.db cronflow.db-wal cronflow.db-shm
