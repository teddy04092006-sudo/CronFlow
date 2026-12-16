package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"io/fs"
	"log"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"netsentinel"
	"netsentinel/internal/scanner"

	"github.com/gofiber/fiber/v2"
	"github.com/gofiber/fiber/v2/middleware/filesystem"
	"github.com/gofiber/websocket/v2"
	_ "github.com/ncruces/go-sqlite3/driver"
	_ "github.com/ncruces/go-sqlite3/embed"
)

func main() {
	exe, _ := os.Executable()
	db, err := sql.Open("sqlite3", filepath.Join(filepath.Dir(exe), "netsentinel.db"))
	if err != nil {
		log.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	if _, err := db.Exec(`CREATE TABLE IF NOT EXISTS scans(id INTEGER PRIMARY KEY, target TEXT, score INT, created TEXT, report TEXT)`); err != nil {
		log.Fatal(err)
	}

	ln, err := net.Listen("tcp4", "127.0.0.1:8080")
	if err != nil {
		if ln, err = net.Listen("tcp4", "127.0.0.1:0"); err != nil {
			log.Fatal(err)
		}
	}
	_, port, _ := net.SplitHostPort(ln.Addr().String())
	app := fiber.New(fiber.Config{DisableStartupMessage: true})
	// loopback only, and reject foreign Host/Origin (DNS rebinding, cross-site WebSocket)
	app.Use(func(c *fiber.Ctx) error {
		h, o := c.Hostname(), c.Get("Origin")
		ok := h == "localhost:"+port || h == "127.0.0.1:"+port
		if !ok || (o != "" && o != "http://"+h) {
			return c.SendStatus(403)
		}
		return c.Next()
	})

	var busy sync.Mutex
	app.Get("/ws", websocket.New(func(c *websocket.Conn) {
		var req struct{ URL string }
		if c.ReadJSON(&req) != nil {
			return
		}
		if !busy.TryLock() {
			c.WriteJSON(fiber.Map{"error": "Đang có một lần quét khác"})
			return
		}
		defer busy.Unlock()
		ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
		defer cancel()
		rep, err := scanner.Scan(ctx, req.URL, func(p int, s string) { c.WriteJSON(fiber.Map{"progress": p, "step": s}) })
		if err != nil {
			c.WriteJSON(fiber.Map{"error": err.Error()})
			return
		}
		b, _ := json.Marshal(rep)
		if _, err := db.Exec(`INSERT INTO scans(target,score,created,report) VALUES(?,?,?,?)`, rep.Target, rep.Score, rep.Time.Format("2006-01-02 15:04"), string(b)); err != nil {
			log.Println(err)
		}
		c.WriteJSON(fiber.Map{"progress": 100, "report": rep})
	}))

	app.Get("/api/history", func(c *fiber.Ctx) error {
		rows, err := db.Query(`SELECT id,target,score,created FROM scans ORDER BY id DESC LIMIT 20`)
		if err != nil {
			return err
		}
		defer rows.Close()
		out := []fiber.Map{}
		for rows.Next() {
			var id, score int
			var t, at string
			if err := rows.Scan(&id, &t, &score, &at); err != nil {
				return err
			}
			out = append(out, fiber.Map{"id": id, "target": t, "score": score, "created": at})
		}
		return c.JSON(out)
	})
	app.Get("/api/scan/:id", func(c *fiber.Ctx) error {
		var s string
		if db.QueryRow(`SELECT report FROM scans WHERE id=?`, c.Params("id")).Scan(&s) != nil {
			return c.SendStatus(404)
		}
		return c.Type("json").SendString(s)
	})
	web, _ := fs.Sub(netsentinel.Web, "web")
	app.Use("/", filesystem.New(filesystem.Config{Root: http.FS(web)}))

	url := "http://localhost:" + port
	log.Println("NetSentinel:", url, "(đóng cửa sổ này để thoát)")
	if runtime.GOOS == "windows" && !strings.Contains(strings.Join(os.Args, " "), "--no-browser") {
		exec.Command("rundll32", "url.dll,FileProtocolHandler", url).Start()
	}
	log.Fatal(app.Listener(ln))
}
