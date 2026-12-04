# adw-gtk3 v6.5

Thème GTK3 (et GTK4 sans libadwaita) au style de libadwaita : les applications GTK3 (Thunar, Mousepad,
File Roller…) ressemblent aux applications GTK4 et au shell de CrazyFox. Absent de Debian 13.

- Source : https://github.com/lassekongo83/adw-gtk3/releases/tag/v6.5 (`adw-gtk3v6.5.tar.xz`, version compilée)
- SHA-256 : `a81780fadfc432be0fc3d89c4ebb41aa28e4f032d42c36f9789c57dd10cfa41c` (vérifié à l'installation, Makefile)
- Licence : LGPL-2.1-or-later (projet adw-gtk3)
- Installé dans `/usr/share/themes/adw-gtk3` et `adw-gtk3-dark` par le paquet crazyfox-session ;
  foxd choisit l'un ou l'autre selon le thème (Réglages > Apparence).
- Seule la partie `gtk-3.0` est installée : la feuille `gtk-4.0` utilise `@media`, inconnu de GTK 4.18
  (Debian 13), ce qui remplissait le journal d'erreurs « Theme parser error » ; les applications GTK4
  gardent le thème par défaut.
