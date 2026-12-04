package system

import (
	"bytes"
	"compress/flate"
	"encoding/json"
	"io"
	"log"
	"math/rand/v2"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"crazyfox/foxd/internal/api"
	"crazyfox/foxd/internal/osutil"
	"crazyfox/foxd/internal/sysinfo"
)

// Bilan de cet ordinateur (Réglages > À propos) : en une vingtaine de secondes, à la demande seulement,
// avec les droits de l'utilisateur : disque (débit et temps d'accès sur un fichier temporaire, cache vidé
// pour ce seul fichier), processeur (indice : 100 = PC de référence, i3-5005U de 2015), mémoire, démarrage,
// batterie. Le shell en tire des conseils concrets (SSD, mémoire, batterie, mode léger).

// Références (PC de test : ASUS X751LJ, i3-5005U, SSD WD SA510) : temps du calcul sur un cœur et sur tous.
const (
	refSingle = 1.00 // secondes
	refMulti  = 0.43
	cpuWork   = 120 << 20 // octets compressés par cœur
	diskSize  = 128 << 20
)

// Checkup : résultat d'un bilan.
type Checkup struct {
	Time int64 `json:"time"`
	// Disque du dossier personnel.
	DiskRotational bool    `json:"disk_rotational"` // disque dur (et non SSD)
	DiskModel      string  `json:"disk_model,omitempty"`
	DiskSkipped    string  `json:"disk_skipped,omitempty"` // live (en mémoire), place insuffisante
	DiskReadMB     float64 `json:"disk_read_mb"`           // Mo/s, lecture suivie
	DiskWriteMB    float64 `json:"disk_write_mb"`
	DiskAccessMs   float64 `json:"disk_access_ms"` // temps moyen d'une lecture de 4 Ko au hasard
	// Processeur.
	CPU         string  `json:"cpu"`
	Cores       int     `json:"cores"`
	CPUSingle   int     `json:"cpu_single"` // indice, 100 = PC de référence
	CPUMulti    int     `json:"cpu_multi"`
	MemMB       int     `json:"mem_mb"`
	SwapMB      int     `json:"swap_mb"`
	BootSeconds float64 `json:"boot_seconds,omitempty"`
	// Batterie : capacité actuelle par rapport à la neuve (0 : pas de batterie).
	BatteryHealth int    `json:"battery_health,omitempty"`
	Render        string `json:"render"`
}

type checkupState struct {
	mu      sync.Mutex
	running bool
	last    *Checkup
	path    string // ~/.config/crazyfox/checkup.json
}

func (m *Module) checkupRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/system/checkup", func(w http.ResponseWriter, r *http.Request) {
		m.check.mu.Lock()
		defer m.check.mu.Unlock()
		api.OK(w, map[string]any{"running": m.check.running, "last": m.check.last})
	})
	mux.HandleFunc("POST /api/system/checkup", func(w http.ResponseWriter, r *http.Request) {
		m.check.mu.Lock()
		if m.check.running {
			m.check.mu.Unlock()
			api.Fail(w, api.NewError(http.StatusConflict, "checkup_running"))
			return
		}
		m.check.running = true
		m.check.mu.Unlock()
		m.publish("system.checkup")
		go func() {
			c := m.runCheckup()
			m.check.mu.Lock()
			m.check.running, m.check.last = false, &c
			if m.check.path != "" {
				_ = osutil.WriteJSON(m.check.path, c, 0o644)
			}
			m.check.mu.Unlock()
			m.publish("system.checkup")
		}()
		api.OK(w, nil)
	})
}

func (m *Module) loadCheckup(path string) {
	m.check.path = path
	if b, err := os.ReadFile(path); err == nil {
		var c Checkup
		if json.Unmarshal(b, &c) == nil {
			m.check.last = &c
		}
	}
}

