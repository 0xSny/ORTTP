package main

import (
	"crypto/subtle"
	"embed"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

//go:embed web/index.html
var webFS embed.FS

const serverVersion = "1.1.0"

var safeFileNameRe = regexp.MustCompile(`^[a-zA-Z0-9._-]+$`)

type App struct {
	store       *Store
	hub         *Hub
	token       string
	maxUploadMB int64
}

func NewApp(store *Store, hub *Hub, token string, maxUploadMB int64) *App {
	if maxUploadMB <= 0 {
		maxUploadMB = 25
	}
	return &App{
		store:       store,
		hub:         hub,
		token:       strings.TrimSpace(token),
		maxUploadMB: maxUploadMB,
	}
}

func (a *App) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/", a.handleIndex)
	mux.HandleFunc("/api/health", a.handleHealth)
	mux.HandleFunc("/api/items", a.withAuth(a.handleItems))
	mux.HandleFunc("/api/items/", a.withAuth(a.handleItemByID))
	mux.HandleFunc("/api/text", a.withAuth(a.handlePostText))
	mux.HandleFunc("/api/image", a.withAuth(a.handlePostImage))
	mux.HandleFunc("/api/files/", a.withAuth(a.handleGetFile))
	mux.HandleFunc("/ws", a.withAuth(a.hub.ServeWS))
	return a.withCORS(mux)
}

func (a *App) withCORS(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, DELETE, OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type, X-Token")
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (a *App) withAuth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if a.token != "" {
			got := strings.TrimSpace(r.Header.Get("X-Token"))
			if got == "" {
				got = strings.TrimSpace(r.URL.Query().Get("token"))
			}
			if subtle.ConstantTimeCompare([]byte(got), []byte(a.token)) != 1 {
				writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
				return
			}
		}
		next(w, r)
	}
}

func (a *App) handleIndex(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" {
		http.NotFound(w, r)
		return
	}
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	data, err := webFS.ReadFile("web/index.html")
	if err != nil {
		http.Error(w, "web ui not found", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = w.Write(data)
}

func (a *App) handleHealth(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":           true,
		"version":      serverVersion,
		"authRequired": a.token != "",
		"itemCount":    a.store.Count(),
		"ttlMinutes":   int(a.store.TTL() / time.Minute),
	})
}

func (a *App) handleItems(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		limit := 100
		if rawLimit := r.URL.Query().Get("limit"); rawLimit != "" {
			if parsed, err := strconv.Atoi(rawLimit); err == nil && parsed > 0 {
				limit = parsed
			}
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"items": a.store.List(limit),
		})
	case http.MethodDelete:
		if err := a.store.Clear(); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		a.hub.Broadcast(map[string]any{"type": "items_cleared"})
		w.WriteHeader(http.StatusNoContent)
	default:
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
	}
}

func (a *App) handleItemByID(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodDelete {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
		return
	}
	id := strings.TrimPrefix(r.URL.Path, "/api/items/")
	id = strings.TrimSpace(id)
	if id == "" || strings.Contains(id, "/") {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid id"})
		return
	}
	deleted, err := a.store.Delete(id)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	if !deleted {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "not found"})
		return
	}
	a.hub.Broadcast(map[string]any{
		"type": "item_deleted",
		"id":   id,
	})
	w.WriteHeader(http.StatusNoContent)
}

