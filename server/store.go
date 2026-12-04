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
	ExpiresAt string `json:"expiresAt,omitempty"`

	imageFile string
	thumbFile string
}

type Store struct {
	mu       sync.RWMutex
	dataDir  string
	filesDir string
	metaPath string
	maxItems int
	ttl      time.Duration
	items    []ClipItem
}

func NewStore(dataDir string, maxItems int, ttl time.Duration) (*Store, error) {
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
		ttl:      ttl,
	}
	if err := s.load(); err != nil {
		return nil, err
	}
	return s, nil
}

func (s *Store) TTL() time.Duration {
	return s.ttl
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
	if s.ttl > 0 {
		_, _ = s.PruneExpired(time.Now().UTC())
	}
	return nil
}

func (s *Store) isExpired(item ClipItem, now time.Time) bool {
	if s.ttl <= 0 {
		return false
	}
	if item.ExpiresAt != "" {
		if exp, err := time.Parse(time.RFC3339Nano, item.ExpiresAt); err == nil {
			return !now.Before(exp)
		}
	}
	if item.CreatedAt != "" {
		if created, err := time.Parse(time.RFC3339Nano, item.CreatedAt); err == nil {
			return !now.Before(created.Add(s.ttl))
		}
	}
	return false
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
	now := time.Now().UTC()
	out := make([]ClipItem, 0, len(s.items))
	for _, it := range s.items {
		if s.isExpired(it, now) {
			continue
		}
		out = append(out, it)
		if limit > 0 && len(out) >= limit {
			break
		}
	}
	return out
}

func (s *Store) Count() int {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.ttl <= 0 {
		return len(s.items)
	}
	now := time.Now().UTC()
	count := 0
	for _, it := range s.items {
		if !s.isExpired(it, now) {
			count++
		}
	}
	return count
}

func (s *Store) Add(item ClipItem) (ClipItem, error) {
	now := time.Now().UTC()
	if item.ID == "" {
		item.ID = newItemID()
	}
	if item.CreatedAt == "" {
		item.CreatedAt = now.Format(time.RFC3339Nano)
	}
	if s.ttl > 0 && item.ExpiresAt == "" {
		item.ExpiresAt = now.Add(s.ttl).Format(time.RFC3339Nano)
	}
	if item.Sender == "" {
		item.Sender = "Unknown"
	}
	item.imageFile = baseFileName(item.ImageURL)
	item.thumbFile = baseFileName(item.ThumbURL)

	s.mu.Lock()
	defer s.mu.Unlock()

	var evicted []ClipItem
	if s.ttl > 0 {
		kept := make([]ClipItem, 0, len(s.items)+1)
		kept = append(kept, item)
		for _, it := range s.items {
			if s.isExpired(it, now) {
				evicted = append(evicted, it)
			} else {
				kept = append(kept, it)
			}
		}
		s.items = kept
	} else {
		s.items = append([]ClipItem{item}, s.items...)
	}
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

func (s *Store) PruneExpired(now time.Time) ([]string, error) {
	if s.ttl <= 0 {
		return nil, nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	var expired []ClipItem
	kept := make([]ClipItem, 0, len(s.items))
	for _, it := range s.items {
		if s.isExpired(it, now) {
			expired = append(expired, it)
		} else {
			kept = append(kept, it)
		}
	}
	if len(expired) == 0 {
		return nil, nil
	}
	s.items = kept
	if err := s.saveLocked(); err != nil {
		return nil, err
	}
	ids := make([]string, 0, len(expired))
	for _, old := range expired {
		s.removeItemFiles(old)
		ids = append(ids, old.ID)
	}
	return ids, nil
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
