package warp

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"time"
)

type Device struct {
	Name        string    `json:"name"`
	PrivateKey  string    `json:"privateKey"`
	PublicKey   string    `json:"publicKey"`
	IP          string    `json:"ip"`
	IPv6        string    `json:"ipv6"`
	Server      string    `json:"server"`
	Port        int       `json:"port"`
	Network     string    `json:"network"`
	CreatedAt   time.Time `json:"createdAt"`
	LastTestAt  time.Time `json:"lastTestAt,omitempty"`
	LastDelayMs int64     `json:"lastDelayMs,omitempty"`
	LastError   string    `json:"lastError,omitempty"`
}

type State struct {
	Enabled bool    `json:"enabled"`
	Device  *Device `json:"device,omitempty"`
}

type PublicDevice struct {
	Name        string     `json:"name"`
	IP          string     `json:"ip"`
	IPv6        string     `json:"ipv6"`
	Server      string     `json:"server"`
	Port        int        `json:"port"`
	Network     string     `json:"network"`
	CreatedAt   time.Time  `json:"createdAt"`
	LastTestAt  *time.Time `json:"lastTestAt,omitempty"`
	LastDelayMs *int64     `json:"lastDelayMs,omitempty"`
	LastError   string     `json:"lastError,omitempty"`
}

type Status struct {
	Enabled bool          `json:"enabled"`
	Device  *PublicDevice `json:"device"`
}

type Store struct {
	mu      sync.RWMutex
	dataDir string
	path    string
	state   State
}

func Open(dataDir string) (*Store, error) {
	s := &Store{dataDir: dataDir, path: filepath.Join(dataDir, "warp", "devices.json")}
	b, err := os.ReadFile(s.path)
	if errors.Is(err, os.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(b, &s.state); err != nil {
		return nil, err
	}
	if info, err := os.Stat(s.path); err == nil && info.Mode().Perm()&0o077 != 0 {
		_ = os.Chmod(s.path, 0o600)
	}
	if s.state.Device != nil && s.state.Device.Network == "" {
		s.state.Device.Network = "h3"
	}
	return s, nil
}

func (s *Store) Snapshot() State {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return cloneState(s.state)
}

func (s *Store) Save(state State) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	old := s.state
	s.state = cloneState(state)
	if err := s.saveLocked(); err != nil {
		s.state = old
		return err
	}
	return nil
}

func (s *Store) Delete() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.state = State{}
	if err := os.Remove(s.path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

func (s *Store) SetEnabled(enabled bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	old := s.state.Enabled
	s.state.Enabled = enabled
	if err := s.saveLocked(); err != nil {
		s.state.Enabled = old
		return err
	}
	return nil
}

func (s *Store) PublicStatus() Status {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := Status{Enabled: s.state.Enabled}
	if s.state.Device != nil {
		d := s.state.Device
		public := &PublicDevice{Name: d.Name, IP: d.IP, IPv6: d.IPv6, Server: d.Server, Port: d.Port, Network: d.Network, CreatedAt: d.CreatedAt, LastError: d.LastError}
		if !d.LastTestAt.IsZero() {
			value := d.LastTestAt
			public.LastTestAt = &value
		}
		if d.LastDelayMs != 0 {
			value := d.LastDelayMs
			public.LastDelayMs = &value
		}
		out.Device = public
	}
	return out
}

func (s *Store) UpdateDevice(fn func(*Device)) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.state.Device == nil {
		return errors.New("WARP 设备不存在")
	}
	old := *s.state.Device
	fn(s.state.Device)
	if err := s.saveLocked(); err != nil {
		*s.state.Device = old
		return err
	}
	return nil
}

func (s *Store) saveLocked() error {
	if err := os.MkdirAll(filepath.Dir(s.path), 0o700); err != nil {
		return err
	}
	_ = os.Chmod(filepath.Dir(s.path), 0o700)
	b, err := json.MarshalIndent(s.state, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.OpenFile(s.path+".tmp", os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if _, err = tmp.Write(b); err != nil {
		_ = tmp.Close()
		return err
	}
	if err = tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return err
	}
	if err = tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err = tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmpName, s.path)
}

func cloneState(in State) State {
	out := in
	if in.Device != nil {
		d := *in.Device
		out.Device = &d
	}
	return out
}
