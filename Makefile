# CrazyFox — commandes de développement.
#   make dev      shell + foxd simulé sur http://127.0.0.1:7777
#   make test     tests Go + vérifications (traductions, contrastes)
#   make build    binaires foxd et foxshell
#   make sprites  régénère les planches du renard (sources privées dans _DEV/)

DEV_ADDR ?= 127.0.0.1:7777
# Socket et réglages simulés : dossier privé de l'utilisateur, pas un chemin prévisible dans /tmp.
DEV_DIR ?= $(patsubst %/,%,$(or $(XDG_RUNTIME_DIR),$(HOME)/.cache))/crazyfox-dev
GOFLAGS_REL = -trimpath

.PHONY: dev test check build foxd foxshell sprites install clean

dev: foxd
	foxd/bin/foxd --mock --mock-apps foxd/testdata/share --catalog catalog --dev-http $(DEV_ADDR) --shell shell --socket $(DEV_DIR)/foxd.sock --config $(DEV_DIR)/config

test: check
	node --test tests/shell
	cd foxd && go vet ./... && go test ./...

check:
	node tools/i18n-check.mjs
	node tools/contrast-check.mjs

build: foxd foxshell

# Version : première ligne de debian/changelog, « crazyfox (0.1.0) … ».
VERSION ?= $(shell head -1 debian/changelog 2>/dev/null | cut -d'(' -f2 | cut -d')' -f1)
ifeq ($(VERSION),)
VERSION = 0.0.0-dev
endif
GOFLAGS_REL += -ldflags "-s -w -X main.version=$(VERSION)"

foxd:
	cd foxd && go build $(GOFLAGS_REL) -o bin/foxd ./cmd/foxd
	cd foxd && go build $(GOFLAGS_REL) -o bin/foxd-helper ./cmd/foxd-helper
	cd foxd && go build $(GOFLAGS_REL) -o bin/crazyfox-accessx ./cmd/crazyfox-accessx
	cd foxd && go build $(GOFLAGS_REL) -o bin/sd_crazyfox ./cmd/sd-crazyfox

foxshell:
	cd foxshell && (test -d build || meson setup build) && meson compile -C build

sprites:
	cd tools && npm install --no-audit --no-fund && node fox-sprites.mjs

