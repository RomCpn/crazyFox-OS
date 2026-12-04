# Mises à jour, sécurité et sauvegarde

## Mises à jour

CrazyFox cherche les mises à jour au démarrage, puis toutes les 6 heures, et vous prévient par une
notification. Dans **Réglages > Mises à jour** :

- **Tout installer** met à jour Debian, Firefox et CrazyFox en une fois ; un redémarrage termine parfois la mise à jour ;
- **Correctifs de sécurité automatiques** : les correctifs de sécurité de Debian s'installent en arrière-plan,
  sans rien demander ;
- si une mise à jour échoue, la cause est expliquée (connexion, place, autre installation en cours…).

Les mises à jour de CrazyFox viennent du [site officiel](https://crazyfox.alchimiedupixel.fr/crazyfox-os/),
dans un dépôt signé : un fichier modifié serait refusé.

## Vie privée

- Aucune télémétrie, aucun compte en ligne demandé.
- L'assistant fonctionne sur l'ordinateur ; Wikipédia et le web ne sont consultés que sur votre demande.
- Les applications et les catalogues sont vérifiés par signature avant installation.

## Protection de l'ordinateur

- **Pare-feu** actif : les connexions entrantes sont bloquées, sauf celles dont l'ordinateur a besoin
  (imprimantes du réseau, clients torrent installés, connexion à distance si vous l'activez).
- **Connexion à distance (SSH)** : désactivée par défaut, Réglages > Comptes ; réservée aux administrateurs avec mot de passe.
- **Comptes standard** : ils ne peuvent pas modifier le système sans le mot de passe d'un administrateur.
- **Chiffrement du dossier personnel** (Réglages > Comptes, avec un mot de passe) : vos fichiers sont illisibles
  sans le mot de passe. Gardez la clé de récupération en lieu sûr.

## Sauvegarde

Les vieux disques durs finissent par lâcher : sauvegardez votre dossier personnel sur une clé ou un disque USB.

1. Réglages > Sauvegarde, choisissez le disque et le dossier de sauvegarde (rien d'autre n'y est touché).
2. Lancez la sauvegarde, ou laissez-la se faire **automatiquement dès que le disque est branché** (une fois par heure au plus).
3. **Anciennes versions à garder** : aucune (par défaut), 1, 3 ou 10. Elles permettent de retrouver un fichier
   modifié ou supprimé par erreur. Avec « aucune », un fichier supprimé disparaît aussi de la sauvegarde au passage suivant.

« Retrouver un fichier » ouvre la sauvegarde dans le gestionnaire de fichiers.
