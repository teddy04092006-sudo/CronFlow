@echo off
chcp 65001 >nul
setlocal
echo [CronFlow] Dang tai dependency...
go mod tidy || goto :fail
set CGO_ENABLED=0
set GOOS=windows
set GOARCH=amd64
echo [CronFlow] Dang bien dich CronFlow.exe ...
go build -trimpath -ldflags="-s -w" -o CronFlow.exe .\cmd\cronflow || goto :fail
echo [CronFlow] Xong: CronFlow.exe
exit /b 0
:fail
echo [CronFlow] Build that bai.
exit /b 1
