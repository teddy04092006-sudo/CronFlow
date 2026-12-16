package scanner

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

type Finding struct {
	Group    string `json:"group"`
	Severity string `json:"severity"`
	Title    string `json:"title"`
	Detail   string `json:"detail"`
	Fix      string `json:"fix"`
}

type Report struct {
	Target   string            `json:"target"`
	Time     time.Time         `json:"time"`
	Score    int               `json:"score"`
	Grade    string            `json:"grade"`
	Headers  map[string]string `json:"headers"`
	TLS      map[string]string `json:"tls"`
	Findings []Finding         `json:"findings"`
	mu       sync.Mutex
}

func (r *Report) add(g, s, t, d, f string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.Findings = append(r.Findings, Finding{g, s, t, d, f})
}

// pool runs fn over items with at most n goroutines.
func pool(n int, items []string, fn func(string)) {
	ch := make(chan string)
	var wg sync.WaitGroup
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for v := range ch {
				fn(v)
			}
		}()
	}
	for _, v := range items {
		ch <- v
	}
	close(ch)
	wg.Wait()
}

var client = &http.Client{
	Timeout:       8 * time.Second,
	Transport:     &http.Transport{Proxy: http.ProxyFromEnvironment, TLSClientConfig: &tls.Config{InsecureSkipVerify: true}}, // certificate is verified in checkTLS
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

func get(ctx context.Context, u string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, "GET", u, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "NetSentinel/1.0 (authorized security check)")
	return client.Do(req)
}

func Scan(ctx context.Context, raw string, progress func(int, string)) (*Report, error) {
	if !strings.Contains(raw, "://") {
		raw = "https://" + raw
	}
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Hostname() == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return nil, errors.New("URL không hợp lệ (chỉ hỗ trợ http/https)")
	}
	base := u.Scheme + "://" + u.Host
	r := &Report{Target: base, Time: time.Now(), Headers: map[string]string{}, TLS: map[string]string{}, Findings: []Finding{}}

	progress(10, "Phân tích HTTP headers và cookie")
	res, err := get(ctx, u.String())
	if err != nil {
		return nil, errors.New("Không kết nối được: " + err.Error())
	}
	res.Body.Close()
	checkHeaders(r, res, u.Scheme == "https")

	progress(30, "Kiểm tra TLS và chứng chỉ")
	port := "443"
	if u.Scheme == "https" && u.Port() != "" {
		port = u.Port()
	} else if u.Scheme == "http" {
		r.add("TLS", "High", "Đang truy cập bằng HTTP", "Dữ liệu không được mã hóa", "Bật HTTPS và chuyển hướng 301 từ HTTP sang HTTPS.")
	}
	checkTLS(ctx, r, u.Hostname(), port)

	progress(55, "Quét cổng phổ biến")
	checkPorts(ctx, r, u.Hostname())
	progress(70, "Rà soát đường dẫn nhạy cảm")
	checkPaths(ctx, r, base)
	progress(85, "Dò subdomain")
	checkSubdomains(ctx, r, u.Hostname())
	if ctx.Err() != nil {
		return nil, errors.New("Quét bị hủy hoặc quá thời gian")
	}
	r.score()
	return r, nil
}

