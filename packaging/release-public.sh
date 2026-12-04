#!/bin/sh
# Prépare la version publique (open source) du dépôt : le contenu du commit courant posé en UN commit
# sur la branche locale `public`, signé RomCpn avec l'adresse noreply de GitHub. Cette branche va aux
# dépôts publics (GitHub, Codeberg) : ils ne reçoivent jamais l'historique de main, qui contient des
# adresses et des noms de machines personnels.
#
# Remotes déclarés dans la config Git locale (hors du dépôt), lus aussi par packaging/git-hooks/pre-push :
#   git config --add crazyfox.public-remote <nom>    dépôts publics ; le premier sert de référence
#   git config --add crazyfox.private-remote <nom>   dépôts privés, qui reçoivent main et son historique
# Un remote GitHub ou Codeberg qui n'est dans aucune des deux listes est refusé au push.
#
# Le parent du commit est `main` du premier dépôt public, relu à chaque appel (aucun parent tant que
# ce dépôt est vide : premier commit). Une version posée mais pas encore poussée n'est jamais
# écrasée : le script refuse. Ni la copie de travail ni la branche courante ne changent (index
# temporaire, `commit-tree`).
#
# Usage : sh packaging/release-public.sh [--dry-run | --push]
#   --dry-run : vérifie l'arbre (fichiers retirés, informations personnelles) sans rien créer.
#   --push    : pousse ensuite la branche `public` vers chaque dépôt public (sinon, rien n'est poussé).
set -eu

BRANCH=public
REMOTE_BRANCH=main
NAME=RomCpn
EMAIL=58253933+RomCpn@users.noreply.github.com
MODE=${1:-}

# Fichiers du dépôt privé qui n'ont pas leur place dans le dépôt public (chemins, séparés par des espaces).
EXCLUDE=""

cd "$(git -C "$(dirname "$0")" rev-parse --show-toplevel)"

# Informations personnelles (adresses, comptes, machines) : aucune ne doit apparaître dans la version
# publique. La liste est privée, hors Git (elle les révélerait) : une expression PCRE par ligne.
LIST=_DEV/depot-public-interdits.txt
if [ ! -s "$LIST" ]; then
  echo "Refus : liste des informations personnelles absente ($LIST)." >&2
  exit 1
fi
FORBIDDEN=$(grep -v -e '^#' -e '^$' "$LIST" | paste -sd'|')
git config core.hooksPath packaging/git-hooks

SOURCE=$(git rev-parse HEAD)
SHORT=$(git rev-parse --short HEAD)
VERSION=$(head -1 debian/changelog | cut -d'(' -f2 | cut -d')' -f1)

if [ -n "$(git status --porcelain --untracked-files=no)" ]; then
  echo "Attention : des modifications ne sont pas commitées. Seul le commit $SHORT est publié." >&2
fi

TMP=$(mktemp -d)
trap 'rm -rf "$TMP"' EXIT

GIT_INDEX_FILE="$TMP/index"; export GIT_INDEX_FILE
git read-tree "$SOURCE"
# shellcheck disable=SC2086
[ -z "$EXCLUDE" ] || git rm -r -q --cached --ignore-unmatch -- $EXCLUDE
TREE=$(git write-tree)
unset GIT_INDEX_FILE

# Garde-fous : fichiers privés, puis informations personnelles dans le texte et les binaires.
LEFT=$(git ls-tree -r --name-only "$TREE" | grep -E '^(_DEV|keys|build|\.vm)/|^(EN-COURS|TRANSFERT|PLAN)\.md$|\.(pem|key|iso)$|(^|/)\.env' || true)
if [ -n "$LEFT" ]; then
  echo "Refus : des fichiers privés restent dans la version publique :" >&2
  echo "$LEFT" >&2
  exit 1
fi
FOUND=$(git grep -n -a -i -P "$FORBIDDEN" "$TREE" | cut -d: -f2- | cut -c1-160 || true)
if [ -n "$FOUND" ]; then
  echo "Refus : une information personnelle reste dans la version publique :" >&2
  echo "$FOUND" >&2
  exit 1
