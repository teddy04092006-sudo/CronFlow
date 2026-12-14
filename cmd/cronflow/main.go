// CronFlow: hệ thống thiết kế & điều phối tự động hóa quy trình (Visual DAG Workflow Engine)
// đóng gói thành một file thực thi duy nhất.
package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"

	"cronflow"
	"cronflow/internal/api"
	"cronflow/internal/hub"
	"cronflow/internal/scheduler"
	"cronflow/internal/storage"
)

func defaultDBPath() string {
	exe, err := os.Executable()
	if err == nil {
		dir := filepath.Dir(exe)
		// `go run` đặt file tạm trong thư mục tạm: khi đó dùng thư mục hiện tại.
		if !strings.HasPrefix(dir, os.TempDir()) {
			return filepath.Join(dir, "cronflow.db")
		}
	}
	return "cronflow.db"
}

func openBrowser(url string) {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", url)
	case "darwin":
		cmd = exec.Command("open", url)
	default:
		cmd = exec.Command("xdg-open", url)
	}
	if err := cmd.Start(); err != nil {
		log.Printf("không tự mở được trình duyệt (%v). Hãy mở: %s", err, url)
		return
	}
	go cmd.Wait()
}

// isCronFlow kiểm tra xem cổng đang bị một tiến trình CronFlow khác chiếm hay không.
func isCronFlow(port int) bool {
	c := http.Client{Timeout: 800 * time.Millisecond}
	resp, err := c.Get(fmt.Sprintf("http://127.0.0.1:%d/healthz", port))
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 64))
	return strings.HasPrefix(string(b), "cronflow")
}

func main() {
	host := flag.String("host", "127.0.0.1", "địa chỉ lắng nghe (dùng 0.0.0.0 để nhận webhook từ máy khác)")
	port := flag.Int("port", 8080, "cổng HTTP ưu tiên")
	dbPath := flag.String("db", defaultDBPath(), "đường dẫn file SQLite")
	noBrowser := flag.Bool("no-browser", false, "không tự mở trình duyệt")
	flag.Parse()
	log.SetFlags(log.Ldate | log.Ltime)

	// 1. Tìm cổng trống (8080, 8081, ...). Nếu CronFlow đã chạy sẵn thì chỉ mở trình duyệt.
	var ln net.Listener
	var actual int
	for p := *port; p < *port+11; p++ {
		l, err := net.Listen("tcp", net.JoinHostPort(*host, fmt.Sprint(p)))
		if err == nil {
			ln, actual = l, p
			break
		}
		if isCronFlow(p) {
			url := fmt.Sprintf("http://localhost:%d", p)
			log.Printf("CronFlow đã đang chạy tại %s, mở trình duyệt.", url)
			if !*noBrowser {
				openBrowser(url)
			}
			return
		}
	}
	if ln == nil {
		log.Fatalf("không tìm được cổng trống từ %d đến %d", *port, *port+10)
	}

	// 2. Cơ sở dữ liệu + 3 workflow mẫu.
	store, err := storage.Open(*dbPath)
	if err != nil {
		log.Fatalf("không mở được cơ sở dữ liệu %s: %v", *dbPath, err)
	}
	defer store.Close()
	if err := store.SeedIfFirstRun(); err != nil {
		log.Fatalf("nạp workflow mẫu: %v", err)
	}

	// 3. Bộ lập lịch Cron + WebSocket + HTTP.
	h := hub.New()
	svc := scheduler.New(store, h, fmt.Sprintf("http://127.0.0.1:%d", actual))
	if err := svc.Start(); err != nil {
		log.Fatalf("khởi động bộ lập lịch: %v", err)
	}
	srv := &http.Server{Handler: api.New(store, svc, h, cronflow.WebFS()), ReadHeaderTimeout: 10 * time.Second}

	url := fmt.Sprintf("http://localhost:%d", actual)
	log.Printf("CronFlow chạy tại %s (cơ sở dữ liệu: %s). Nhấn Ctrl+C để thoát.", url, *dbPath)
	errCh := make(chan error, 1)
	go func() { errCh <- srv.Serve(ln) }()
	if !*noBrowser {
		go func() { time.Sleep(300 * time.Millisecond); openBrowser(url) }()
	}

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt, syscall.SIGTERM)
	select {
	case <-stop:
		log.Println("đang tắt...")
	case err := <-errCh:
		log.Printf("máy chủ dừng: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = srv.Shutdown(ctx)
	svc.Stop()
}
