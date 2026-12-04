package accessx

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"os"
	"path/filepath"
	"syscall"
	"time"
	"unsafe"
)

// Nom du clavier virtuel : jamais intercepté lui-même.
const VirtualName = "CrazyFox AccessX"

const (
	evSyn = 0x00
	evKey = 0x01
	evLed = 0x11

	eviocgrab    = 0x40044590 // _IOW('E', 0x90, int)
	uiSetEvbit   = 0x40045564 // _IOW('U', 100, int)
	uiSetKeybit  = 0x40045565 // _IOW('U', 101, int)
	uiSetLedbit  = 0x40045569 // _IOW('U', 105, int)
	uiDevSetup   = 0x405c5503 // _IOW('U', 3, struct uinput_setup), 92 octets
	uiDevCreate  = 0x5501     // _IO('U', 1)
	uiDevDestroy = 0x5502     // _IO('U', 2)
)

// event : struct input_event (64 bits) : timeval, type, code, value.
type event struct {
	Sec, Usec int64
	Type      uint16
	Code      uint16
	Value     int32
}

func ioctl(fd uintptr, req uintptr, arg uintptr) error {
	if _, _, e := syscall.Syscall(syscall.SYS_IOCTL, fd, req, arg); e != 0 {
		return e
	}
	return nil
}

func eviocg(nr, size uintptr) uintptr { return 2<<30 | size<<16 | 'E'<<8 | nr } // _IOC(_IOC_READ, 'E', nr, size)

// Keyboard : clavier réel intercepté (EVIOCGRAB) : ses touches ne parviennent plus qu'à ce service.
type Keyboard struct {
	Path string
	f    *os.File
}

// IsKeyboard : périphérique avec les lettres de A à Z (exclut boutons d'alimentation, souris, notre clavier virtuel).
func IsKeyboard(f *os.File) bool {
	name := make([]byte, 256)
	if ioctl(f.Fd(), eviocg(0x06, 256), uintptr(unsafe.Pointer(&name[0]))) == nil {
		if string(bytes.TrimRight(name, "\x00")) == VirtualName {
			return false
		}
	}
	bits := make([]byte, 96) // KEY_MAX 0x2ff
	if ioctl(f.Fd(), eviocg(0x20+evKey, 96), uintptr(unsafe.Pointer(&bits[0]))) != nil {
		return false
	}
	for code := 16; code <= 50; code++ { // rangées des lettres (KEY_Q 16 … KEY_M 50)
		if code == 26 || code == 27 || code == 28 || code == 29 || code == 39 || code == 40 || code == 41 || code == 42 || code == 43 {
			continue
		}
		if bits[code/8]&(1<<(code%8)) == 0 {
			return false
		}
	}
	return true
}

// OpenKeyboards : claviers présents qui ne sont pas encore interceptés (known : chemins déjà ouverts).
func OpenKeyboards(known map[string]bool) []*Keyboard {
	paths, _ := filepath.Glob("/dev/input/event*")
	var out []*Keyboard
	for _, p := range paths {
		if known[p] {
			continue
		}
		f, err := os.OpenFile(p, os.O_RDWR, 0)
		if err != nil {
			continue
		}
		if !IsKeyboard(f) {
			f.Close()
			continue
		}
		if err := ioctl(f.Fd(), eviocgrab, 1); err != nil {
			f.Close()
			continue
		}
		out = append(out, &Keyboard{Path: p, f: f})
	}
	return out
}

// Read : prochain événement de touche (code, valeur, heure) ; les autres types sont ignorés.
func (k *Keyboard) Read() (uint16, int32, time.Time, error) {
	for {
		var ev event
		if err := binary.Read(k.f, binary.LittleEndian, &ev); err != nil {
			return 0, 0, time.Time{}, err
		}
		if ev.Type == evKey {
			return ev.Code, ev.Value, time.Unix(ev.Sec, ev.Usec*1000), nil
		}
	}
}

// SetLED : voyant (verr. maj…) demandé par le compositeur au clavier virtuel, recopié sur le clavier réel.
func (k *Keyboard) SetLED(code uint16, value int32) {
	_ = write(k.f, evLed, code, value)
	_ = write(k.f, evSyn, 0, 0)
}

func (k *Keyboard) Close() {
	_ = ioctl(k.f.Fd(), eviocgrab, 0)
	k.f.Close()
}

func write(f *os.File, typ, code uint16, value int32) error {
	return binary.Write(f, binary.LittleEndian, event{Type: typ, Code: code, Value: value})
}

// Virtual : clavier virtuel (uinput) qui émet les touches retenues par le moteur.
type Virtual struct{ f *os.File }

func NewVirtual() (*Virtual, error) {
	f, err := os.OpenFile("/dev/uinput", os.O_RDWR, 0)
	if err != nil {
		return nil, err
	}
	fd := f.Fd()
	for _, ev := range []uintptr{evKey, evSyn, evLed} {
		if err := ioctl(fd, uiSetEvbit, ev); err != nil {
			f.Close()
			return nil, fmt.Errorf("uinput : %w", err)
		}
	}
	for code := uintptr(1); code < 0x2ff; code++ {
		_ = ioctl(fd, uiSetKeybit, code)
	}
	for led := uintptr(0); led < 3; led++ { // verr. num, verr. maj, arrêt défil
		_ = ioctl(fd, uiSetLedbit, led)
	}
	setup := make([]byte, 92)
	binary.LittleEndian.PutUint16(setup[0:], 0x06) // BUS_VIRTUAL
	binary.LittleEndian.PutUint16(setup[2:], 0x1209)
	binary.LittleEndian.PutUint16(setup[4:], 0xacc5)
	binary.LittleEndian.PutUint16(setup[6:], 1)
	copy(setup[8:88], VirtualName)
	if err := ioctl(fd, uiDevSetup, uintptr(unsafe.Pointer(&setup[0]))); err != nil {
		f.Close()
		return nil, fmt.Errorf("uinput : %w", err)
	}
	if err := ioctl(fd, uiDevCreate, 0); err != nil {
		f.Close()
		return nil, fmt.Errorf("uinput : %w", err)
	}
	return &Virtual{f: f}, nil
}

func (v *Virtual) Key(code uint16, value int32) {
	_ = write(v.f, evKey, code, value)
	_ = write(v.f, evSyn, 0, 0)
}

// LEDs : voyants demandés par le compositeur (lus sur le clavier virtuel).
func (v *Virtual) LEDs(fn func(code uint16, value int32)) {
	for {
		var ev event
		if err := binary.Read(v.f, binary.LittleEndian, &ev); err != nil {
			return
		}
		if ev.Type == evLed {
			fn(ev.Code, ev.Value)
		}
	}
}

func (v *Virtual) Close() {
	_ = ioctl(v.f.Fd(), uiDevDestroy, 0)
	v.f.Close()
}
