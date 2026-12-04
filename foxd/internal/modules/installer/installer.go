// Package installer (module) : installeur web de la session live - liste des disques, lancement de
// l'installation par foxd-helper, progression publiée sur « installer.state ».
package installer

import (
	"context"
	"net/http"
	"sync"
	"time"

	"crazyfox/foxd/internal/api"
	"crazyfox/foxd/internal/bus"
	"crazyfox/foxd/internal/helper"
	inst "crazyfox/foxd/internal/installer"
)

// State : avancement de l'installation.
type State struct {
	Running bool    `json:"running"`
	Percent float64 `json:"percent"`
	Step    string  `json:"step"` // disk, format, copy, configure, bootloader, account, initramfs, finish
	Done    bool    `json:"done"`
	OK      bool    `json:"ok"`
	Error   string  `json:"error,omitempty"`
	UEFI    bool    `json:"uefi"`
}

type Module struct {
	helper helper.Caller
	mock   bool
	bus    *bus.Bus
	mu     sync.Mutex
	st     State
}

func New(h helper.Caller, mock bool) *Module { return &Module{helper: h, mock: mock} }

func (m *Module) Name() string { return "installer" }

func (m *Module) Start(ctx context.Context, b *bus.Bus) {
	m.bus = b
	m.st.UEFI = inst.UEFI() || m.mock
	if m.mock {
		return
	}
	go helper.WatchJobs(ctx, func(j helper.Job) {
		if j.Name != "system-install" {
			return
		}
		m.update(func(s *State) {
			if j.Done {
				s.Running, s.Done, s.OK = false, true, j.OK
				if j.OK {
					s.Percent, s.Step = 100, "finish"
				} else {
					s.Error = j.Message
				}
				return
			}
			s.Percent, s.Step = j.Percent, j.Message
		})
	}, func() {
		m.update(func(s *State) {
			if s.Running {
				s.Running, s.Done, s.OK, s.Error = false, true, false, "helper"
			}
		})
	})
}

func (m *Module) update(f func(*State)) {
	m.mu.Lock()
	f(&m.st)
	st := m.st
	m.mu.Unlock()
	if m.bus != nil {
		m.bus.Publish("installer.state", st)
	}
}

func (m *Module) disks() ([]inst.Disk, error) {
	if m.mock {
		return []inst.Disk{
			{Path: "/dev/nvme0n1", Model: "Samsung SSD 980", Size: 500107862016, Transport: "nvme", Systems: []string{"Windows ntfs", "SYSTEM vfat"}},
			{Path: "/dev/sda", Model: "Kingston A400", Size: 240057409536, Transport: "sata", Systems: []string{}},
			{Path: "/dev/sdb", Model: "SanDisk Ultra", Size: 16008609792, Transport: "usb", LiveMedium: true, Systems: []string{"CRAZYFOX iso9660"}},
		}, nil
	}
	return inst.List()
}

// simulate : installation fictive (mode simulation), pour développer l'interface.
func (m *Module) simulate() {
	steps := []struct {
		step string
		to   float64
	}{{"disk", 4}, {"format", 6}, {"copy", 70}, {"configure", 78}, {"bootloader", 88}, {"account", 94}, {"initramfs", 99}}
	p := 0.0
	for _, s := range steps {
		for p < s.to {
			p = min(s.to, p+2)
			step := s.step
			m.update(func(st *State) { st.Percent, st.Step = p, step })
			time.Sleep(150 * time.Millisecond)
		}
	}
	m.update(func(st *State) { st.Running, st.Done, st.OK, st.Percent, st.Step = false, true, true, 100, "finish" })
}

func (m *Module) Routes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/installer", func(w http.ResponseWriter, r *http.Request) {
		m.mu.Lock()
		defer m.mu.Unlock()
		api.OK(w, m.st)
	})
	mux.HandleFunc("GET /api/installer/disks", func(w http.ResponseWriter, r *http.Request) {
		d, err := m.disks()
		if err != nil {
			api.Fail(w, err)
			return
		}
		api.OK(w, d)
	})
	mux.HandleFunc("POST /api/installer/start", func(w http.ResponseWriter, r *http.Request) {
		var b struct {
			Disk string `json:"disk"`
		}
		if err := api.Decode(r, &b); err != nil || !inst.ValidPath(b.Disk) {
			api.Fail(w, api.ErrBadRequest)
			return
		}
		m.mu.Lock()
		if m.st.Running {
			m.mu.Unlock()
			api.Fail(w, api.NewError(http.StatusConflict, "busy"))
			return
		}
		m.mu.Unlock()
		m.update(func(s *State) { *s = State{Running: true, Step: "disk", UEFI: s.UEFI} })
		if m.mock {
			go m.simulate()
			api.OK(w, nil)
			return
		}
		if err := m.helper.Call("InstallSystem", nil, b.Disk); err != nil {
			m.update(func(s *State) { s.Running, s.Done, s.Error = false, true, err.Error() })
			api.Fail(w, err)
			return
		}
		api.OK(w, nil)
	})
}
