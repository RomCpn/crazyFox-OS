# Installer CrazyFox

## L'ordinateur qu'il faut

| | Minimum | Recommandé | Confortable |
|---|---|---|---|
| Processeur | 64 bits (x86_64, vers 2008 et après) | 64 bits avec SSE4.2 | 64 bits avec AVX2 (vers 2013 et après) |
| Mémoire | 2 Go | 4 Go | 8 Go ou plus |
| Disque | 16 Go, disque dur accepté | 32 Go, SSD | 64 Go, SSD |
| Assistant IA | non | petit modèle | modèle le plus complet |

Les ordinateurs uniquement 32 bits ne sont pas pris en charge (Debian 13 ne les prend plus en charge).
Le démarrage fonctionne en BIOS comme en UEFI.

## 1. Préparer la clé USB

1. Téléchargez l'image sur le [site officiel](https://crazyfox.alchimiedupixel.fr/crazyfox-os/).
   Le fichier `SHA256SUMS` publié à côté permet de vérifier qu'elle est complète.
2. Copiez-la sur une clé USB de 4 Go ou plus avec [balenaEtcher](https://etcher.balena.io/),
   ou avec Rufus en mode **DD**. Tout le contenu de la clé est effacé.

## 2. Essayer sans rien installer

Démarrez l'ordinateur sur la clé (touche du menu de démarrage, souvent Échap, F8, F9, F11 ou F12
selon la marque). CrazyFox s'ouvre directement : c'est la session d'essai. Rien n'est écrit sur le disque,
vous pouvez tout essayer (Wi-Fi, son, écran) avant de décider.

Au menu de démarrage :

- touche **r** : session d'essai avec le lecteur d'écran déjà actif ;
- touche **s** : installation avec synthèse vocale.

Un bip retentit quand le menu s'affiche (démarrage UEFI), pour savoir quand appuyer.

## 3. Installer

Cliquez sur **« Installer CrazyFox »** sur le bureau de l'essai (ou dans le menu des applications),
ou choisissez « Start installer » au menu de démarrage.

Une seule question est posée : **le disque où installer**. Ce disque est entièrement effacé :
sauvegardez d'abord ce qui doit l'être. L'installation n'a pas besoin d'Internet.

## 4. Premier démarrage

Retirez la clé et redémarrez. L'accueil vous guide en quelques étapes :

1. **Langue** ;
2. **Clavier** (AZERTY, QWERTY, BÉPO…, avec un aperçu et un champ d'essai) ;
3. **Compte** : votre nom et, si vous le souhaitez, un mot de passe ;
4. **Internet** : choix du réseau Wi-Fi (étape absente sans carte Wi-Fi ; on peut la passer) ;
5. **Apparence** : thème clair ou sombre, couleur d'accent, fond d'écran ;
6. **Applications** : quelques logiciels proposés à installer tout de suite ;
7. **C'est prêt** : les premiers raccourcis à connaître.

### Avec ou sans mot de passe ?

- **Sans mot de passe**, l'ordinateur s'ouvre directement sur le bureau.
- **Avec un mot de passe**, il est demandé à l'ouverture et au déverrouillage. Il permet aussi de
  **chiffrer le dossier personnel** (Réglages > Comptes) : notez alors la clé de récupération proposée,
  car sans mot de passe ni clé, les fichiers sont perdus.

Suite : [Premiers pas](premiers-pas.md).