func checkHeaders(r *Report, res *http.Response, https bool) {
	rules := []struct{ name, sev, fix string }{
		{"Strict-Transport-Security", "High", "add_header Strict-Transport-Security \"max-age=31536000; includeSubDomains\" always;"},
		{"Content-Security-Policy", "Medium", "Content-Security-Policy: default-src 'self'; object-src 'none' (thử với Report-Only trước)."},
		{"X-Frame-Options", "Medium", "X-Frame-Options: DENY, hoặc CSP frame-ancestors 'none'."},
		{"X-Content-Type-Options", "Low", "X-Content-Type-Options: nosniff"},
		{"Referrer-Policy", "Low", "Referrer-Policy: strict-origin-when-cross-origin"},
		{"Permissions-Policy", "Low", "Permissions-Policy: camera=(), microphone=(), geolocation=()"},
	}
	for _, h := range rules {
		v := res.Header.Get(h.name)
		r.Headers[h.name] = v
		covered := h.name == "X-Frame-Options" && strings.Contains(res.Header.Get("Content-Security-Policy"), "frame-ancestors")
		if v == "" && !covered && (https || h.name != "Strict-Transport-Security") {
			r.add("Headers", h.sev, "Thiếu "+h.name, "Response không có header này", h.fix)
		}
	}
	for _, c := range res.Cookies() {
		miss := []string{}
		if !c.Secure {
			miss = append(miss, "Secure")
		}
		if !c.HttpOnly {
			miss = append(miss, "HttpOnly")
		}
		if c.SameSite == 0 || c.SameSite == http.SameSiteDefaultMode {
			miss = append(miss, "SameSite")
		}
		if len(miss) > 0 {
			r.add("Cookies", "Medium", "Cookie "+c.Name+" thiếu cờ", strings.Join(miss, ", "), "Set-Cookie: ...; Secure; HttpOnly; SameSite=Lax")
		}
	}
	for _, n := range []string{"Server", "X-Powered-By"} {
		if v := res.Header.Get(n); v != "" && (n == "X-Powered-By" || strings.ContainsAny(v, "0123456789")) {
			r.add("Headers", "Low", "Lộ thông tin qua "+n, v, "Ẩn phiên bản (nginx: server_tokens off; PHP: expose_php=Off).")
		}
	}
}

func checkTLS(ctx context.Context, r *Report, host, port string) {
	dial := func(cfg *tls.Config) (*tls.Conn, error) {
		cfg.ServerName, cfg.InsecureSkipVerify = host, true
		d := tls.Dialer{NetDialer: &net.Dialer{Timeout: 4 * time.Second}, Config: cfg}
		c, err := d.DialContext(ctx, "tcp", net.JoinHostPort(host, port))
		if err != nil {
			return nil, err
		}
		return c.(*tls.Conn), nil
	}
	c, err := dial(&tls.Config{})
	if err != nil {
		// server may only speak legacy TLS; the per-version probe below still runs
		r.TLS["Bắt tay mặc định"] = err.Error()
	} else {
		certs := c.ConnectionState().PeerCertificates
		c.Close()
		leaf := certs[0]
		days := int(time.Until(leaf.NotAfter).Hours() / 24)
		r.TLS["Issuer"] = leaf.Issuer.String()
		r.TLS["Hết hạn"] = leaf.NotAfter.Format("2006-01-02") + " (còn " + strconv.Itoa(days) + " ngày)"
		inter := x509.NewCertPool()
		for _, x := range certs[1:] {
			inter.AddCert(x)
		}
		if _, err := leaf.Verify(x509.VerifyOptions{DNSName: host, Intermediates: inter}); err != nil {
			r.TLS["Chuỗi chứng chỉ"] = err.Error()
			r.add("TLS", "Critical", "Chứng chỉ không hợp lệ", err.Error(), "Cài chứng chỉ đúng tên miền kèm đủ chuỗi trung gian (vd. Let's Encrypt fullchain.pem).")
		} else {
			r.TLS["Chuỗi chứng chỉ"] = "Hợp lệ"
			if days < 30 {
				r.add("TLS", "High", "Chứng chỉ sắp hết hạn", r.TLS["Hết hạn"], "Gia hạn và bật tự động gia hạn (certbot renew).")
			}
		}
	}
	var all []uint16
	for _, s := range append(tls.CipherSuites(), tls.InsecureCipherSuites()...) {
		all = append(all, s.ID)
	}
	for _, v := range []uint16{tls.VersionTLS10, tls.VersionTLS11, tls.VersionTLS12, tls.VersionTLS13} {
		c, err := dial(&tls.Config{MinVersion: v, MaxVersion: v, CipherSuites: all})
		if err != nil {
			r.TLS[tls.VersionName(v)] = "Không kết nối được"
			continue
		}
		id := c.ConnectionState().CipherSuite
		c.Close()
		r.TLS[tls.VersionName(v)] = "Hỗ trợ, " + tls.CipherSuiteName(id)
		if v < tls.VersionTLS12 {
			r.add("TLS", "High", "Hỗ trợ "+tls.VersionName(v), "Giao thức đã lỗi thời", "nginx: ssl_protocols TLSv1.2 TLSv1.3;")
		}
		for _, bad := range tls.InsecureCipherSuites() {
			if bad.ID == id {
				r.add("TLS", "Medium", "Cipher yếu", bad.Name, "Chỉ bật cipher ECDHE với AES-GCM hoặc CHACHA20.")
			}
		}
	}
}

