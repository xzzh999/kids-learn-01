package main

import (
	"context"
	"embed"
	"flag"
	"fmt"
	"io/fs"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"
)

//go:embed static
var content embed.FS

func main() {
	addr := flag.String("addr", ":8080", "监听地址，例如 :8080")
	cert := flag.String("cert", "", "TLS 证书文件（与 -key 一起使用即启用 HTTPS）")
	key := flag.String("key", "", "TLS 私钥文件")
	dir := flag.String("dir", "", "可选：用外部目录代替内置页面，改完刷新即生效")
	flag.Parse()

	var root fs.FS
	if *dir != "" {
		root = os.DirFS(*dir)
	} else {
		sub, err := fs.Sub(content, "static")
		if err != nil {
			log.Fatal(err)
		}
		root = sub
	}

	files := http.FileServer(http.FS(root))
	mux := http.NewServeMux()
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, _ *http.Request) { fmt.Fprint(w, "ok") })
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		switch r.URL.Path {
		case "/", "/index.html", "/sw.js", "/manifest.json":
			h.Set("Cache-Control", "no-cache") // 页面和 Service Worker 每次都校验，更新后立即生效
		default:
			h.Set("Cache-Control", "public, max-age=86400")
		}
		if r.URL.Path == "/manifest.json" {
			h.Set("Content-Type", "application/manifest+json")
		}
		files.ServeHTTP(w, r)
	})

	srv := &http.Server{
		Addr:              *addr,
		Handler:           mux,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       120 * time.Second,
	}

	useTLS := *cert != "" && *key != ""
	scheme := "http"
	if useTLS {
		scheme = "https"
	}
	printURLs(scheme, *addr)
	if !useTLS {
		log.Println("提示：HTTP 下可以“添加到主屏幕”全屏使用，但离线缓存需要 HTTPS（见 -cert / -key）")
	}

	go func() {
		var err error
		if useTLS {
			err = srv.ListenAndServeTLS(*cert, *key)
		} else {
			err = srv.ListenAndServe()
		}
		if err != nil && err != http.ErrServerClosed {
			log.Fatal(err)
		}
	}()

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt, syscall.SIGTERM)
	<-stop
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = srv.Shutdown(ctx)
}

func printURLs(scheme, addr string) {
	_, port, err := net.SplitHostPort(addr)
	if err != nil {
		port = "8080"
	}
	log.Println("小小打字家已启动，在 iPad 的 Safari 里打开：")
	if ifs, err := net.InterfaceAddrs(); err == nil {
		for _, a := range ifs {
			if n, ok := a.(*net.IPNet); ok && !n.IP.IsLoopback() && n.IP.To4() != nil {
				log.Printf("  %s://%s:%s/", scheme, n.IP, port)
			}
		}
	}
	log.Printf("  %s://localhost:%s/ （本机）", scheme, port)
}
