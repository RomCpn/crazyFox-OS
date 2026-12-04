package storage

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"time"

	"crazyfox/foxd/internal/api"
)

// MockDrives : simulation (make dev) - une clé USB de 16 Go en FAT32 et un disque de 1 To en exFAT, montés
// dans un dossier de démonstration ; le formatage prend 2 s.
type MockDrives struct {
	Dir string // dossier des points de montage simulés
	mu  sync.Mutex
	d   []Drive
}

func NewMockDrives(dir string) *MockDrives {
	m := &MockDrives{Dir: dir, d: []Drive{
		{ID: "/org/freedesktop/UDisks2/drives/SanDisk_Cruzer", Name: "SanDisk Cruzer Blade", Size: 16_008_609_792,
			Volumes: []Volume{{ID: "/org/freedesktop/UDisks2/block_devices/sdb1", Label: "CLE PHOTOS", FSType: "vfat", UUID: "1A2B-3C4D", Size: 16_004_415_488}}},
		{ID: "/org/freedesktop/UDisks2/drives/WD_Elements", Name: "WD Elements 25A3", Size: 1_000_170_586_112,
			Volumes: []Volume{{ID: "/org/freedesktop/UDisks2/block_devices/sdc1", Label: "Disque 1 To", FSType: "exfat", UUID: "64A1-77F2", Size: 1_000_169_537_536}}},
	}}
	for i := range m.d {
		for j := range m.d[i].Volumes {
			v := &m.d[i].Volumes[j]
			v.MountPoint = filepath.Join(dir, v.Label)
			_ = os.MkdirAll(v.MountPoint, 0o755)
		}
	}
	return m
}

func (m *MockDrives) Drives() ([]Drive, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]Drive, len(m.d))
	for i, d := range m.d {
		out[i] = d
		out[i].Volumes = append([]Volume{}, d.Volumes...)
	}
	return out, nil
}

func (m *MockDrives) Format(driveID, fsType, label string) (Volume, error) {
	if _, ok := formats[fsType]; !ok {
		return Volume{}, api.ErrBadRequest
	}
	time.Sleep(2 * time.Second)
	m.mu.Lock()
	defer m.mu.Unlock()
	for i := range m.d {
		if m.d[i].ID != driveID {
			continue
		}
		v := Volume{ID: m.d[i].ID + "-1", Label: cleanLabel(label, fsType), FSType: fsType, UUID: "simul-" + fsType, Size: m.d[i].Size}
		v.MountPoint = filepath.Join(m.Dir, v.Label)
		_ = os.MkdirAll(v.MountPoint, 0o755)
		m.d[i].Volumes = []Volume{v}
		return v, nil
	}
	return Volume{}, api.NewError(http.StatusNotFound, "drive_gone")
}

func (m *MockDrives) Mount(volumeID string) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, d := range m.d {
		for _, v := range d.Volumes {
			if v.ID == volumeID {
				return v.MountPoint, nil
			}
		}
	}
	return "", api.NewError(http.StatusNotFound, "drive_gone")
}

func (m *MockDrives) Watch(ctx context.Context, fn func()) error { return nil }
