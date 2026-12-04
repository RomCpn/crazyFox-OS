package helper

// Fichiers du système écrits par foxd-helper (root) et lus par foxd.
const (
	GreetdConfig = "/etc/greetd/config.toml"
	// AvatarDir : photos des comptes (emplacement d'AccountsService), lisibles par l'écran de connexion.
	AvatarDir = "/var/lib/AccountsService/icons"
	// FirstAccountFile : posé par l'installeur (late.sh) ; contient le nom du compte provisoire, créé sans
	// mot de passe et ouvert automatiquement au premier démarrage, retiré une fois le compte choisi.
	FirstAccountFile = "/var/lib/crazyfox/first-account"
	// UpdatesStamp : date de la dernière recherche de mises à jour réussie (apt-get update par foxd-helper).
	UpdatesStamp = "/var/lib/crazyfox/updates-checked"
	// InhibitWho : nom des verrous d'extinction de foxd-helper pendant une installation (logind) ; le motif
	// est le nom de la tâche (store, install, security…).
	InhibitWho = "CrazyFox"

	// Réglages du système écrits par foxd-helper, relus par foxd pour les Réglages.
	KeyboardFile = "/etc/default/keyboard"
	LocaleFile   = "/etc/default/locale"
	LogindConf   = "/etc/systemd/logind.conf.d/50-crazyfox.conf"
	AptSources   = "/etc/apt/sources.list.d/crazyfox.sources"
	AutoUpgrades = "/etc/apt/apt.conf.d/20auto-upgrades"
	// AccessxConfig : touches rémanentes et lentes (lu par crazyfox-accessx, qui a sa propre copie du chemin) ;
	// AccessxState : modificateurs maintenus, écrit par crazyfox-accessx.
	AccessxConfig = "/etc/crazyfox/accessx.json"
	AccessxState  = "/run/crazyfox/accessx-state.json"
	// LoginReaderFlag : présent, l'écran de connexion démarre avec le lecteur d'écran (crazyfox-greeter).
	LoginReaderFlag = "/var/lib/crazyfox/screen-reader"
	// LoginLookFile : thème, accent et taille du texte de l'écran de connexion (LoginLook, lu par foxshell).
	LoginLookFile = "/var/lib/crazyfox/login-look.json"
	// LiveMedium : support du système live (clé USB), monté par live-boot.
	LiveMedium = "/run/live/medium"
	// ZimDir, ModelsDir : bibliothèque hors ligne et modèles de l'assistant, partagés par les comptes.
	ZimDir    = "/var/lib/crazyfox/zim"
	ModelsDir = "/var/lib/crazyfox/models"
)

// HumanUID : compte humain (UID 1000 à 59999, plage des comptes ordinaires de Debian).
func HumanUID(uid int) bool { return uid >= 1000 && uid < 60000 }
