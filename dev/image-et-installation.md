# Image et installation

> Construction de l'ISO, installation, partitionnement et session live. Extrait du plan de développement ([index](README.md)), numérotation des sections conservée.

## 18. Construction de l'image et installation

### 18.1 Chaîne de construction
```
mmdebstrap (trixie, variant=minbase) 
  → ajout des paquets § 5 + dépôt CrazyFox
  → configuration (crazyfox-defaults)
  → nettoyage (docs, man, locales inutiles via dpkg path-exclude)
  → squashfs (zstd)
  → live-build : ISO hybride BIOS + UEFI (USB et DVD)
```
- Script unique `image/build.sh`, exécutable en CI (conteneur Debian).
- Constructions **reproductibles** (`SOURCE_DATE_EPOCH`), artefacts signés.
- Variante **VM** (qcow2) pour les tests automatiques.

### 18.2 Gains de taille prévus
- Exclusion de `/usr/share/doc`, `/usr/share/man`, locales non supportées (`dpkg path-exclude`).
- Pas de `recommends` APT par défaut (`APT::Install-Recommends "false"`) - choix explicite des dépendances utiles.
- Firmwares : tous inclus dans l'ISO live, **purge des firmwares inutiles après installation** (détection matériel).

### 18.3 Installation
| Version | Installeur |
|---|---|
| **v1** | debian-installer avec preseed (rapide à mettre en place, fiable) - écrans minimum : langue, clavier, disque |
| **v2** | **Installeur web CrazyFox** depuis la session live : même design, choix du disque, partitionnement automatique, copie du squashfs, GRUB, premier compte - fait en 0.2.13 (`foxd-helper` `InstallSystem`, `shell/apps/installer`), d-i en secours jusqu'à validation sur les PC de test |

Options du noyau : `quiet splash` (écran Plymouth), plus `loglevel=3 rd.udev.log_level=3` et `initcall_blacklist=crb_acpi_driver_init,init_tis` depuis la 0.2.20 (`/etc/default/grub.d/crazyfox.cfg` sur le système installé, `--bootappend-live` pour le live) : `quiet` seul laisse s'afficher les erreurs du noyau par-dessus l'écran de démarrage (sur le PC de test : défauts DMAR du contrôleur Intel ME, TPM qui ne répond pas, carte son HDMI de la carte NVIDIA sans codec). Elles restent dans le journal et le rapport de diagnostic. `initcall_blacklist` : les pilotes TPM, intégrés au noyau Debian (`CONFIG_TCG_CRB=y`, `CONFIG_TCG_TIS=y`, donc impossibles à écarter par modprobe), ne démarrent pas ; CrazyFox ne se sert pas du TPM (fscrypt), et sur le PC de test la puce ne répond pas : deux délais de 2 s avant l'initramfs (`dmesg`, `Run /init` à 4,8 s). Initramfs : `RESUME=none` (`/etc/initramfs-tools/conf.d/zz-crazyfox-noresume`, lu après le `resume` de l'installeur) : pas d'hibernation dans CrazyFox, l'initramfs ne cherche plus d'image sur la partition d'échange (0,3 à 0,5 s).

Carte NVIDIA secondaire (0.2.32) : une carte NVIDIA de classe PCI 0302 (« 3D controller », portables à double carte, aucune sortie d'écran) ne charge plus `nouveau` (`/usr/lib/modprobe.d/crazyfox-nvidia.conf` : alias de configuration, prioritaire sur ceux des modules, vers une commande `install` qui charge le pilote propriétaire `nvidia` s'il a été installé à la main, rien sinon). Une règle udev (`60-crazyfox-nvidia.rules`) met `power/control` sur `auto` : sans pilote, la carte et son port PCIe passent en D3cold. Origine : sur l'ASUS X751LJ (GeForce 920M, GK208BM), le noyau Debian 6.12.118 se fige au chargement de `nouveau` (« timer: stalled at ffffffffffffffff »), au démarrage comme par `modprobe` à la main, alors que le 6.12.113 l'initialise sans erreur sur la même machine (essais du 25/11/2026). Les cartes NVIDIA de classe 0300 (VGA, avec sorties) gardent `nouveau`. Limite : si `nouveau` est chargé pour une autre carte ou à la main, il s'attache aussi à la carte secondaire. Validé sur l'ASUS le 25/11/2026 (fichiers posés à la main, sans autre blocage) : démarrage sur le 6.12.118, `nouveau` absent, carte, fonction audio et port PCIe en D3cold, mise en veille et réveil corrects. Reste dans le journal, sans effet : `snd_hda_intel 0000:04:00.1: Unable to change power state from D3cold to D0` (son HDMI de la carte, qui n'avait déjà aucun codec).

### 18.4 Partitionnement par défaut
| Partition | Taille | Système de fichiers |
|---|---|---|
| EFI (si UEFI) | 512 Mo | FAT32 |
| `/` | 20 Go min (ou tout le disque en mode simple) | ext4 (v1) / Btrfs (option v2) |
| `/home` (si disque ≥ 64 Go) | reste | ext4 avec option `encrypt` (fscrypt) |
| Swap | - | **zram** (pas de partition), fichier swap pour hibernation en option |

### 18.5 Session live
- Démarre directement dans CrazyFox (essai sans installer), icône « Installer CrazyFox » sur le bureau.
