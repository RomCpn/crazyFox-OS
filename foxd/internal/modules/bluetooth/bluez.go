package bluetooth

import (
	"context"
	"fmt"
	"log"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/godbus/dbus/v5"

	"crazyfox/foxd/internal/api"
)

const (
	bluez      = "org.bluez"
	adapterIf  = "org.bluez.Adapter1"
	deviceIf   = "org.bluez.Device1"
	agentPath  = "/org/crazyfox/BluetoothAgent"
	agentIf    = "org.bluez.Agent1"
	confirmTTL = 45 * time.Second
)

// BlueZ : premier adaptateur Bluetooth ; agent d'appairage enregistré par défaut.
type BlueZ struct {
	mu      sync.Mutex
	waiting map[string]chan bool // adresse → réponse de l'utilisateur
	confirm func(Confirm)
}

func NewBlueZ() *BlueZ { return &BlueZ{waiting: map[string]chan bool{}} }

type objects map[dbus.ObjectPath]map[string]map[string]dbus.Variant

func (b *BlueZ) objects() (*dbus.Conn, objects, error) {
	conn, err := dbus.SystemBus()
	if err != nil {
		return nil, nil, api.ErrUnavailable
	}
	var objs objects
	err = conn.Object(bluez, "/").Call("org.freedesktop.DBus.ObjectManager.GetManagedObjects", 0).Store(&objs)
	if err != nil {
		return conn, nil, api.ErrUnavailable
	}
	return conn, objs, nil
}

func (b *BlueZ) adapter(objs objects) dbus.ObjectPath {
	var paths []string
	for p, ifs := range objs {
		if _, ok := ifs[adapterIf]; ok {
			paths = append(paths, string(p))
		}
	}
	sort.Strings(paths)
	if len(paths) == 0 {
		return ""
	}
	return dbus.ObjectPath(paths[0])
}

func str(v map[string]dbus.Variant, k string) string {
	s, _ := v[k].Value().(string)
	return s
}

func boolean(v map[string]dbus.Variant, k string) bool {
	x, _ := v[k].Value().(bool)
	return x
}

func (b *BlueZ) State() (State, error) {
	st := State{Devices: []Device{}}
	_, objs, err := b.objects()
	if err != nil {
		return st, nil // BlueZ absent : Bluetooth indisponible
	}
	ad := b.adapter(objs)
	if ad == "" {
		return st, nil
	}
	props := objs[ad][adapterIf]
	st.Available, st.Powered, st.Discovering = true, boolean(props, "Powered"), boolean(props, "Discovering")
	for p, ifs := range objs {
		d, ok := ifs[deviceIf]
		if !ok || !strings.HasPrefix(string(p), string(ad)+"/") {
			continue
		}
		name := str(d, "Alias")
		if name == "" {
			name = str(d, "Address")
		}
		st.Devices = append(st.Devices, Device{Address: str(d, "Address"), Name: name, Icon: str(d, "Icon"),
			Paired: boolean(d, "Paired"), Connected: boolean(d, "Connected")})
	}
	sort.Slice(st.Devices, func(i, j int) bool {
		a, c := st.Devices[i], st.Devices[j]
		if a.Paired != c.Paired {
			return a.Paired
		}
		return strings.ToLower(a.Name) < strings.ToLower(c.Name)
	})
	return st, nil
}

func (b *BlueZ) setAdapter(prop string, v bool) error {
	conn, objs, err := b.objects()
	if err != nil {
		return err
	}
	ad := b.adapter(objs)
	if ad == "" {
		return api.ErrUnavailable
	}
	return wrap(conn.Object(bluez, ad).SetProperty(adapterIf+"."+prop, dbus.MakeVariant(v)))
}

func (b *BlueZ) SetPowered(on bool) error { return b.setAdapter("Powered", on) }