func checkPorts(ctx context.Context, r *Report, host string) {
	names := map[string]string{"21": "FTP", "22": "SSH", "25": "SMTP", "80": "HTTP", "443": "HTTPS", "3306": "MySQL", "5432": "PostgreSQL", "6379": "Redis", "8080": "HTTP-alt", "27017": "MongoDB"}
	sev := map[string]string{"21": "Medium", "22": "Low", "25": "Low", "80": "Info", "443": "Info", "3306": "High", "5432": "High", "6379": "Critical", "8080": "Low", "27017": "Critical"}
	var ports []string
	for p := range names {
		ports = append(ports, p)
	}
	pool(5, ports, func(p string) {
		d := net.Dialer{Timeout: 2 * time.Second}
		if c, err := d.DialContext(ctx, "tcp", net.JoinHostPort(host, p)); err == nil {
			c.Close()
			r.add("Cổng", sev[p], "Cổng "+p+" đang mở", names[p], "Nếu không cần công khai, chặn bằng firewall hoặc chỉ cho phép IP tin cậy / VPN.")
		}
	})
}

func checkPaths(ctx context.Context, r *Report, base string) {
	pool(3, []string{"/.env", "/.git/HEAD", "/backup.zip", "/robots.txt", "/sitemap.xml"}, func(p string) {
		res, err := get(ctx, base+p)
		if err != nil {
			return
		}
		defer res.Body.Close()
		if res.StatusCode != 200 {
			return
		}
		b, _ := io.ReadAll(io.LimitReader(res.Body, 512)) // only a signature check, nothing is stored
		s := string(b)
		html := strings.HasPrefix(strings.TrimSpace(s), "<!") || strings.HasPrefix(strings.TrimSpace(s), "<html")
		switch {
		case p == "/.env" && !html && strings.Contains(s, "="), p == "/.git/HEAD" && strings.HasPrefix(s, "ref:"), p == "/backup.zip" && strings.HasPrefix(s, "PK"):
			r.add("File", "Critical", "Lộ file "+p, "Truy cập công khai được", "Xóa khỏi web root, chặn trên web server và đổi mọi khóa bí mật đã lộ.")
		case (p == "/robots.txt" || p == "/sitemap.xml") && !html:
			r.add("File", "Info", "Có "+p, "File công khai bình thường", "Đảm bảo không liệt kê đường dẫn quản trị bí mật.")
		}
	})
}

func checkSubdomains(ctx context.Context, r *Report, host string) {
	if net.ParseIP(host) != nil || !strings.Contains(host, ".") {
		return
	}
	root := strings.TrimPrefix(host, "www.")
	pool(6, []string{"api", "dev", "staging", "admin", "mail", "cdn"}, func(s string) {
		if ips, err := net.DefaultResolver.LookupHost(ctx, s+"."+root); err == nil {
			r.add("Subdomain", "Info", s+"."+root, strings.Join(ips, ", "), "Rà soát subdomain không dùng; giới hạn truy cập môi trường dev/staging/admin.")
		}
	})
}

func (r *Report) score() {
	cost := map[string]int{"Critical": 30, "High": 15, "Medium": 8, "Low": 3}
	r.Score = 100
	for _, f := range r.Findings {
		r.Score -= cost[f.Severity]
	}
	r.Score = max(r.Score, 0)
	for _, g := range []struct {
		min int
		g   string
	}{{95, "A+"}, {85, "A"}, {70, "B"}, {55, "C"}, {40, "D"}, {0, "F"}} {
		if r.Score >= g.min {
			r.Grade = g.g
			break
		}
	}
}
