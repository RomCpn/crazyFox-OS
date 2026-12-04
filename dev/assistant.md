# Assistant IA local

> Moteur, modèles, sources et interface de l'assistant. Extrait du plan de développement ([index](README.md)), numérotation des sections conservée.

## 12. Assistant IA local

### 12.1 Moteur
- `llama-server` (llama.cpp, compilé avec plusieurs variantes CPU : AVX2, AVX, SSE4 - sélection automatique). Lancé par foxd à la première question, dans son propre groupe systemd (`app-crazyfox-assistant-<pid>.scope`, arrêté avec foxd) : en cas de mémoire saturée, systemd-oomd peut l'arrêter sans toucher au reste, et la question suivante le relance (0.2.28).
- Service systemd **démarré à la demande** par foxd, **arrêté après 10 min d'inactivité** (réglable) pour libérer la RAM.
- Modèles stockés dans `/var/lib/crazyfox/models/`, téléchargés depuis la logithèque (Hugging Face), vérifiés par SHA-256.

### 12.2 Choix du modèle selon le matériel
| RAM totale | CPU | Modèle proposé | Taille |
|---|---|---|---|
| ≥ 8 Go | AVX2 | **Qwen3.5-4B Q4_K_M** | ~2,7 Go |
| 4-8 Go | AVX | Qwen3.5-2B Q4_K_M | ~1,3 Go |
| 3-4 Go | toute | Qwen3.5-0.8B Q4_K_M | ~0,6 Go |
| < 3 Go | - | Assistant non proposé | - |

Un **mini-test de performance** au premier lancement mesure les tokens/s et confirme ou ajuste le choix.

### 12.3 Sources de l'assistant

> Mise en œuvre : la recherche est faite par foxd **avant** la génération (les petits modèles n'appellent pas d'outils de façon fiable) ; les extraits sont numérotés et cités. Le tableau décrit les sources et leurs autorisations.

| Outil | Source | Autorisation |
|---|---|---|
| `zim_search(zim_id, query)` | kiwix-serve, recherche plein texte → top 3 articles → texte nettoyé, découpé en extraits | Toujours (local) |
| `zim_read(zim_id, path)` | Lecture d'un article précis | Toujours (local) |
| `wiki_search(lang, query)` | API REST de Wikipédia | **Interrupteur « Wikipédia en ligne »** |
| `web_search(query)` | Moteur configurable (voir § 23) | **Bouton « Chercher sur le web »**, à chaque fois |
| `web_read(url)` | Téléchargement + extraction du texte principal | Lié à la recherche web |

### 12.4 Interface
- Sélecteur de **sources** en haut : `Aucune` · `ZIM : <choix>` · `Wikipédia en ligne` · `Web`.
- Réponses affichées au fil de l'eau (streaming), **sources citées** en bas avec liens (ouvre le ZIM ou Firefox).
- Historique local des conversations (chiffré avec le dossier perso), suppression en un clic.
- Bouton **« Arrêter »**, indicateur « modèle en chargement » et RAM utilisée.
- Accessible depuis le **lanceur** : taper une question → « Demander à l'assistant ».
- **Lecture à voix haute** (option, désactivée par défaut) : voix Piper du lecteur d'écran, par speech-dispatcher ; bouton « Arrêter la lecture » et Échap ; rien quand Orca est actif (il lit déjà la réponse). Phrase par phrase pendant la génération (première phrase lue dès qu'elle est écrite).

### 12.5 Prompt système
- Fourni en fichier par langue (`ai/prompts/fr.md`, `en.md`), modifiable.
- Consignes : répondre dans la langue de l'interface, citer les sources, dire quand l'information manque.
