# Aide et dépannage

## Une application ne répond plus

Ouvrez le **gestionnaire de tâches** (Ctrl+Maj+Échap ou Ctrl+Alt+Suppr) : chaque application y apparaît avec
la mémoire et le processeur qu'elle utilise. Le bouton « Arrêter » la ferme après confirmation, de force si elle ne répond plus.

Quand la mémoire est saturée, CrazyFox ferme l'application qui en demande le plus et vous prévient ;
le bureau, le son et l'accessibilité ne sont jamais fermés.

## L'ordinateur est lent

- **Réglages > À propos > Faire le bilan** mesure le disque, le processeur, la mémoire et la batterie en une
  vingtaine de secondes, et donne des conseils (passer à un SSD, ajouter de la mémoire…).
- **Mode léger** (Réglages > Apparence) : rendu simplifié pour les ordinateurs sans accélération graphique.
- Profil d'énergie « Performance » (Réglages > Énergie) sur secteur.

## Le Wi-Fi ne fonctionne pas

- Vérifiez le mode avion dans le centre de contrôle (Super+A).
- Sur un Wi-Fi public, utilisez « Ouvrir la page de connexion » dans Réglages > Wi-Fi.
- Certaines cartes ont besoin d'un pilote : la logithèque en propose (catégorie Pilotes), à installer par câble
  ou par le partage de connexion USB d'un téléphone.

## L'ordinateur ne démarre plus après une mise à jour

Une mise à jour peut apporter un nouveau noyau (le cœur du système) qui s'entend mal avec un composant de
l'ordinateur. L'ancien noyau reste installé, on peut redémarrer dessus :

1. Allumez l'ordinateur et appuyez plusieurs fois sur Échap (ou gardez Maj enfoncée) : un menu apparaît.
2. Choisissez « Options avancées » (« Advanced options »), puis la ligne qui porte le numéro de version
   précédent, sans « recovery mode ».
3. Une fois le système démarré, créez un rapport de diagnostic (voir ci-dessous) et signalez le problème.

Cas connu : sur un portable à deux cartes graphiques (Intel et NVIDIA), le démarrage se figeait avec le message
« nouveau: timer: stalled » après une mise à jour de novembre 2026. C'est corrigé depuis la version 0.2.32 :
démarrez sur l'ancien noyau, installez les mises à jour de CrazyFox (Réglages > Mises à jour), redémarrez.

## Signaler un problème

**Réglages > À propos > Créer le rapport** enregistre un rapport de diagnostic dans Téléchargements : matériel,
réseau, son, écrans et journaux. Les noms des comptes, de l'ordinateur et des réseaux, les adresses IP et MAC
et les courriels y sont masqués. Joignez-le à votre message.

Contact et nouveautés : [site officiel](https://crazyfox.alchimiedupixel.fr/crazyfox-os/).
