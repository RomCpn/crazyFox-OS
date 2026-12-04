#!/bin/sh
# Prépare la version publique (open source) du dépôt : le contenu du commit courant posé en UN commit
# sur la branche locale `public`, signé RomCpn avec l'adresse noreply de GitHub. Cette branche est
# destinée au dépôt public (remote `public`, GitHub) : il ne reçoit jamais l'historique de main, qui
# contient des adresses et des noms de machines personnels.
#
# Le parent du commit est `public/main`, relu sur le dépôt à chaque appel (aucun parent tant que le
# dépôt public est vide : premier commit). Une version posée mais pas encore poussée n'est jamais
# écrasée : le script refuse.
#
# Le script ne touche ni à la copie de travail ni à la branche courante (index temporaire,
# `commit-tree`), et ne pousse rien. Il active aussi packaging/git-hooks (pre-push : vers un dépôt
# public, seule la branche `public` part, et seulement avec l'identité publique).
#
# Usage : sh packaging/release-public.sh [--dry-run]
#   --dry-run : vérifie l'arbre (fichiers retirés, informations personnelles) sans rien créer.
# Ensuite : git push public public:main   (et vers Codeberg : git push public-codeberg public:main)
set -eu

BRANCH=public
REMOTE=public
REMOTE_BRANCH=main
NAME=RomCpn
EMAIL=58253933+RomCpn@users.noreply.github.com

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

if [ "${1:-}" = "--dry-run" ]; then
  echo "Arbre de $SHORT vérifié : $(git ls-tree -r --name-only "$TREE" | wc -l) fichiers, rien de personnel."
  [ -z "$EXCLUDE" ] || echo "Retirés : $EXCLUDE"
  exit 0
fi

# Le dernier état publié, lu sur le dépôt public (et non sur ce poste).
if ! git remote get-url "$REMOTE" >/dev/null 2>&1; then
  echo "Refus : pas de remote \`$REMOTE\`. L'ajouter : git remote add $REMOTE git@github.com:RomCpn/<dépôt>.git" >&2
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
  echo "Refus : $BRANCH ($(git rev-parse --short "$LOCAL")) contient une version absente de $REMOTE/$REMOTE_BRANCH." >&2
  echo "La pousser (git push $REMOTE $BRANCH:$REMOTE_BRANCH) ou, si elle est abandonnée : git branch -D $BRANCH" >&2
  exit 1
fi

track() {
  git config "branch.$BRANCH.remote" "$REMOTE"
  git config "branch.$BRANCH.merge" "refs/heads/$REMOTE_BRANCH"
}

if [ -n "$PARENT" ] && [ "$(git rev-parse "$PARENT^{tree}")" = "$TREE" ]; then
  git update-ref "refs/heads/$BRANCH" "$PARENT"
  track
  echo "Rien à publier : $REMOTE/$REMOTE_BRANCH contient déjà le contenu de $SHORT."
  exit 0
fi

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
track

echo "$BRANCH -> $(git rev-parse --short "$COMMIT") « $MESSAGE » : $(git ls-tree -r --name-only "$TREE" | wc -l) fichiers (main $SHORT)."
echo "À pousser : git push $REMOTE $BRANCH:$REMOTE_BRANCH"