install: build
	install -Dm755 foxd/bin/foxd $(DESTDIR)/usr/bin/foxd
	install -Dm644 -t $(DESTDIR)/usr/share/crazyfox/ai/prompts ai/prompts/fr.md ai/prompts/en.md
	install -Dm644 image/config/system/crazyfox-tmpfiles.conf $(DESTDIR)/usr/lib/tmpfiles.d/crazyfox.conf
	install -Dm644 image/config/system/crazyfox-sysctl.conf $(DESTDIR)/usr/lib/sysctl.d/60-crazyfox.conf
	install -Dm644 -t $(DESTDIR)/usr/share/crazyfox/catalog catalog/apps.json catalog/apps.json.sig catalog/zim-selections.json catalog/zim-selections.json.sig catalog/models.json catalog/models.json.sig
	install -Dm755 foxshell/build/foxshell $(DESTDIR)/usr/bin/foxshell
	install -Dm755 foxshell/build/crazyfox-gpu-probe $(DESTDIR)/usr/bin/crazyfox-gpu-probe
	install -Dm755 image/config/crazyfox-session $(DESTDIR)/usr/bin/crazyfox-session
	install -Dm755 image/config/crazyfox-greeter $(DESTDIR)/usr/bin/crazyfox-greeter
	install -Dm755 image/config/crazyfox-greeter-reader $(DESTDIR)/usr/bin/crazyfox-greeter-reader
	install -Dm644 image/config/xkb.sh $(DESTDIR)/usr/share/crazyfox/xkb.sh
	install -Dm644 image/config/render.sh $(DESTDIR)/usr/share/crazyfox/render.sh
	install -Dm644 image/config/greeter/rc.xml $(DESTDIR)/usr/share/crazyfox/greeter/rc.xml
	for f in rc.xml autostart environment; do install -Dm644 image/config/labwc/$$f $(DESTDIR)/usr/share/crazyfox/labwc/$$f; done
	install -Dm644 image/config/gtklock/crazyfox.ui $(DESTDIR)/usr/share/crazyfox/gtklock/crazyfox.ui
	# Variante pour un compte sans mot de passe : champ et libellé masqués (no-show-all) et champ hors du
	# parcours au clavier ; bouton « Déverrouiller » écrit en toutes lettres, sur toute la largeur ; le
	# module crazyfox-switch lui donne le focus (Entrée suffit) ; foxd la choisit (module idle).
	sed -e 's|<property name="name">input-label</property>|&<property name="no-show-all">1</property>|' \
	    -e 's|<property name="name">input-field</property>|&<property name="no-show-all">1</property><property name="can-focus">0</property>|' \
	    -e 's|<property name="name">unlock-button</property>|&<property name="has-focus">1</property><property name="can-default">1</property><property name="has-default">1</property><property name="hexpand">1</property>|' \
	    -e 's|<property name="name">unlock-icon</property>|&<property name="visible">0</property><property name="no-show-all">1</property>|' \
	    -e 's|<property name="name">unlock-label</property>|&<property name="visible">1</property><property name="no-show-all">0</property>|' \
	    image/config/gtklock/crazyfox.ui > $(DESTDIR)/usr/share/crazyfox/gtklock/crazyfox-nopass.ui
	install -Dm644 foxshell/build/crazyfox-switch.so $(DESTDIR)/usr/share/crazyfox/gtklock/crazyfox-switch.so
	mkdir -p $(DESTDIR)/usr/share/locale/fr/LC_MESSAGES
	msgfmt -o $(DESTDIR)/usr/share/locale/fr/LC_MESSAGES/gtklock.mo image/config/gtklock/fr.po
	echo "a81780fadfc432be0fc3d89c4ebb41aa28e4f032d42c36f9789c57dd10cfa41c  third_party/adw-gtk3/adw-gtk3v6.5.tar.xz" | sha256sum -c --quiet
	mkdir -p $(DESTDIR)/usr/share/themes
	# Partie GTK3 seulement : la feuille GTK4 (@media) n'est pas comprise par GTK 4.18 de Debian 13.
	tar -xJf third_party/adw-gtk3/adw-gtk3v6.5.tar.xz -C $(DESTDIR)/usr/share/themes --exclude='*/gtk-4.0'
	install -Dm644 image/config/greetd/config.toml $(DESTDIR)/usr/share/crazyfox/greetd/config.toml
	install -Dm644 -t $(DESTDIR)/usr/share/plymouth/themes/crazyfox image/config/plymouth/crazyfox/*
	install -Dm644 image/config/xdg/crazyfox-mimeapps.list $(DESTDIR)/etc/xdg/crazyfox-mimeapps.list
	install -Dm644 image/config/firefox/crazyfox-prefs.js $(DESTDIR)/usr/lib/firefox/defaults/pref/crazyfox-prefs.js
	install -Dm644 image/config/zram/zram-generator.conf $(DESTDIR)/usr/lib/systemd/zram-generator.conf.d/crazyfox.conf
	install -Dm644 image/config/icons/CrazyFox/index.theme $(DESTDIR)/usr/share/icons/CrazyFox/index.theme
	install -Dm644 -t $(DESTDIR)/usr/share/icons/CrazyFox/scalable/places image/config/icons/CrazyFox/scalable/places/*.svg
	install -Dm644 -t $(DESTDIR)/usr/share/icons/CrazyFox/scalable/apps image/config/icons/CrazyFox/scalable/apps/*.svg
	install -Dm644 image/config/oomd/user-oomd.conf $(DESTDIR)/usr/lib/systemd/system/user@.service.d/90-crazyfox-oomd.conf
	for s in pipewire pipewire-pulse wireplumber filter-chain dbus at-spi-dbus-bus gvfs-daemon dconf; do \
		install -Dm644 image/config/oomd/omit.conf $(DESTDIR)/usr/lib/systemd/user/$$s.service.d/90-crazyfox-oomd.conf; done
	install -Dm644 image/config/firefox/policies.json $(DESTDIR)/etc/firefox/policies/policies.json
	install -Dm755 image/config/install/late.sh $(DESTDIR)/usr/share/crazyfox/install/late.sh
	install -Dm644 image/config/apt/crazyfox.sources $(DESTDIR)/usr/share/crazyfox/install/crazyfox.sources
	install -Dm644 image/config/apt/51crazyfox-unattended-upgrades $(DESTDIR)/etc/apt/apt.conf.d/51crazyfox-unattended-upgrades
	install -Dm644 image/config/environment.d/60-crazyfox-games.conf $(DESTDIR)/usr/lib/environment.d/60-crazyfox-games.conf
	install -Dm644 image/config/environment.d/60-crazyfox-qt.conf $(DESTDIR)/usr/lib/environment.d/60-crazyfox-qt.conf
	install -Dm644 image/config/grub/crazyfox.cfg $(DESTDIR)/etc/default/grub.d/crazyfox.cfg
	install -Dm644 image/config/initramfs/zz-crazyfox-noresume $(DESTDIR)/etc/initramfs-tools/conf.d/zz-crazyfox-noresume
	install -Dm644 image/config/nvidia/crazyfox-nvidia.conf $(DESTDIR)/usr/lib/modprobe.d/crazyfox-nvidia.conf
	install -Dm644 image/config/nvidia/60-crazyfox-nvidia.rules $(DESTDIR)/usr/lib/udev/rules.d/60-crazyfox-nvidia.rules
	install -Dm644 image/config/ssh/crazyfox.conf $(DESTDIR)/etc/ssh/sshd_config.d/crazyfox.conf
	install -Dm755 image/config/system/crazyfox-firewall $(DESTDIR)/usr/libexec/crazyfox/crazyfox-firewall
	install -Dm755 image/config/system/crazyfox-capture $(DESTDIR)/usr/libexec/crazyfox/crazyfox-capture
	install -Dm755 image/config/system/copy-torrents-done $(DESTDIR)/usr/libexec/crazyfox/copy-torrents-done
	install -Dm644 image/config/system/crazyfox-firewall.service $(DESTDIR)/usr/lib/systemd/system/crazyfox-firewall.service
	install -Dm755 image/config/system/crazyfox-vpn-dispatcher $(DESTDIR)/usr/lib/NetworkManager/dispatcher.d/90-crazyfox-vpn
	install -Dm644 image/config/glib/90_crazyfox.gschema.override $(DESTDIR)/usr/share/glib-2.0/schemas/90_crazyfox.gschema.override
	install -Dm644 image/config/keys/crazyfox-archive-keyring.gpg $(DESTDIR)/usr/share/keyrings/crazyfox-archive-keyring.gpg
	mkdir -p $(DESTDIR)/usr/share/crazyfox
	rm -rf $(DESTDIR)/usr/share/crazyfox/shell
	cp -r shell $(DESTDIR)/usr/share/crazyfox/shell
	install -Dm644 image/config/foxd.service $(DESTDIR)/usr/lib/systemd/user/foxd.service
	install -Dm755 foxd/bin/foxd-helper $(DESTDIR)/usr/libexec/crazyfox/foxd-helper
	install -Dm644 image/config/system/org.crazyfox.helper.policy $(DESTDIR)/usr/share/polkit-1/actions/org.crazyfox.helper.policy
	install -Dm644 image/config/system/50-crazyfox.rules $(DESTDIR)/usr/share/polkit-1/rules.d/50-crazyfox.rules
	install -Dm644 image/config/system/org.crazyfox.Helper.conf $(DESTDIR)/usr/share/dbus-1/system.d/org.crazyfox.Helper.conf
	install -Dm644 image/config/system/org.crazyfox.Helper.service $(DESTDIR)/usr/share/dbus-1/system-services/org.crazyfox.Helper.service
	install -Dm644 image/config/system/crazyfox-helper.service $(DESTDIR)/usr/lib/systemd/system/crazyfox-helper.service
	install -Dm755 foxd/bin/crazyfox-accessx $(DESTDIR)/usr/libexec/crazyfox/crazyfox-accessx
	install -Dm644 image/config/system/crazyfox-accessx.service $(DESTDIR)/usr/lib/systemd/system/crazyfox-accessx.service
	# Voix du lecteur d'écran : module crazyfox de speech-dispatcher (Piper), choisi par défaut.
	install -Dm755 foxd/bin/sd_crazyfox $(DESTDIR)/usr/lib/speech-dispatcher-modules/sd_crazyfox
	install -Dm644 image/config/speech/crazyfox-module.conf $(DESTDIR)/etc/speech-dispatcher/modules/crazyfox.conf
	install -Dm644 image/config/speech/crazyfox-client.conf $(DESTDIR)/etc/speech-dispatcher/clients/crazyfox.conf
	install -Dm644 image/config/system/greetd-crazyfox.conf $(DESTDIR)/usr/lib/systemd/system/greetd.service.d/crazyfox.conf
	install -Dm644 image/config/system/cups-browsed-crazyfox.conf $(DESTDIR)/usr/lib/systemd/system/cups-browsed.service.d/crazyfox.conf
	install -Dm644 image/config/system/logind-crazyfox.conf $(DESTDIR)/usr/lib/systemd/logind.conf.d/40-crazyfox.conf

clean:
	rm -rf foxd/bin foxshell/build
