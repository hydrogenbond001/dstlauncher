package store

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// GameProfile stores one game server instance (Minecraft, Terraria, etc.)
// that is not DST. DST keeps its own store for backward compatibility.
type GameProfile struct {
	ID         string    `json:"id"`
	Name       string    `json:"name"`
	Kind       string    `json:"kind"` // "minecraft" / "terraria"
	GameDir    string    `json:"gameDir"`
	LaunchArgs []string  `json:"launchArgs,omitempty"`
	JavaPath   string    `json:"javaPath,omitempty"` // Minecraft only; blank = PATH
	AutoStart  bool      `json:"autoStart,omitempty"`
	CreatedAt  time.Time `json:"createdAt"`
}

// GameStore is a directory-backed registry that mirrors DSTStore.
type GameStore struct {
	mu   sync.RWMutex
	dir  string
	list []GameProfile
}

// NewGameStore prepares a store rooted at <panel>/data/<key>.
func NewGameStore(dir string) *GameStore {
	return &GameStore{dir: dir}
}

func (s *GameStore) Load() error {
	entries, err := os.ReadDir(s.dir)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.list = s.list[:0]
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		data, err := os.ReadFile(filepath.Join(s.dir, e.Name(), "meta.json"))
		if err != nil {
			continue
		}
		var p GameProfile
		if err := json.Unmarshal(data, &p); err != nil {
			continue
		}
		if p.ID == "" {
			p.ID = e.Name()
		}
		s.list = append(s.list, p)
	}
	s.sortLocked()
	return nil
}

func (s *GameStore) List() []GameProfile {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]GameProfile, len(s.list))
	copy(out, s.list)
	return out
}

func (s *GameStore) Get(id string) (GameProfile, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, p := range s.list {
		if p.ID == id {
			return p, true
		}
	}
	return GameProfile{}, false
}

func (s *GameStore) Dir(id string) string {
	return filepath.Join(s.dir, id)
}

func (s *GameStore) Add(p GameProfile) error {
	dir := s.Dir(p.ID)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(p, "", "  ")
	if err != nil {
		return err
	}
	if err := writeAtomic(filepath.Join(dir, "meta.json"), append(data, '\n')); err != nil {
		return err
	}
	s.mu.Lock()
	s.list = append(s.list, p)
	s.sortLocked()
	s.mu.Unlock()
	return nil
}

func (s *GameStore) Delete(id string) error {
	s.mu.Lock()
	idx := -1
	for i, p := range s.list {
		if p.ID == id {
			idx = i
			break
		}
	}
	if idx < 0 {
		s.mu.Unlock()
		return os.ErrNotExist
	}
	s.list = append(s.list[:idx], s.list[idx+1:]...)
	s.mu.Unlock()
	return os.RemoveAll(s.Dir(id))
}

// SetAutoStart persists the boot flag for one game instance.
func (s *GameStore) SetAutoStart(id string, on bool) error {
	s.mu.Lock()
	var next *GameProfile
	for i := range s.list {
		if s.list[i].ID == id {
			next = &s.list[i]
			break
		}
	}
	if next == nil {
		s.mu.Unlock()
		return os.ErrNotExist
	}
	next.AutoStart = on
	data, err := json.MarshalIndent(*next, "", "  ")
	s.mu.Unlock()
	if err != nil {
		return err
	}
	return writeAtomic(filepath.Join(s.Dir(id), "meta.json"), append(data, '\n'))
}

func (s *GameStore) UniqueID(name string) string {
	base := slug(name)
	s.mu.RLock()
	defer s.mu.RUnlock()
	taken := make(map[string]bool, len(s.list))
	for _, p := range s.list {
		taken[p.ID] = true
	}
	if !taken[base] {
		return base
	}
	for i := 2; ; i++ {
		candidate := base + "-" + strconv.Itoa(i)
		if !taken[candidate] {
			return candidate
		}
	}
}

func (s *GameStore) sortLocked() {
	sort.Slice(s.list, func(i, j int) bool {
		return strings.ToLower(s.list[i].Name) < strings.ToLower(s.list[j].Name)
	})
}