func (m *Module) runCheckup() Checkup {
	if m.Mock {
		time.Sleep(2 * time.Second)
		return Checkup{Time: time.Now().UnixMilli(), DiskRotational: true, DiskModel: "ST500LM012 HN-M500MBB", DiskReadMB: 92, DiskWriteMB: 78,
			DiskAccessMs: 14.8, CPU: "Intel(R) Pentium(R) CPU B960 @ 2.20GHz", Cores: 2, CPUSingle: 58, CPUMulti: 41, MemMB: 2002, SwapMB: 1200,
			BootSeconds: 74.2, BatteryHealth: 46, Render: "gpu"}
	}
	info := m.Info()
	c := Checkup{Time: time.Now().UnixMilli(), CPU: info.CPU, Cores: info.Cores, MemMB: info.MemMB, Render: info.Render}
	c.SwapMB = sysinfo.MemMB("SwapTotal")
	home, _ := os.UserHomeDir()
	c.DiskRotational, c.DiskModel = diskOf(home)
	if IsLive() {
		c.DiskSkipped = "live"
	} else if err := measureDisk(home, &c); err != nil {
		log.Printf("bilan : disque : %v", err)
		c.DiskSkipped = "space"
	}
	c.CPUSingle, c.CPUMulti = measureCPU(info.Cores)
	c.BootSeconds = bootSeconds()
	c.BatteryHealth = batteryHealth("/sys/class/power_supply")
	log.Printf("bilan : disque %.0f/%.0f Mo/s, accès %.1f ms (rotatif %v), processeur %d/%d, démarrage %.0f s",
		c.DiskReadMB, c.DiskWriteMB, c.DiskAccessMs, c.DiskRotational, c.CPUSingle, c.CPUMulti, c.BootSeconds)
	return c
}

// measureCPU : même calcul (compression de 120 Mo de texte, proche d'un usage réel : sans les instructions
// spécialisées qui favoriseraient les processeurs récents) sur un cœur, puis sur chaque cœur à la fois.
func measureCPU(cores int) (single, multi int) {
	words := strings.Fields("le renard brun saute par dessus la barrière et court dans la forêt vers la rivière où il boit puis repart chercher sa famille au terrier sous le vieux chêne")
	r := rand.New(rand.NewPCG(1, 2))
	var text bytes.Buffer
	for text.Len() < 1<<20 {
		text.WriteString(words[r.IntN(len(words))])
		text.WriteByte(' ')
	}
	work := func() {
		w, _ := flate.NewWriter(io.Discard, flate.BestSpeed)
		for done := 0; done < cpuWork; done += text.Len() {
			_, _ = w.Write(text.Bytes())
		}
		_ = w.Close()
	}
	t := time.Now()
	work()
	single = int(refSingle / time.Since(t).Seconds() * 100)
	n := max(1, min(cores, runtime.NumCPU()))
	var wg sync.WaitGroup
	t = time.Now()
	for range n {
		wg.Add(1)
		go func() { defer wg.Done(); work() }()
	}
	wg.Wait()
	// Débit total rapporté à celui de la référence (2 cœurs, 4 fils) : temps par travail.
	multi = int(refMulti / (time.Since(t).Seconds() / float64(n)) * 100)
	return single, multi
}