// SetDiscovering : la recherche s'arrête seule après une minute.
func (b *BlueZ) SetDiscovering(on bool) error {
	conn, objs, err := b.objects()
	if err != nil {
		return err
	}
	ad := b.adapter(objs)
	if ad == "" {
		return api.ErrUnavailable
	}
	obj := conn.Object(bluez, ad)
	if !on {
		return wrap(obj.Call(adapterIf+".StopDiscovery", 0).Err)
	}
	if err := obj.Call(adapterIf+".StartDiscovery", 0).Err; err != nil && !strings.Contains(err.Error(), "InProgress") {
		return wrap(err)
	}
	go func() {
		time.Sleep(time.Minute)
		_ = obj.Call(adapterIf+".StopDiscovery", 0).Err
	}()
	return nil
}

func (b *BlueZ) device(addr string) (*dbus.Conn, dbus.BusObject, dbus.ObjectPath, error) {
	conn, objs, err := b.objects()
	if err != nil {
		return nil, nil, "", err
	}
	ad := b.adapter(objs)
	path := dbus.ObjectPath(fmt.Sprintf("%s/dev_%s", ad, strings.ReplaceAll(addr, ":", "_")))
	if _, ok := objs[path][deviceIf]; !ok {
		return nil, nil, "", api.NewError(404, "not_found")
	}
	return conn, conn.Object(bluez, path), path, nil
}

func (b *BlueZ) Pair(addr string) error {
	_, dev, _, err := b.device(addr)
	if err != nil {
		return err
	}
	if err := dev.Call(deviceIf+".Pair", 0).Err; err != nil && !strings.Contains(err.Error(), "AlreadyExists") {
		return api.NewError(400, "bluetooth_failed")
	}
	_ = dev.SetProperty(deviceIf+".Trusted", dbus.MakeVariant(true))
	_ = dev.Call(deviceIf+".Connect", 0).Err // tous les appareils ne se connectent pas (téléphone…)
	return nil
}

func (b *BlueZ) Connect(addr string) error {
	_, dev, _, err := b.device(addr)
	if err != nil {
		return err
	}
	if err := dev.Call(deviceIf+".Connect", 0).Err; err != nil {
		return api.NewError(400, "bluetooth_failed")
	}
	return nil
}

func (b *BlueZ) Disconnect(addr string) error {
	_, dev, _, err := b.device(addr)
	if err != nil {
		return err
	}
	return wrap(dev.Call(deviceIf+".Disconnect", 0).Err)
}

func (b *BlueZ) Remove(addr string) error {
	conn, _, path, err := b.device(addr)
	if err != nil {
		return err
	}
	_, objs, _ := b.objects()
	return wrap(conn.Object(bluez, b.adapter(objs)).Call(adapterIf+".RemoveDevice", 0, path).Err)
}

func wrap(err error) error {
	if err != nil {
		log.Printf("bluetooth : %v", err)
		return api.NewError(400, "bluetooth_failed")
	}
	return nil
}

// Watch : signaux de BlueZ + agent d'appairage.
func (b *BlueZ) Watch(ctx context.Context, changed func(), confirm func(Confirm)) {
	b.mu.Lock()
	b.confirm = confirm
	b.mu.Unlock()
	conn, err := dbus.SystemBus()
	if err != nil {
		return
	}
	_ = conn.AddMatchSignal(dbus.WithMatchSender(bluez))
	sig := make(chan *dbus.Signal, 32)
	conn.Signal(sig)
	defer conn.RemoveSignal(sig)
	b.registerAgent(conn)
	// BlueZ peut démarrer après foxd (premier adaptateur branché) : on réenregistre l'agent.
	_ = conn.AddMatchSignal(dbus.WithMatchInterface("org.freedesktop.DBus"), dbus.WithMatchMember("NameOwnerChanged"), dbus.WithMatchArg(0, bluez))
	for {
		select {
		case <-ctx.Done():
			return
		case s := <-sig:
			if s.Name == "org.freedesktop.DBus.NameOwnerChanged" {
				b.registerAgent(conn)
			}
			if s.Sender != "" {
				changed()
			}
		}
	}
}

