// Raccourcis personnels (réglage « links ») : adresse web, partage réseau, dossier ou fichier, avec une icône
// (logo du site, image choisie, pictogramme ou initiale ; dessinée par linkIcon, applications.js). Présentés
// comme des applications (applications.js) ; ouverts par foxd avec l'application par défaut.
import { post } from '../../core/api.js';

export const openLink = (link) => post('/links/open', { id: link.id });

/**
 * Adresse saisie → adresse enregistrée : « 192.168.1.50:8096 » ou « exemple.org » deviennent des adresses
 * web ; null si rien ne convient.
 */
export function normalizeTarget(text) {
  const s = text.trim();
  if (!s) return null;
  if (s.startsWith('/')) return s;
  if (/^(https?|ftp|smb|sftp):\/\/[^/\s]/i.test(s)) return s;
  if (/^[a-z][a-z0-9+.-]*:(?!\d)/i.test(s)) return null; // autre protocole (javascript:, file:…)
  if (/^[^\s/]+\.[^\s/]+|^localhost\b|^[^\s/]+:\d+/i.test(s)) return `http://${s}`;
  return null;
}

/** Adresse web (le logo du site peut être cherché). */
export const isWeb = (target) => /^https?:\/\//i.test(target ?? '');
