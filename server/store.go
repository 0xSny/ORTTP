package main

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"
)

const (
	KindText  = "text"
	KindImage = "image"
)

type ClipItem struct {
	ID        string `json:"id"`
	Kind      string `json:"kind"`
	Text      string `json:"text,omitempty"`
	ImageURL  string `json:"imageUrl,omitempty"`
	ThumbURL  string `json:"thumbUrl,omitempty"`
	MimeType  string `json:"mimeType,omitempty"`
	FileName  string `json:"fileName,omitempty"`
	Size      int64  `json:"size,omitempty"`
	Width     int    `json:"width,omitempty"`
	Height    int    `json:"height,omitempty"`
	Sender    string `json:"sender"`
	CreatedAt string `json:"createdAt"`

	imageFile string
	thumbFile string
}

type Store struct {
	mu       sync.RWMutex
	dataDir  string
	filesDir string
	metaPath string
	maxItems int
	items    []ClipItem
}

func NewStore(dataDir string, maxItems int) (*Store, error) {
	if maxItems <= 0 {
		maxItems = 100
	}
	filesDir := filepath.Join(dataDir, "files")
	if err := os.MkdirAll(filesDir, 0o755); err != nil {
		return nil, err
	}
	s := &Store{
		dataDir:  dataDir,
		filesDir: filesDir,
		metaPath: filepath.Join(dataDir, "items.json"),
		maxItems: maxItems,
	}
	if err := s.load(); err != nil {
		return nil, err
	}
	return s, nil
}

func (s *Store) FilesDir() string {
	return s.filesDir
}

func (s *Store) load() error {
	raw, err := os.ReadFile(s.metaPath)
	if err != nil {
		if os.IsNotExist(err) {
			s.items = []ClipItem{}
			return nil
		}
		return err
	}
	var items []ClipItem
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &items); err != nil {
			return err
		}
	}
	for i := range items {
		items[i].imageFile = baseFileName(items[i].ImageURL)
		items[i].thumbFile = baseFileName(items[i].ThumbURL)
	}
	s.items = items
	return nil
}

func baseFileName(u string) string {
	if u == "" {
		return ""
	}
	return filepath.Base(u)
}

func (s *Store) saveLocked() error {
	data, err := json.MarshalIndent(s.items, "", "  ")
	if err != nil {
		return err
	}
	tmpPath := s.metaPath + ".tmp"
	if err := os.WriteFile(tmpPath, data, 0o644); err != nil {
		return err
	}
	return os.Rename(tmpPath, s.metaPath)
}

func (s *Store) removeItemFiles(item ClipItem) {
	if item.imageFile != "" {
		_ = os.Remove(filepath.Join(s.filesDir, item.imageFile))
	}
	if item.thumbFile != "" && item.thumbFile != item.imageFile {
		_ = os.Remove(filepath.Join(s.filesDir, item.thumbFile))
	}
}

func (s *Store) List(limit int) []ClipItem {
	s.mu.RLock()
	defer s.mu.RUnlock()
	n := len(s.items)
	if limit > 0 && limit < n {
		n = limit
	}
	out := make([]ClipItem, n)
	copy(out, s.items[:n])
	return out
}

func (s *Store) Count() int {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return len(s.items)
}

func (s *Store) Add(item ClipItem) (ClipItem, error) {
	if item.ID == "" {
		item.ID = newItemID()
	}
	if item.CreatedAt == "" {
		item.CreatedAt = time.Now().UTC().Format(time.RFC3339Nano)
	}
	if item.Sender == "" {
		item.Sender = "Unknown"
	}
	item.imageFile = baseFileName(item.ImageURL)
	item.thumbFile = baseFileName(item.ThumbURL)

	s.mu.Lock()
	defer s.mu.Unlock()

	s.items = append([]ClipItem{item}, s.items...)
	var evicted []ClipItem
	if len(s.items) > s.maxItems {
		evicted = append(evicted, s.items[s.maxItems:]...)
		s.items = append([]ClipItem(nil), s.items[:s.maxItems]...)
	}
	if err := s.saveLocked(); err != nil {
		return ClipItem{}, err
	}
	for _, old := range evicted {
		s.removeItemFiles(old)
	}
	return item, nil
}

func (s *Store) Delete(id string) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	idx := -1
	for i := range s.items {
		if s.items[i].ID == id {
			idx = i
			break
		}
	}
	if idx < 0 {
		return false, nil
	}
	removed := s.items[idx]
	s.items = append(s.items[:idx], s.items[idx+1:]...)
	if err := s.saveLocked(); err != nil {
		return false, err
	}
	s.removeItemFiles(removed)
	return true, nil
}

func (s *Store) Clear() error {
	s.mu.Lock()
	defer s.mu.Unlock()

	old := s.items
	s.items = []ClipItem{}
	if err := s.saveLocked(); err != nil {
		return err
	}
	for _, item := range old {
		s.removeItemFiles(item)
	}
	return nil
}

func newItemID() string {
	var b [4]byte
	_, _ = rand.Read(b[:])
	return fmt.Sprintf("%d-%s", time.Now().UnixMilli(), hex.EncodeToString(b[:]))
}