fi

if [ "$MODE" = "--dry-run" ]; then
  echo "Arbre de $SHORT vérifié : $(git ls-tree -r --name-only "$TREE" | wc -l) fichiers, rien de personnel."
  [ -z "$EXCLUDE" ] || echo "Retirés : $EXCLUDE"
  exit 0
fi

# Dépôts publics déclarés ; le premier donne l'état publié (lu sur le dépôt, non sur ce poste).
REMOTES=$(git config --get-all crazyfox.public-remote || true)
REMOTE=$(echo "$REMOTES" | head -1)
if [ -z "$REMOTE" ] || ! git remote get-url "$REMOTE" >/dev/null 2>&1; then
  echo "Refus : aucun dépôt public déclaré. Exemple : git config --add crazyfox.public-remote github" >&2
  exit 1
fi
set +e
git ls-remote --exit-code -q "$REMOTE" "refs/heads/$REMOTE_BRANCH" >/dev/null
STATE=$?
set -e
case $STATE in
  0) git fetch -q "$REMOTE" "$REMOTE_BRANCH"
     PARENT=$(git rev-parse --verify "refs/remotes/$REMOTE/$REMOTE_BRANCH^{commit}") ;;
  2) PARENT="" ;;   # dépôt public encore vide
  *) echo "Refus : dépôt \`$REMOTE\` injoignable." >&2; exit 1 ;;
esac

# Garde-fou : une version posée ici mais pas encore poussée ne s'écrase pas.
LOCAL=$(git rev-parse -q --verify "refs/heads/$BRANCH" || true)
if [ -n "$LOCAL" ] && { [ -z "$PARENT" ] || ! git merge-base --is-ancestor "$LOCAL" "$PARENT"; }; then
  if [ "$MODE" != "--push" ]; then
    echo "Refus : $BRANCH ($(git rev-parse --short "$LOCAL")) contient une version absente de $REMOTE/$REMOTE_BRANCH." >&2
    echo "La pousser (sh packaging/release-public.sh --push) ou, si elle est abandonnée : git branch -D $BRANCH" >&2
    exit 1
  fi
  echo "Version en attente ($(git rev-parse --short "$LOCAL")) poussée telle quelle ; relancer ensuite pour publier main $SHORT." >&2
  PARENT=$LOCAL TREE=$(git rev-parse "$LOCAL^{tree}") SHORT="la version en attente"
fi

if [ -n "$PARENT" ] && [ "$(git rev-parse "$PARENT^{tree}")" = "$TREE" ]; then
  git update-ref "refs/heads/$BRANCH" "$PARENT"
  echo "Rien de nouveau : $BRANCH contient déjà le contenu de $SHORT."
else
  if [ -n "$PARENT" ]; then
    MESSAGE="CrazyFox $VERSION"
    set -- -p "$PARENT"
  else
    MESSAGE="Première version publique (CrazyFox $VERSION)"
    set --
  fi
  COMMIT=$(GIT_AUTHOR_NAME=$NAME GIT_AUTHOR_EMAIL=$EMAIL GIT_COMMITTER_NAME=$NAME GIT_COMMITTER_EMAIL=$EMAIL \
    git commit-tree "$TREE" "$@" -m "$MESSAGE")
  git update-ref "refs/heads/$BRANCH" "$COMMIT"
  echo "$BRANCH -> $(git rev-parse --short "$COMMIT") « $MESSAGE » : $(git ls-tree -r --name-only "$TREE" | wc -l) fichiers (main $SHORT)."
fi
git config "branch.$BRANCH.remote" "$REMOTE"
git config "branch.$BRANCH.merge" "refs/heads/$REMOTE_BRANCH"

if [ "$MODE" != "--push" ]; then
  echo "À pousser : sh packaging/release-public.sh --push   (dépôts : $(echo $REMOTES))"
  exit 0
fi
for R in $REMOTES; do
  echo "→ $R"
  git push "$R" "$BRANCH:$REMOTE_BRANCH"
done
