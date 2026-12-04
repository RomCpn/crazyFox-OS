// foxd : démon de session CrazyFox. Il expose l'état du système au shell web.
//
//	foxd                                  socket Unix seulement (usage normal)
//	foxd --mock --dev-http 127.0.0.1:7777 --shell ../shell
//	                                      développement dans un navigateur
package main

import (
	"context"
	"encoding/json"
	"flag"
	"log"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"crazyfox/foxd/internal/api"
	"crazyfox/foxd/internal/appscope"
	"crazyfox/foxd/internal/bus"
	"crazyfox/foxd/internal/catalog"
	"crazyfox/foxd/internal/download"
	"crazyfox/foxd/internal/helper"
	"crazyfox/foxd/internal/modules/apps"
	"crazyfox/foxd/internal/modules/assistant"
	"crazyfox/foxd/internal/modules/audio"
	"crazyfox/foxd/internal/modules/auth"
	"crazyfox/foxd/internal/modules/backup"
	"crazyfox/foxd/internal/modules/bluetooth"
	"crazyfox/foxd/internal/modules/capture"
	"crazyfox/foxd/internal/modules/calendar"
	"crazyfox/foxd/internal/modules/copytorrents"
	"crazyfox/foxd/internal/modules/courses"
	"crazyfox/foxd/internal/modules/display"
	"crazyfox/foxd/internal/modules/i18n"
	"crazyfox/foxd/internal/modules/idle"
	installermod "crazyfox/foxd/internal/modules/installer"
	"crazyfox/foxd/internal/modules/library"
	"crazyfox/foxd/internal/modules/links"
	netmod "crazyfox/foxd/internal/modules/net"
	"crazyfox/foxd/internal/modules/notes"
	"crazyfox/foxd/internal/modules/notify"
	"crazyfox/foxd/internal/modules/power"
	"crazyfox/foxd/internal/modules/printers"
	"crazyfox/foxd/internal/modules/settings"
	"crazyfox/foxd/internal/modules/ssh"
	"crazyfox/foxd/internal/modules/storage"
	"crazyfox/foxd/internal/modules/store"
	"crazyfox/foxd/internal/modules/sysconf"
	"crazyfox/foxd/internal/modules/system"
	"crazyfox/foxd/internal/modules/tasks"
	"crazyfox/foxd/internal/modules/updates"
	"crazyfox/foxd/internal/modules/users"
	"crazyfox/foxd/internal/modules/wallpaper"
	"crazyfox/foxd/internal/osutil"
	"crazyfox/foxd/internal/proc"
	"crazyfox/foxd/internal/sound"
	"crazyfox/foxd/internal/sysinfo"
)

var version = "0.0.1-dev"

