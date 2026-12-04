// Package sysinfo : mémoire, processeur et place sur les disques, lus au même endroit pour tous les
// modules (/proc/meminfo, /proc/cpuinfo, statfs). Le processeur ne change pas : ses drapeaux sont lus
// une fois.
package sysinfo

import (
	"bufio"
	"os"
	"strconv"
	"strings"
	"sync"
	"syscall"
)

// meminfo : chemin lu par MemMB (remplacé dans les tests).
var meminfo = "/proc/meminfo"

// MemMB : valeur key de /proc/meminfo (« MemTotal », « SwapTotal »…) en Mio, 0 si absente.
func MemMB(key string) int {
	f, err := os.Open(meminfo)
	if err != nil {
		return 0
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		if f := strings.Fields(sc.Text()); len(f) >= 2 && f[0] == key+":" {
			kb, _ := strconv.Atoi(f[1])
			return kb / 1024
		}
	}
	return 0
}

// MemTotalMB : mémoire vive totale en Mio.
func MemTotalMB() int { return MemMB("MemTotal") }

var cpu struct {
	once  sync.Once
	model string
	flags map[string]bool
}

func readCPU() {
	cpu.flags = map[string]bool{}
	f, err := os.Open("/proc/cpuinfo")
	if err != nil {
		return
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64<<10), 1<<20)
	for sc.Scan() {
		k, v, ok := strings.Cut(sc.Text(), ":")
		switch k = strings.TrimSpace(k); {
		case !ok:
		case k == "model name" && cpu.model == "":
			cpu.model = strings.TrimSpace(v)
		case k == "flags":
			for _, fl := range strings.Fields(v) {
				cpu.flags[fl] = true
			}
			return // premier cœur : les autres ont les mêmes
		}
	}
}

// CPUModel : nom du processeur (« Intel(R) Core(TM) i3-5005U… »).
func CPUModel() string { cpu.once.Do(readCPU); return cpu.model }

// CPUFlag : le processeur a l'extension name (« avx », « avx2 »…).
func CPUFlag(name string) bool { cpu.once.Do(readCPU); return cpu.flags[name] }

// Disk : place sur le système de fichiers de path, en octets. Free : libre pour l'utilisateur ; Reserved :
// réserve de root (5 % sur ext4), ni libre ni occupée ; Used : occupée.
type Disk struct{ Total, Free, Reserved, Used int64 }

// DiskOf lit la place du système de fichiers de path (statfs, sans rien lancer).
func DiskOf(path string) (Disk, error) {
	var st syscall.Statfs_t
	if err := syscall.Statfs(path, &st); err != nil {
		return Disk{}, err
	}
	bs := int64(st.Bsize)
	return Disk{Total: int64(st.Blocks) * bs, Free: int64(st.Bavail) * bs,
		Reserved: int64(st.Bfree-st.Bavail) * bs, Used: int64(st.Blocks-st.Bfree) * bs}, nil
}

// FreeBytes : place libre pour l'utilisateur sur le système de fichiers de dir (0 si illisible).
func FreeBytes(dir string) int64 { d, _ := DiskOf(dir); return d.Free }