func (a *App) handlePostText(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 2*1024*1024)
	var req struct {
		Text   string `json:"text"`
		Sender string `json:"sender"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json"})
		return
	}
	if strings.TrimSpace(req.Text) == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "text is required"})
		return
	}
	item, err := a.store.Add(ClipItem{
		Kind:   KindText,
		Text:   req.Text,
		Size:   int64(len(req.Text)),
		Sender: strings.TrimSpace(req.Sender),
	})
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	a.hub.Broadcast(map[string]any{
		"type": "item_created",
		"item": item,
	})
	writeJSON(w, http.StatusCreated, item)
}

func (a *App) handlePostImage(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
		return
	}
	maxBytes := a.maxUploadMB * 1024 * 1024
	r.Body = http.MaxBytesReader(w, r.Body, maxBytes+1024*1024)
	if err := r.ParseMultipartForm(maxBytes); err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			writeJSON(w, http.StatusRequestEntityTooLarge, map[string]string{"error": "file too large"})
			return
		}
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid multipart form"})
		return
	}
	defer func() {
		if r.MultipartForm != nil {
			_ = r.MultipartForm.RemoveAll()
		}
	}()

	file, header, err := r.FormFile("file")
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "file field is required"})
		return
	}
	defer file.Close()

	raw, err := io.ReadAll(io.LimitReader(file, maxBytes+1))
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "failed to read upload"})
		return
	}
	if int64(len(raw)) > maxBytes {
		writeJSON(w, http.StatusRequestEntityTooLarge, map[string]string{"error": "file exceeds size limit"})
		return
	}
	if len(raw) == 0 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "empty file"})
		return
	}

	id := newItemID()
	ext := strings.ToLower(filepath.Ext(header.Filename))
	detectedType := http.DetectContentType(raw)
	if ext == "" || !isSafeExt(ext) {
		ext = extFromMime(detectedType)
	}
	mimeType := header.Header.Get("Content-Type")
	if mimeType == "" || mimeType == "application/octet-stream" {
		if byExt := mime.TypeByExtension(ext); byExt != "" {
			mimeType = byExt
		} else {
			mimeType = detectedType
		}
	}

	origName := id + ext
	origPath := filepath.Join(a.store.FilesDir(), origName)
	if err := os.WriteFile(origPath, raw, 0o644); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}

	wPx, hPx, thumbName := buildThumbnail(raw, a.store.FilesDir(), id+"_thumb.jpg")
	imageURL := "/api/files/" + origName
	thumbURL := imageURL
	if thumbName != "" {
		thumbURL = "/api/files/" + thumbName
	}

	sender := strings.TrimSpace(r.FormValue("sender"))
	caption := strings.TrimSpace(r.FormValue("text"))
	origFileName := filepath.Base(header.Filename)
	if origFileName == "." || origFileName == "/" || origFileName == "" {
		origFileName = origName
	}

	item, err := a.store.Add(ClipItem{
		ID:       id,
		Kind:     KindImage,
		Text:     caption,
		ImageURL: imageURL,
		ThumbURL: thumbURL,
		MimeType: mimeType,
		FileName: origFileName,
		Size:     int64(len(raw)),
		Width:    wPx,
		Height:   hPx,
		Sender:   sender,
	})
	if err != nil {
		_ = os.Remove(origPath)
		if thumbName != "" {
			_ = os.Remove(filepath.Join(a.store.FilesDir(), thumbName))
		}
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	a.hub.Broadcast(map[string]any{
		"type": "item_created",
		"item": item,
	})
	writeJSON(w, http.StatusCreated, item)
}

func (a *App) handleGetFile(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
		return
	}
	rawName := strings.TrimPrefix(r.URL.Path, "/api/files/")
	if rawName == "" || strings.Contains(rawName, "/") || strings.Contains(rawName, `\`) || strings.Contains(rawName, "..") || !safeFileNameRe.MatchString(rawName) {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid file name"})
		return
	}
	cleanName := filepath.Base(rawName)
	targetPath := filepath.Join(a.store.FilesDir(), cleanName)
	info, err := os.Stat(targetPath)
	if err != nil || info.IsDir() {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	http.ServeFile(w, r, targetPath)
}

func isSafeExt(ext string) bool {
	switch ext {
	case ".png", ".jpg", ".jpeg", ".gif", ".webp", ".bmp", ".heic", ".heif":
		return true
	default:
		return false
	}
}

func extFromMime(mimeType string) string {
	switch {
	case strings.Contains(mimeType, "png"):
		return ".png"
	case strings.Contains(mimeType, "jpeg"):
		return ".jpg"
	case strings.Contains(mimeType, "gif"):
		return ".gif"
	case strings.Contains(mimeType, "webp"):
		return ".webp"
	default:
		return ".png"
	}
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
