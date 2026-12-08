//go:build windows

package main

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"

	"vpnx/internal/profile"
	"vpnx/internal/xcfg"
)

// Server is a saved VLESS profile.
type Server struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Link    string `json:"link"`
	Address string `json:"address"`
	SSHHost string `json:"sshHost,omitempty"`
	SSHPort int    `json:"sshPort,omitempty"`
	SSHUser string `json:"sshUser,omitempty"`
}

// State is persisted in %LOCALAPPDATA%\VPNX\state.json.
type State struct {
	Servers    []Server          `json:"servers"`
	Selected   string            `json:"selected"`
	Settings   xcfg.Settings     `json:"settings"`
	KnownHosts map[string]string `json:"knownHosts"`
}

type store struct {
	mu   sync.Mutex
	path string
	st   State
}

func newStore(dir string) *store {
	s := &store{path: filepath.Join(dir, "state.json")}
	s.st.Settings = xcfg.Defaults()
	if b, err := os.ReadFile(s.path); err == nil {
		json.Unmarshal(b, &s.st)
	}
	if s.st.KnownHosts == nil {
		s.st.KnownHosts = map[string]string{}
	}
	return s
}

func (s *store) saveLocked() error {
	b, err := json.MarshalIndent(s.st, "", "  ")
	if err != nil {
		return err
	}
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, s.path)
}

func (s *store) get() State {
	s.mu.Lock()
	defer s.mu.Unlock()
	b, _ := json.Marshal(s.st)
	var c State
	json.Unmarshal(b, &c)
	return c
}

func (s *store) update(f func(*State)) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	f(&s.st)
	return s.saveLocked()
}

func newID() string {
	b := make([]byte, 6)
	rand.Read(b)
	return hex.EncodeToString(b)
}

var linkRe = regexp.MustCompile(`vless://[^\s"'<>]+`)

// addLinks imports every vless:// link found in text. Returns the number added.
func (s *store) addLinks(text string, ssh *Server) (int, error) {
	links := linkRe.FindAllString(text, -1)
	var parsed []Server
	var firstErr error
	for _, l := range links {
		p, err := profile.Parse(l)
		if err != nil {
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		srv := Server{ID: newID(), Name: p.Name, Link: l, Address: p.Address}
		if ssh != nil {
			srv.SSHHost, srv.SSHPort, srv.SSHUser = ssh.SSHHost, ssh.SSHPort, ssh.SSHUser
		}
		parsed = append(parsed, srv)
	}
	if len(parsed) == 0 {
		if firstErr != nil {
			return 0, firstErr
		}
		return 0, errNoLinks
	}
	err := s.update(func(st *State) {
		for _, n := range parsed {
			dup := false
			for i := range st.Servers {
				if sameLink(st.Servers[i].Link, n.Link) {
					// same server, maybe with another TLS fingerprint: take the new link
					st.Servers[i].Link = n.Link
					dup = true
				}
			}
			if !dup {
				st.Servers = append(st.Servers, n)
			}
		}
		if st.Selected == "" || !st.has(st.Selected) {
			st.Selected = parsed[0].ID
			for _, x := range st.Servers {
				if sameLink(x.Link, parsed[0].Link) {
					st.Selected = x.ID
				}
			}
		}
	})
	return len(parsed), err
}

// sameLink reports whether two links are the same user on the same server
// (uuid@host:port); the newer link then replaces the older one.
func sameLink(a, b string) bool { return linkID(a) == linkID(b) }

func linkID(l string) string {
	if i := strings.IndexAny(l, "?#"); i >= 0 {
		l = l[:i]
	}
	return strings.ToLower(strings.TrimSuffix(l, "/"))
}

func (st *State) has(id string) bool {
	for _, s := range st.Servers {
		if s.ID == id {
			return true
		}
	}
	return false
}

func (st *State) selected() *Server {
	for i := range st.Servers {
		if st.Servers[i].ID == st.Selected {
			return &st.Servers[i]
		}
	}
	if len(st.Servers) > 0 {
		return &st.Servers[0]
	}
	return nil
}