// measureDisk : écrit puis relit un fichier de 128 Mo dans le dossier personnel (supprimé ensuite), cache
// vidé pour ce fichier (posix_fadvise DONTNEED, sans droits root) ; puis 200 lectures de 4 Ko au hasard.
func measureDisk(dir string, c *Checkup) error {
	if sysinfo.FreeBytes(dir) < 4*diskSize {
		return os.ErrNotExist
	}
	f, err := os.CreateTemp(dir, ".crazyfox-bilan-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	defer f.Close()
	block := make([]byte, 1<<20)
	for i := range block {
		block[i] = byte(rand.IntN(256)) // incompressible
	}
	t := time.Now()
	for done := 0; done < diskSize; done += len(block) {
		if _, err := f.Write(block); err != nil {
			return err
		}
	}
	if err := f.Sync(); err != nil {
		return err
	}
	c.DiskWriteMB = round1(float64(diskSize) / (1 << 20) / time.Since(t).Seconds())
	drop := func() { _ = fadvise(int(f.Fd()), 0, diskSize, 4 /* POSIX_FADV_DONTNEED */) }
	drop()
	t = time.Now()
	for off := int64(0); off < diskSize; off += int64(len(block)) {
		if _, err := f.ReadAt(block, off); err != nil {
			return err
		}
	}
	c.DiskReadMB = round1(float64(diskSize) / (1 << 20) / time.Since(t).Seconds())
	drop()
	_ = fadvise(int(f.Fd()), 0, diskSize, 1 /* POSIX_FADV_RANDOM : pas de lecture anticipée */)
	small := make([]byte, 4096)
	const reads = 200
	t = time.Now()
	for range reads {
		off := int64(rand.IntN(diskSize/4096)) * 4096
		if _, err := f.ReadAt(small, off); err != nil {
			return err
		}
	}
	c.DiskAccessMs = round1(time.Since(t).Seconds() * 1000 / reads)
	return nil
}

func fadvise(fd int, off, length int64, advice int) error {
	_, _, e := syscall.Syscall6(syscall.SYS_FADVISE64, uintptr(fd), uintptr(off), uintptr(length), uintptr(advice), 0, 0)
	if e != 0 {
		return e
	}
	return nil
}

func round1(v float64) float64 { return float64(int(v*10+0.5)) / 10 }

// diskOf : disque qui porte dir (rotatif ou non, modèle), d'après /proc/self/mountinfo et /sys/block.
func diskOf(dir string) (rotational bool, model string) {
	var st syscall.Stat_t
	if syscall.Stat(dir, &st) != nil {
		return false, ""
	}
	major, minor := (st.Dev>>8)&0xfff, (st.Dev&0xff)|((st.Dev>>12)&0xfff00)
	link, err := os.Readlink("/sys/dev/block/" + strconv.FormatUint(major, 10) + ":" + strconv.FormatUint(minor, 10))
	if err != nil {
		return false, ""
	}
	// …/block/sda/sda2 → sda ; …/block/dm-0 (chiffré, LVM) : son premier disque sous-jacent.
	parts := strings.Split(link, "/")
	disk := ""
	for i, p := range parts {
		if p == "block" && i+1 < len(parts) {
			disk = parts[i+1]
		}
	}
	if strings.HasPrefix(disk, "dm-") {
		if slaves, _ := os.ReadDir("/sys/block/" + disk + "/slaves"); len(slaves) > 0 {
			disk = strings.TrimRight(slaves[0].Name(), "0123456789")
			disk = strings.TrimSuffix(disk, "p") // nvme0n1p2 → nvme0n1
		}
	}
	b, _ := os.ReadFile("/sys/block/" + disk + "/queue/rotational")
	// Nom complet par udev (sysfs le coupe à 16 caractères : « WD Blue SA510 2. »).
	model = ""
	if dev, err := os.ReadFile("/sys/block/" + disk + "/dev"); err == nil {
		data, _ := os.ReadFile("/run/udev/data/b" + strings.TrimSpace(string(dev)))
		for _, l := range strings.Split(string(data), "\n") {
			if v, ok := strings.CutPrefix(l, "E:ID_MODEL="); ok {
				model = strings.ReplaceAll(v, "_", " ")
			}
		}
	}
	if model == "" {
		m, _ := os.ReadFile("/sys/block/" + disk + "/device/model")
		model = strings.TrimSpace(string(m))
	}
	return strings.TrimSpace(string(b)) == "1", model
}

var bootRe = regexp.MustCompile(`=\s*(?:(\d+)min\s*)?([\d.]+)s`)

// bootSeconds : durée du dernier démarrage (systemd-analyze : « … = 1min 4.2s »).
func bootSeconds() float64 {
	out, err := osutil.Output("systemd-analyze")
	if err != nil {
		return 0
	}
	return ParseBoot(string(out))
}

// ParseBoot lit le total de « systemd-analyze ».
func ParseBoot(out string) float64 {
	mm := bootRe.FindStringSubmatch(out)
	if mm == nil {
		return 0
	}
	min, _ := strconv.ParseFloat(mm[1], 64)
	sec, _ := strconv.ParseFloat(mm[2], 64)
	return round1(min*60 + sec)
}

// batteryHealth : capacité actuelle de la batterie en pour cent de sa capacité neuve (0 : pas de batterie).
func batteryHealth(root string) int {
	dirs, _ := filepath.Glob(filepath.Join(root, "BAT*"))
	sort.Strings(dirs)
	for _, d := range dirs {
		read := func(n string) float64 {
			b, _ := os.ReadFile(filepath.Join(d, n))
			v, _ := strconv.ParseFloat(strings.TrimSpace(string(b)), 64)
			return v
		}
		full, design := read("energy_full"), read("energy_full_design")
		if full == 0 || design == 0 {
			full, design = read("charge_full"), read("charge_full_design")
		}
		if full > 0 && design > 0 {
			return min(100, int(full/design*100+0.5))
		}
	}
	return 0
}
