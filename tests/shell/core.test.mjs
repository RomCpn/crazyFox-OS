// Tests unitaires du cœur du shell : node --test tests/shell
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { readFile } from 'node:fs/promises';

// Environnement navigateur minimal pour i18n.js
globalThis.location = { protocol: 'file:' };
globalThis.document = { documentElement: { lang: '', dir: '' } };
globalThis.fetch = async (url) => {
  const body = await readFile(new URL(`../../shell/${url}`, import.meta.url), 'utf8').catch(() => null);
  return { ok: body !== null, json: async () => JSON.parse(body) };
};

const { html, raw, esc } = await import('../../shell/core/dom.js');
const store = await import('../../shell/core/store.js');
const i18n = await import('../../shell/core/i18n.js');

test('html échappe les valeurs, sauf raw()', () => {
  const name = '<img src=x onerror=alert(1)>';
  assert.equal(String(html`<p>${name}</p>`), '<p>&lt;img src=x onerror=alert(1)&gt;</p>');
  assert.equal(String(html`<p>${raw('<b>ok</b>')}</p>`), '<p><b>ok</b></p>');
  assert.equal(String(html`${['a', html`<i>b</i>`]}${null}${false}`), 'a<i>b</i>');
  assert.equal(esc(`"'&`), '&quot;&#39;&amp;');
});

test('store.watch appelle immédiatement puis à chaque changement', () => {
  const seen = [];
  store.set('t.k', 1);
  const off = store.watch('t.k', (v) => seen.push(v));
  store.set('t.k', 2);
  off();
  store.set('t.k', 3);
  assert.deepEqual(seen, [1, 2]);
});

test('i18n : traduction, pluriels, interpolation, repli', async () => {
  await i18n.setLanguage('fr');
  assert.equal(document.documentElement.lang, 'fr');
  assert.equal(i18n.t('settings.title'), 'Réglages');
  assert.equal(i18n.t('about.cores', { count: 1 }), '1 cœur');
  assert.equal(i18n.t('about.cores', { count: 4 }), '4 cœurs');
  assert.equal(i18n.t('about.version', { version: '1.0' }), 'Version 1.0');
  assert.equal(i18n.t('cle.inexistante'), 'cle.inexistante');

  await i18n.setLanguage('en');
  assert.equal(i18n.t('about.cores', { count: 1 }), '1 core');

  await i18n.setLanguage('xx'); // langue absente → anglais
  assert.equal(i18n.currentLanguage(), 'en');
});

test('i18n : durées', async () => {
  await i18n.setLanguage('fr');
  assert.equal(i18n.formatDuration(200), '3 h 20');
  assert.equal(i18n.formatDuration(45), '45 min');
});

test('markdown : échappement, listes, citations, liens sûrs', async () => {
  const { markdown } = await import('../../shell/core/markdown.js');
  const html = markdown('**Gras** et *ital* <script>x</script>\n\n- un [1]\n- deux\n\n[lien](javascript:alert(1)) [ok](https://a.fr)', (n) => `<sup>${n}</sup>`);
  assert.match(html, /<strong>Gras<\/strong> et <em>ital<\/em> &lt;script&gt;/);
  assert.match(html, /<ul><li>un <sup>1<\/sup><\/li><li>deux<\/li><\/ul>/);
  assert.doesNotMatch(html, /href="javascript/);
  assert.match(html, /<a href="https:\/\/a.fr" target="_blank" rel="noopener">ok<\/a>/);
  assert.equal(markdown('```\n<b>\n```'), '<pre><code>&lt;b&gt;</code></pre>');
  // Appel [n] dans une adresse : le lien reste intact (pas de lien dans le lien).
  const link = markdown('[source](https://a.fr/page[2]) et [2]', (n) => `<a href="#s${n}">${n}</a>`);
  assert.match(link, /<a href="https:\/\/a.fr\/page\[2\]" target="_blank" rel="noopener">source<\/a> et <a href="#s2">2<\/a>/);
});

test('VPN : fichiers cités par un .ovpn', async () => {
  const { citedFiles } = await import('../../shell/apps/settings/sections/vpn.js');
  const ovpn = 'client\r\n# ca ancien.crt\r\nca ca.crt\r\ncert "mon client.crt"\r\nkey C:\\vpn\\client.key\r\n<tls-auth>\r\nkey pas-un-fichier\r\n</tls-auth>\r\ntls-crypt [inline]\r\n';
  assert.deepEqual(citedFiles(ovpn), ['ca.crt', 'mon client.crt', 'client.key']);
});

test('Raccourcis : adresse saisie normalisée', async () => {
  const { normalizeTarget } = await import('../../shell/apps/shared/links.js');
  assert.equal(normalizeTarget(' 192.168.1.50:8096 '), 'http://192.168.1.50:8096');
  assert.equal(normalizeTarget('http://192.168.1.50:8096/web/index.html#!/home.html'), 'http://192.168.1.50:8096/web/index.html#!/home.html');
  assert.equal(normalizeTarget('fr.wikipedia.org'), 'http://fr.wikipedia.org');
  assert.equal(normalizeTarget('localhost:8080'), 'http://localhost:8080');
  assert.equal(normalizeTarget('smb://salon/films'), 'smb://salon/films');
  assert.equal(normalizeTarget('/home/renard/Vidéos'), '/home/renard/Vidéos');
  for (const bad of ['', 'javascript:alert(1)', 'file:///etc/passwd', 'Documents', 'http://']) assert.equal(normalizeTarget(bad), null, bad);
});