func (b *BlueZ) registerAgent(conn *dbus.Conn) {
	_ = conn.Export(agent{b}, agentPath, agentIf)
	mgr := conn.Object(bluez, "/org/bluez")
	if err := mgr.Call("org.bluez.AgentManager1.RegisterAgent", 0, dbus.ObjectPath(agentPath), "DisplayYesNo").Err; err != nil &&
		!strings.Contains(err.Error(), "AlreadyExists") {
		return
	}
	_ = mgr.Call("org.bluez.AgentManager1.RequestDefaultAgent", 0, dbus.ObjectPath(agentPath)).Err
}

func (b *BlueZ) Answer(addr string, accept bool) {
	b.mu.Lock()
	ch := b.waiting[addr]
	b.mu.Unlock()
	if ch != nil {
		select {
		case ch <- accept:
		default:
		}
	}
}

// ask attend la réponse de l'utilisateur (refus après 45 s).
func (b *BlueZ) ask(c Confirm) bool {
	ch := make(chan bool, 1)
	b.mu.Lock()
	b.waiting[c.Address] = ch
	notify := b.confirm
	b.mu.Unlock()
	defer func() { b.mu.Lock(); delete(b.waiting, c.Address); b.mu.Unlock() }()
	if notify != nil {
		notify(c)
	}
	select {
	case ok := <-ch:
		return ok
	case <-time.After(confirmTTL):
		return false
	}
}

// agent : org.bluez.Agent1 (capacité DisplayYesNo).
type agent struct{ b *BlueZ }

var rejected = dbus.NewError("org.bluez.Error.Rejected", nil)

func (a agent) describe(dev dbus.ObjectPath) (string, string) {
	addr := strings.ReplaceAll(strings.TrimPrefix(string(dev)[strings.LastIndex(string(dev), "/")+1:], "dev_"), "_", ":")
	name := addr
	if conn, err := dbus.SystemBus(); err == nil {
		if v, err := conn.Object(bluez, dev).GetProperty(deviceIf + ".Alias"); err == nil {
			name, _ = v.Value().(string)
		}
	}
	return addr, name
}

func (a agent) Release() *dbus.Error { return nil }
func (a agent) Cancel() *dbus.Error  { return nil }

func (a agent) RequestConfirmation(dev dbus.ObjectPath, passkey uint32) *dbus.Error {
	addr, name := a.describe(dev)
	if a.b.ask(Confirm{Address: addr, Name: name, Passkey: fmt.Sprintf("%06d", passkey)}) {
		return nil
	}
	return rejected
}

func (a agent) RequestAuthorization(dev dbus.ObjectPath) *dbus.Error {
	addr, name := a.describe(dev)
	if a.b.ask(Confirm{Address: addr, Name: name}) {
		return nil
	}
	return rejected
}

// Codes affichés côté appareil (claviers) : relayés comme une confirmation.
func (a agent) DisplayPasskey(dev dbus.ObjectPath, passkey uint32, entered uint16) *dbus.Error {
	addr, name := a.describe(dev)
	a.b.mu.Lock()
	notify := a.b.confirm
	a.b.mu.Unlock()
	if notify != nil {
		notify(Confirm{Address: addr, Name: name, Passkey: fmt.Sprintf("%06d", passkey)})
	}
	return nil
}

func (a agent) DisplayPinCode(dev dbus.ObjectPath, pin string) *dbus.Error {
	return a.DisplayPasskey(dev, 0, 0)
}

// Anciens appareils (casques) : code par défaut « 0000 ».
func (a agent) RequestPinCode(dev dbus.ObjectPath) (string, *dbus.Error) { return "0000", nil }
func (a agent) RequestPasskey(dev dbus.ObjectPath) (uint32, *dbus.Error) { return 0, nil }

// Services d'un appareil déjà appairé : acceptés.
func (a agent) AuthorizeService(dev dbus.ObjectPath, uuid string) *dbus.Error { return nil }
