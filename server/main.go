package main

import (
	"context"
	"flag"
	"log"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"
)

func envStr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func envInt(key string, fallback int) int {
	if v := os.Getenv(key); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			return n
		}
	}
	return fallback
}

func main() {
	addr := flag.String("addr", envStr("ORTTP_ADDR", ":8765"), "HTTP listen address")
	dataDir := flag.String("data", envStr("ORTTP_DATA_DIR", "./data"), "Directory to store items and uploaded files")
	token := flag.String("token", envStr("ORTTP_TOKEN", ""), "Optional shared secret token")
	maxItems := flag.Int("max-items", envInt("ORTTP_MAX_ITEMS", 100), "Maximum number of retained items")
	maxUploadMB := flag.Int("max-upload-mb", envInt("ORTTP_MAX_UPLOAD_MB", 25), "Maximum image upload size in MB")
	flag.Parse()

	store, err := NewStore(*dataDir, *maxItems)
	if err != nil {
		log.Fatalf("init store: %v", err)
	}
	hub := NewHub()
	app := NewApp(store, hub, *token, int64(*maxUploadMB))

	srv := &http.Server{
		Addr:              *addr,
		Handler:           app.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
	}

	go func() {
		log.Printf("ORTTP server v%s listening on %s (data=%s, maxItems=%d, auth=%v)",
			serverVersion, *addr, *dataDir, *maxItems, *token != "")
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatalf("listen: %v", err)
		}
	}()

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt, syscall.SIGTERM)
	<-stop

	log.Println("shutting down server...")
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := srv.Shutdown(ctx); err != nil {
		log.Printf("shutdown error: %v", err)
	}
}