func main() {
	var (
		socket   = flag.String("socket", defaultSocket(), "chemin du socket Unix")
		mock     = flag.Bool("mock", false, "simuler le matériel (développement)")
		devHTTP  = flag.String("dev-http", "", "adresse HTTP locale de développement, ex. 127.0.0.1:7777")
		shellDir = flag.String("shell", "/usr/share/crazyfox/shell", "dossier du shell web")
		config   = flag.String("config", defaultConfig(), "dossier de configuration utilisateur")
		mockApps = flag.String("mock-apps", "testdata/share", "applications de démonstration (avec --mock)")
		catalogs = flag.String("catalog", "/usr/share/crazyfox/catalog", "catalogues signés fournis avec le paquet")
		copyDone = flag.Bool("copy-torrents-done", false, "fin d'un torrent : demande la copie au foxd de la session (utilitaire torrent)")
		launchID = flag.String("launch", "", "lance une application (identifiant .desktop) par le foxd de la session ; sinon, la commande qui suit")
	)
	flag.Parse()
	if *copyDone {
		os.Exit(copyTorrentsDone(*socket))
	}
	if *launchID != "" {
		os.Exit(launchApp(*socket, *launchID, flag.Args()))
	}
	appscope.Enabled = appscope.Enabled && !*mock
	appscope.Simulated = *mock

	langs := i18n.New(filepath.Join(*shellDir, "i18n"))
	texts = langs // notifications de foxd (notices.go)
	home, _ := os.UserHomeDir()
	idle.Live = !*mock && system.IsLive()
	var powerBackend power.Backend = power.NewSysfs()
	var audioBackend audio.Backend = audio.Wpctl{}
	var profiles power.ProfileBackend = power.PPD{}
	var netBackend netmod.Backend = netmod.NM{}
	var displayBackend display.Backend = display.NewSysfs()
	var outputBackend display.OutputBackend = display.Randr{}
	var btBackend bluetooth.Backend = bluetooth.NewBlueZ()
	var printBackend printers.Backend = printers.CUPS{}
	labwcDir := filepath.Join(filepath.Dir(*config), "labwc")
	var helperCaller helper.Caller = helper.Bus{}
	var sysBackend sysconf.Backend = sysconf.System{LabwcDir: labwcDir}
	var userSource users.Source = users.System{GreetdConfig: helper.GreetdConfig, Helper: helper.Bus{}}
	idle.LockDir = *config
	var idleRunner idle.Runner = &idle.Swayidle{Path: filepath.Join(*config, "swayidle.conf")}
	reader := settings.NewReader(&proc.Supervisor{Name: "orca"})
	reader.Login = func(on bool) {
		if err := helperCaller.Call("SetLoginScreenReader", nil, on); err != nil {
			log.Printf("lecteur d'écran à la connexion : %v", err)
		}
	}
	var applier settings.Applier = settings.Desktop{LabwcDir: filepath.Join(filepath.Dir(*config), "labwc"), Reader: reader,
		OSK: settings.NewOSK(&proc.Supervisor{Name: "wvkbd"}),
		Keys: func(k settings.Keys) error {
			// Déjà en place (cas de chaque ouverture de session) : ni foxd-helper, ni polkit, ni relance du
			// service crazyfox-accessx (trois programmes lus sur le disque pour rien).
			var cur settings.Keys
			if b, err := os.ReadFile(helper.AccessxConfig); err == nil && json.Unmarshal(b, &cur) == nil && cur == k {
				return nil
			} else if os.IsNotExist(err) && k == (settings.Keys{}) {
				return nil
			}
			return helperCaller.Call("SetAccessX", nil, k.Sticky, int32(k.SlowMS), int32(k.BounceMS))
		},
		// Même principe : rien à écrire si l'écran de connexion a déjà cette apparence.
		Look: func(l helper.LoginLook) error {
			var cur helper.LoginLook
			if b, err := os.ReadFile(helper.LoginLookFile); err == nil && json.Unmarshal(b, &cur) == nil && cur == l {
				return nil
			}
			return helperCaller.Call("SetLoginLook", nil, l.Theme, l.Accent, l.TextScale)
		}}
	powerEvery, audioEvery := 20*time.Second, 2*time.Second
	if *mock {
		powerBackend, audioBackend, applier = power.NewMock(), audio.NewMock(), settings.Nop{}
		profiles, netBackend, displayBackend = &power.MockProfiles{}, netmod.NewMock(), display.NewMock()
		outputBackend = &display.MockOutputs{}
		btBackend, printBackend = bluetooth.NewMock(), printers.NewMock()
		mockUsers := users.NewMock()
		users.AvatarDir = filepath.Join(*config, "avatars")
		helperCaller = &sysconf.MockHelper{Apply: mockUsers.Apply}
		sysBackend, userSource, idleRunner = sysconf.NewMock(), mockUsers, idle.Log{}
		powerEvery = 5 * time.Second
		log.Print("mode simulation : aucun matériel réel n'est utilisé")
	}
	var appsModule api.Module
	prefs := settings.New(filepath.Join(*config, "settings.json"), langs.Codes, applier)
	systemModule := system.New(version, helperCaller)
	systemModule.ScreenReader = func() bool { return prefs.Current().ScreenReader }
	systemModule.Mock = *mock
	systemModule.LoadCheckup(filepath.Join(*config, "checkup.json"))
	notifier := notify.New()
	// Son des notifications : réglage « notify_sound » ; « Ne pas déranger » le coupe, sauf urgence.
	chime := sound.NewPlayer(cacheDir())
	if *mock {
		chime.Play = func(string) error { log.Print("[mock] son de notification"); return nil }
	}
	notifier.OnAdded = func(n notify.Notification) {
		s := prefs.Current()
		if s.NotifySound && (!s.DND || n.Urgency == 2) {
			chime.Chime()
		}
	}
	updModule := updates.New(updates.Apt{}, helperCaller, func(count int) { notifier.Add(updatesNotice(count, prefs.Lang()), 0) })
	// Recherche au démarrage (système installé) : connexion présente, sans page de connexion à remplir.
	if !idle.Live {
		updModule.Online = func() bool {
			st, err := netBackend.State()
			return err == nil && st.Kind != "none" && !st.Portal
		}
	}
	if *mock {
		mu := updates.NewMock()
		updModule = updates.New(mu, mu, nil)
		updModule.Watch = mu.Watch
		updModule.Changes = nil
	}
	storeModule := store.New(store.System{}, helperCaller, prefs.Lang, filepath.Join(cacheDir(), "catalog"), *catalogs)
	// Matériel branché sans pilote (clé Wi-Fi…) : notification qui ouvre la logithèque.
	notifyDriver := func(a catalog.App) { lang := prefs.Lang(); notifier.Add(driverNotice(a.Name.In(lang), lang), 0) }
	if *mock {
		ms := store.NewMock()
		storeModule = store.New(ms, ms, prefs.Lang, filepath.Join(cacheDir(), "catalog"), *catalogs)
		storeModule.Watch = ms.Watch
		storeModule.SetDetector(store.MockDetector(filepath.Join(filepath.Dir(*config), "usb")))
	}
	powerModule := power.New(powerBackend, profiles, powerEvery)
	// Extinction demandée pendant une installation : faite à la fin, une notification le confirme.
	powerModule.OnScheduled = func(action string) { notifier.Add(powerAfterNotice(action, prefs.Lang()), 0) }
	if *mock { // simulation : installation en cours tant que le fichier « installation-en-cours » existe
		busyFile := filepath.Join(*config, "installation-en-cours")
		powerModule.SetInstallJob(func() string {
			if _, err := os.Stat(busyFile); err == nil {
				return "store"
			}
			return ""
		})
	}
	powerModule.SetAlerter(func(level int, b power.Battery) { notifier.Add(batteryNotice(level, b.Percent, prefs.Lang()), 0) })
	storeModule.SetNotifier(notifyDriver)
	libCfg := library.Config{
		Dir:      helper.ZimDir,
		Cache:    filepath.Join(cacheDir(), "library"),
		State:    filepath.Join(*config, "downloads.json"),
		Catalogs: []string{filepath.Join(cacheDir(), "catalog"), *catalogs},
		OPDS: library.OPDS{Base: "https://opds.library.kiwix.org", Cache: filepath.Join(cacheDir(), "library"),
			MaxAge: 24 * time.Hour, Client: &http.Client{Timeout: time.Minute}},
		Kiwix: &library.Manager{Lib: filepath.Join(cacheDir(), "library", "library.xml"), Idle: 15 * time.Minute},
		// Pas de délai global (fichiers de plusieurs Go) : seulement pour la connexion et les en-têtes.
		Fetch:     library.HTTPFetcher(&http.Client{Transport: &http.Transport{Proxy: http.ProxyFromEnvironment, ResponseHeaderTimeout: 30 * time.Second, TLSHandshakeTimeout: 15 * time.Second}}),
		USBRoots:  []string{filepath.Join("/media", os.Getenv("USER")), filepath.Join("/run/media", os.Getenv("USER"))},
		Lang:      prefs.Lang,
		ProxyPort: 20000 + os.Getuid()%10000,
	}
	if *mock {
		libCfg.Dir = filepath.Join(filepath.Dir(*config), "zim")
		library.MockDir(libCfg.Dir)
		libCfg.OPDS = library.OPDS{Cache: filepath.Join(filepath.Dir(*mockApps), "library"), MaxAge: 1 << 62, Client: http.DefaultClient}
		libCfg.Kiwix, libCfg.Fetch = library.MockKiwix{}, library.MockFetcher()
		libCfg.USBRoots = []string{filepath.Join(filepath.Dir(*config), "media")}
		libCfg.ProxyPort = 0
	}
	libModule := library.New(libCfg)
	_, llamaErr := os.Stat("/usr/lib/crazyfox/llama/llama-server")
	asCfg := assistant.Config{
		ModelsDir: helper.ModelsDir,
		Catalogs:  []string{filepath.Join(cacheDir(), "catalog"), *catalogs},
		DataDir:   filepath.Join(dataDir(), "assistant"),
		Settings:  filepath.Join(*config, "assistant.json"),
		Prompts:   filepath.Join(filepath.Dir(*shellDir), "ai", "prompts"),
		Engine:    &assistant.Llama{Path: "/usr/lib/crazyfox/llama/llama-server", Ctx: 4096},
		Library:   libSearch{libModule},
		Retriever: assistant.Retriever{Client: &http.Client{Timeout: 15 * time.Second}},
		Lang:      prefs.Lang,
		Hardware:  func() assistant.Hardware { return assistant.DetectHardware(sysinfo.MemTotalMB()) },
		Fetch: func(ctx context.Context, urls []string, part string, size int64, sha string, p download.Progress) error {
			return download.Fetch(ctx, download.Client(), urls, part, size, sha, p)
		},
		Installed: llamaErr == nil,
		OpenDoc:   appscope.Open,
		ReaderOn:  reader.On,
	}
	// Lecture à voix haute : speech-dispatcher (service systemd de Debian, qui ne s'arrête jamais seul) est
	// arrêté après la lecture s'il n'a plus de client et qu'Orca est éteint ; sa socket le relance au besoin.
	speech := assistant.NewSSIP()
	speech.Release = func() {
		if !reader.On() {
			_ = osutil.Run("systemctl", "--user", "stop", "speech-dispatcher.service")
		}
	}
	asCfg.Speaker = speech
	// Mes documents : Documents, Bureau et le dossier Partagé (simulation : dossier de démonstration).
	asCfg.Documents = assistant.UserDocuments(func(k string) string { return storage.UserDir(filepath.Dir(*config), home, k) }, storage.SharedDir)
	if *mock {
		asCfg.Documents = assistant.DemoDocuments(filepath.Join(*config, "documents"))
	}
	if *mock {
		asCfg.ModelsDir = filepath.Join(filepath.Dir(*config), "models")
		_ = os.MkdirAll(asCfg.ModelsDir, 0o755)
		asCfg.Prompts = filepath.Join(filepath.Dir(*catalogs), "ai", "prompts")
		asCfg.Engine, asCfg.Retriever, asCfg.Fetch, asCfg.Installed = &assistant.MockEngine{}, assistant.MockRetrieval{}, assistant.MockFetch, true
		asCfg.Speaker = &assistant.MockSpeaker{}
		asCfg.Hardware = func() assistant.Hardware { return assistant.Hardware{RAMMB: 4096, Cores: 4, AVX: true, AVX2: true} }
	}
	var am *apps.Module
	if *mock {
		am = apps.NewMock(*mockApps, prefs.Lang)
		am.ConfigHome = *config // mimeapps.list de la simulation
	} else {
		am = apps.New(prefs.Lang)
	}
	// Application désinstallée : ses raccourcis du bureau et ses épingles de la barre disparaissent avec elle.
	am.OnRemoved = func(ids []string) {
		if p, ok := settings.WithoutApps(prefs.Current(), ids); ok {
			if _, err := prefs.Set(p); err != nil {
				log.Printf("applications retirées (%v) : raccourcis non mis à jour : %v", ids, err)
			}
		}
	}
	// Client torrent lancé sans VPN : les téléchargements partiraient avec l'adresse de la connexion.
	am.OnTorrent = func(name string) {
		go func() { // lecture de NetworkManager hors de la réponse au clic
			if st, err := netBackend.State(); err == nil && st.VPN == "" {
				notifier.Add(torrentNotice(name, st.HasVPN, prefs.Lang()), 0)
			}
		}()
	}
	appsModule = am
	// Application arrêtée par systemd-oomd (mémoire saturée) : l'utilisateur est prévenu, avec le nom.
	if appscope.Enabled {
		appscope.StopOrphans("foxd.service")
		if err := appscope.WatchOOM(context.Background(), func(id string) {
			notifier.Add(oomNotice(id, am.NameOf(id), prefs.Lang()), 0)
		}); err != nil {
			log.Printf("applications : surveillance du manque de mémoire impossible : %v", err)
		}
	}
	// Gestionnaire de tâches : applications reconnues par le module apps (lancements de foxd, .desktop).
	tasksModule := tasks.New(func() tasks.Matcher { return am.Matcher() })
	if *mock {
		tasksModule = tasks.NewMock()
	}
	storagePaths := storage.SystemPaths()
	systemModule.ReportDir = storagePaths.Downloads
	if *mock { // simulation : dossiers de démonstration (la mesure du disque reste réelle)
		base := filepath.Join(*config, "storage")
		storagePaths = storage.Paths{Root: "/", Home: base, Downloads: filepath.Join(base, "Téléchargements"),
			Trash: filepath.Join(base, ".local/share/Trash"), Cache: filepath.Join(base, ".cache"),
			AptCache: filepath.Join(base, "apt"), Library: filepath.Join(base, "zim"), Models: filepath.Join(base, "models")}
		systemModule.ReportDir = storagePaths.Downloads
	}
	storageModule := storage.New(storagePaths, helperCaller)
	if *mock {
		storageModule.UseDrives(storage.NewMockDrives(filepath.Join(*config, "disques")))
	} else { // Thunar (signets, « Ordinateur ») et modèles de documents
		storageModule.Desktop = &storage.Desktop{ConfigHome: filepath.Dir(*config), Home: home, Lang: prefs.Lang,
			Admin: helper.IsAdmin, AppDirs: am.AppDirs}
	}
	// Cours hors ligne (Kolibri, Bibliothèque > Cours) : lancé à la demande, ouvert dans le navigateur.
	coursesModule := courses.New(*mock)
	coursesModule.Open = appscope.Open
	// Notes (outil Notes) : fichiers texte dans Documents/Notes.
	notesDir := notes.DefaultDir(storage.UserDir(filepath.Dir(*config), home, "XDG_DOCUMENTS_DIR"), home)
	if *mock {
		notesDir = filepath.Join(*config, "documents", "Notes")
	}
	notesModule := notes.New(notesDir)
	if *mock {
		notesModule.DataHome = *config
	}
	notesModule.OpenDir = appscope.Open
	// Agenda : Documents/Agenda/agenda.ics, rappels en notification.
	calPath := calendar.DefaultPath(storage.UserDir(filepath.Dir(*config), home, "XDG_DOCUMENTS_DIR"), home)
	if *mock {
		calPath = filepath.Join(*config, "documents", "Agenda", "agenda.ics")
		calendar.Seed(calPath)
	}
	calModule := calendar.New(calPath, filepath.Join(*config, "calendar.json"))
	calModule.Sleep = !*mock
	calModule.OpenDir = appscope.Open
	calModule.Notify = func(o calendar.Occurrence) { notifier.Add(agendaNotice(o, time.Now(), prefs.Lang()), 0) }
	// Sauvegarde du dossier personnel sur un disque USB (à la demande, ou dès que ce disque est branché).
	backupModule := backup.New(filepath.Join(*config, "backup.json"), storagePaths.Home, storageModule, *mock)
	backup.OpenDir = appscope.Open
	backupModule.NotifyStart = func(label string) { notifier.Add(backupStartNotice(label, prefs.Lang()), 0) }
	backupModule.Notify = func(r backup.Result, label string) { notifier.Add(backupNotice(r, label, prefs.Lang()), 0) }
	// Réseau à page de connexion (hôtel, gare…) : prévenir, puis ouvrir la page dans le navigateur. L'adresse
	// de test de NetworkManager, en HTTP, est interceptée par le portail qui renvoie vers sa page.
	netModule := netmod.New(netBackend)
	netModule.OnPortal = func() {
		notifier.Add(portalNotice(prefs.Lang()), 0)
		_ = appscope.Open("http://connectivity-check.debian.net/")
	}
	// VPN : connexion établie, impossible ou perdue, avec la cause quand NetworkManager la donne. VPN perdu
	// sans qu'on l'ait demandé : les clients torrent ouverts sont fermés (sinon ils continuent hors du VPN).
	netModule.OnVPN = func(ev netmod.VPNEvent) {
		var closed []string
		if ev.Event == "lost" {
			if *mock {
				log.Print("[mock] VPN perdu : fermeture des clients torrent")
			} else {
				closed = apps.CloseTorrents()
			}
		}
		notifier.Add(vpnNotice(ev, closed, prefs.Lang()), 0)
	}
	audioModule := audio.New(audioBackend, audioEvery)
	if *mock {
		audioModule.SetMeter(audio.MockMeter{})
	} else {
		audioModule.MuteMicOnce(filepath.Join(dataDir(), "mic-muted"))
	}
	sshModule := ssh.New(ssh.System{}, helperCaller)
	if *mock {
		ms := ssh.NewMock()
		sshModule = ssh.New(ms, ms)
		sshModule.Watch = ms.Watch
	}
	idleModule := idle.New(prefs.Current, func() bool { b, _ := powerBackend.Battery(); return !b.Present || b.OnAC }, idleRunner)
	if !*mock {
		idleModule.NoPassword = func() bool {
			var empty bool
			return helperCaller.Call("OwnPasswordEmpty", []any{&empty}) == nil && empty
		}
	}
	// Enregistrement de l'écran : notification à la fin, avec le fichier (dossier Vidéos).
	captureModule := capture.New(*mock)
	captureModule.Title = func() string { return tr(prefs.Lang(), "capture.recording", nil) }
	captureModule.Notify = func(saved bool, file string) {
		notifier.Add(captureNotice(saved, strings.TrimPrefix(file, home+"/"), prefs.Lang()), 0)
	}
	// Utilitaire torrent : copie du dossier des torrents terminés vers un autre PC (bilan en notification).
	ctPaths := copytorrents.DefaultPaths(home, filepath.Dir(*config))
	if *mock {
		// Simulation : tout dans le dossier de développement, jamais dans le vrai dossier personnel.
		ctPaths = copytorrents.Paths{Home: filepath.Dir(*config), ConfigHome: *config, Config: filepath.Join(*config, "copy-torrents.json"),
			KnownHosts: filepath.Join(*config, "copy-torrents-known_hosts"), Key: filepath.Join(*config, "crazyfox-to-pc"),
			Sent: filepath.Join(*config, "copy-torrents-sent.json"), Hook: "/bin/true"}
	}
	ctModule := copytorrents.New(ctPaths, helperCaller, *mock)
	if *mock {
		ctModule.Watch = nil // outils toujours présents en simulation
	}
	ctModule.Notify = func(r copytorrents.Result, host string) { notifier.Add(copyTorrentsNotice(r, host, prefs.Lang()), 0) }
	// Administrateurs sans mot de passe : validation silencieuse des réglages (auth), avertissement (comptes).
	passwordless := func() []string {
		var names []string
		if err := helperCaller.Call("PasswordlessAdmins", []any{&names}); err != nil {
			return nil
		}
		return names
	}
	usersModule := users.New(userSource, helperCaller)
	if !*mock {
		usersModule.Passwordless = passwordless
	}
	mods := []api.Module{
		systemModule,
		captureModule,
		ctModule,
		sshModule,
		storageModule,
		backupModule,
		coursesModule,
		notesModule,
		calModule,
		installermod.New(helperCaller, *mock),
		langs,
		prefs,
		appsModule,
		tasksModule,
		powerModule,
		// Luminosité changée ailleurs : les touches passent par foxd, une vérification toutes les 10 s suffit.
		display.New(displayBackend, display.NewOutputs(outputBackend, filepath.Join(*config, "displays.json")), 10*time.Second),
		netModule,
		notifier,
		bluetooth.New(btBackend),
		printers.New(printBackend),
		updModule,
		storeModule,
		libModule,
		links.New(*config, func() []settings.Link { return prefs.Current().Links }),
		wallpaper.New(*config, func(v string) error { _, err := prefs.Set(settings.Patch{Wallpaper: &v}); return err }),
		assistant.New(asCfg),
		sysconf.New(sysBackend, helperCaller),
		usersModule,
		auth.New(*mock, passwordless),
		idleModule,
		audioModule,
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	b := bus.New()
	for _, m := range mods {
		m.Start(ctx, b)
	}
	handler := api.NewHandler(b, mods)

	var servers []*http.Server
	ln, err := listenUnix(*socket)
	if err != nil {
		log.Fatalf("socket %s : %v", *socket, err)
	}
	servers = append(servers, serve(ln, handler))
	log.Printf("foxd %s à l'écoute sur %s", version, *socket)

	if *devHTTP != "" {
		// Jamais sur le vrai système : le port n'a pas d'authentification et servirait les vraies données
		// (conversations de l'Assistant, réglages).
		if !*mock {
			log.Fatal("dev-http : seulement avec --mock")
		}
		ln, err := listenLoopback(*devHTTP)
		if err != nil {
			log.Fatalf("dev-http : %v", err)
		}
		servers = append(servers, serve(ln, devHandler(*shellDir, *devHTTP, handler)))
		log.Printf("développement : http://%s/", *devHTTP)
	}

	<-ctx.Done()
	shutdown, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	for _, s := range servers {
		_ = s.Shutdown(shutdown)
	}
	_ = os.Remove(*socket)
}
