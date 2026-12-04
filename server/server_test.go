package main

import (
	"bytes"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

func makeTestPNG(w, h int) []byte {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, color.RGBA{R: 40, G: 120, B: 240, A: 255})
		}
	}
	var buf bytes.Buffer
	_ = png.Encode(&buf, img)
	return buf.Bytes()
}

func setupTestServer(t *testing.T, token string, maxItems int) (*httptest.Server, *Store) {
	t.Helper()
	dir := t.TempDir()
	store, err := NewStore(dir, maxItems, 10*time.Minute)
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	hub := NewHub()
	app := NewApp(store, hub, token, 25)
	srv := httptest.NewServer(app.Handler())
	t.Cleanup(srv.Close)
	return srv, store
}

func TestHealthAndTextFlow(t *testing.T) {
	srv, _ := setupTestServer(t, "", 10)

	// 1. Health
	res, err := http.Get(srv.URL + "/api/health")
	if err != nil {
		t.Fatalf("health: %v", err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		t.Fatalf("health status = %d", res.StatusCode)
	}

	// 2. Post text
	body := strings.NewReader(`{"text":"hello n1","sender":"Windows"}`)
	res2, err := http.Post(srv.URL+"/api/text", "application/json", body)
	if err != nil {
		t.Fatalf("post text: %v", err)
	}
	defer res2.Body.Close()
	if res2.StatusCode != http.StatusCreated {
		t.Fatalf("post text status = %d", res2.StatusCode)
	}
	var created ClipItem
	if err := json.NewDecoder(res2.Body).Decode(&created); err != nil {
		t.Fatalf("decode created: %v", err)
	}
	if created.Text != "hello n1" || created.Sender != "Windows" {
		t.Fatalf("unexpected created: %+v", created)
	}

	// 3. List
	res3, err := http.Get(srv.URL + "/api/items")
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	defer res3.Body.Close()
	var listResp struct {
		Items []ClipItem `json:"items"`
	}
	if err := json.NewDecoder(res3.Body).Decode(&listResp); err != nil {
		t.Fatalf("decode list: %v", err)
	}
	if len(listResp.Items) != 1 || listResp.Items[0].ID != created.ID {
		t.Fatalf("unexpected list: %+v", listResp.Items)
	}

	// 4. Delete single
	reqDel, _ := http.NewRequest(http.MethodDelete, srv.URL+"/api/items/"+created.ID, nil)
	resDel, err := http.DefaultClient.Do(reqDel)
	if err != nil {
		t.Fatalf("delete: %v", err)
	}
	resDel.Body.Close()
	if resDel.StatusCode != http.StatusNoContent {
		t.Fatalf("delete status = %d", resDel.StatusCode)
	}
}

func TestImageUploadThumbnailAndPathTraversal(t *testing.T) {
	srv, store := setupTestServer(t, "", 10)

	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	_ = mw.WriteField("sender", "iOS")
	part, err := mw.CreateFormFile("file", "shot.png")
	if err != nil {
		t.Fatal(err)
	}
	_, _ = part.Write(makeTestPNG(960, 600))
	_ = mw.Close()

	res, err := http.Post(srv.URL+"/api/image", mw.FormDataContentType(), &body)
	if err != nil {
		t.Fatalf("post image: %v", err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusCreated {
		t.Fatalf("post image status = %d", res.StatusCode)
	}
	var item ClipItem
	if err := json.NewDecoder(res.Body).Decode(&item); err != nil {
		t.Fatal(err)
	}
	if item.Width != 960 || item.Height != 600 {
		t.Fatalf("unexpected dimensions: %dx%d", item.Width, item.Height)
	}
	if item.ThumbURL == "" || item.ThumbURL == item.ImageURL {
		t.Fatalf("expected separate thumbnail, got %s", item.ThumbURL)
	}

	// Fetch thumbnail
	resThumb, err := http.Get(srv.URL + item.ThumbURL)
	if err != nil {
		t.Fatal(err)
	}
	resThumb.Body.Close()
	if resThumb.StatusCode != http.StatusOK {
		t.Fatalf("thumb status = %d", resThumb.StatusCode)
	}

	// Path traversal attempt
	resBad, err := http.Get(srv.URL + "/api/files/..%2Fitems.json")
	if err != nil {
		t.Fatal(err)
	}
	resBad.Body.Close()
	if resBad.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400 on traversal, got %d", resBad.StatusCode)
	}

	// Clear all deletes files
	reqClr, _ := http.NewRequest(http.MethodDelete, srv.URL+"/api/items", nil)
	resClr, err := http.DefaultClient.Do(reqClr)
	if err != nil {
		t.Fatal(err)
	}
	resClr.Body.Close()
	if resClr.StatusCode != http.StatusNoContent {
		t.Fatalf("clear status = %d", resClr.StatusCode)
	}
	entries, err := os.ReadDir(store.FilesDir())
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("expected files cleaned, found %d", len(entries))
	}
}

func TestTokenAuthAndEvictionAndWS(t *testing.T) {
	srv, _ := setupTestServer(t, "secret123", 2)

	// Unauthorized
	res, err := http.Get(srv.URL + "/api/items")
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d", res.StatusCode)
	}

	// Connect WS with token query
	wsURL := "ws" + strings.TrimPrefix(srv.URL, "http") + "/ws?token=secret123"
	conn, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil {
		t.Fatalf("ws dial: %v", err)
	}
	defer conn.Close()

	// Add 3 items with X-Token header -> maxItems=2 should evict oldest
	for _, msg := range []string{"m1", "m2", "m3"} {
		req, _ := http.NewRequest(http.MethodPost, srv.URL+"/api/text", strings.NewReader(`{"text":"`+msg+`","sender":"iOS"}`))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Token", "secret123")
		r, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		r.Body.Close()
		if r.StatusCode != http.StatusCreated {
			t.Fatalf("post %s status = %d", msg, r.StatusCode)
		}
	}

	// Verify WS received item_created
	_, rawMsg, err := conn.ReadMessage()
	if err != nil {
		t.Fatalf("ws read: %v", err)
	}
	if !strings.Contains(string(rawMsg), `"item_created"`) {
		t.Fatalf("unexpected ws msg: %s", string(rawMsg))
	}

	// Verify maxItems=2
	reqList, _ := http.NewRequest(http.MethodGet, srv.URL+"/api/items", nil)
	reqList.Header.Set("X-Token", "secret123")
	rList, err := http.DefaultClient.Do(reqList)
	if err != nil {
		t.Fatal(err)
	}
	defer rList.Body.Close()
	var listResp struct {
		Items []ClipItem `json:"items"`
	}
	_ = json.NewDecoder(rList.Body).Decode(&listResp)
	if len(listResp.Items) != 2 || listResp.Items[0].Text != "m3" || listResp.Items[1].Text != "m2" {
		t.Fatalf("unexpected items after eviction: %+v", listResp.Items)
	}
	_ = filepath.Join("", "")
}

func TestAutoExpireTTL(t *testing.T) {
	dir := t.TempDir()
	store, err := NewStore(dir, 10, 120*time.Millisecond)
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	hub := NewHub()
	app := NewApp(store, hub, "", 25)
	srv := httptest.NewServer(app.Handler())
	defer srv.Close()

	// Upload text
	resText, err := http.Post(srv.URL+"/api/text", "application/json", strings.NewReader(`{"text":"temp","sender":"iOS"}`))
	if err != nil {
		t.Fatal(err)
	}
	resText.Body.Close()

	// Upload image
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	part, _ := mw.CreateFormFile("file", "tmp.png")
	_, _ = part.Write(makeTestPNG(600, 400))
	_ = mw.Close()
	resImg, err := http.Post(srv.URL+"/api/image", mw.FormDataContentType(), &body)
	if err != nil {
		t.Fatal(err)
	}
	resImg.Body.Close()

	if store.Count() != 2 {
		t.Fatalf("expected 2 items before expiry, got %d", store.Count())
	}

	time.Sleep(180 * time.Millisecond)

	removedIDs, err := store.PruneExpired(time.Now().UTC())
	if err != nil {
		t.Fatalf("PruneExpired: %v", err)
	}
	if len(removedIDs) != 2 {
		t.Fatalf("expected 2 expired items removed, got %d", len(removedIDs))
	}
	if store.Count() != 0 {
		t.Fatalf("expected 0 items after expiry, got %d", store.Count())
	}
	entries, err := os.ReadDir(store.FilesDir())
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("expected expired image files deleted, found %d", len(entries))
	}
}
