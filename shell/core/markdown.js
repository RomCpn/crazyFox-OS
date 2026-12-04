// Markdown minimal et sûr pour les réponses de l'assistant : tout est échappé AVANT la mise en forme.
// Pris en charge : titres, gras, italique, code, blocs de code, listes, liens http(s), citations [n].
import { esc } from './dom.js';

function inline(s, cite) {
  const codes = [];
  s = s.replace(/`([^`\n]+)`/g, (_, c) => `\u0000${codes.push(c) - 1}\u0000`);
  // Liens mis de côté pendant le remplacement des appels [n] : un « [2] » dans une adresse ne doit pas
  // devenir un lien dans le lien.
  const links = [];
  s = s.replace(/\[([^\]\n]+)\]\((https?:\/\/[^\s)]+)\)/g, (_, text, url) => `\u0001${links.push([text, url]) - 1}\u0001`);
  s = s.replace(/\*\*([^*\n]+)\*\*/g, '<strong>$1</strong>')
    .replace(/(^|[\s(])\*([^*\n]+)\*(?=[\s).,;:!?]|$)/g, '$1<em>$2</em>')
    .replace(/\[(\d{1,2})\]/g, (m, n) => (cite ? cite(Number(n)) ?? m : m));
  s = s.replace(/\u0001(\d+)\u0001/g, (_, i) => `<a href="${links[i][1]}" target="_blank" rel="noopener">${links[i][0]}</a>`);
  return s.replace(/\u0000(\d+)\u0000/g, (_, i) => `<code>${codes[i]}</code>`);
}

/**
 * Convertit le texte en HTML. cite(n) renvoie le HTML d'un appel de source (ou undefined).
 * L'entrée est échappée d'abord : aucune balise venant du modèle ne passe.
 */
export function markdown(text, cite) {
  const lines = esc(text ?? '').split('\n');
  const out = [];
  let list = null; // 'ul' | 'ol'
  let para = [];
  let code = null;
  const flushPara = () => { if (para.length) { out.push(`<p>${inline(para.join(' '), cite)}</p>`); para = []; } };
  const closeList = () => { if (list) { out.push(`</${list}>`); list = null; } };
  for (const raw of lines) {
    const line = raw.trimEnd();
    if (code !== null) {
      if (/^```/.test(line)) { out.push(`<pre><code>${code.join('\n')}</code></pre>`); code = null; } else code.push(raw);
      continue;
    }
    if (/^```/.test(line)) { flushPara(); closeList(); code = []; continue; }
    const h = line.match(/^(#{1,4})\s+(.*)$/);
    const ul = line.match(/^\s*[-*•]\s+(.*)$/);
    const ol = line.match(/^\s*\d+[.)]\s+(.*)$/);
    if (h) { flushPara(); closeList(); out.push(`<h4>${inline(h[2], cite)}</h4>`); continue; }
    if (ul || ol) {
      flushPara();
      const kind = ul ? 'ul' : 'ol';
      if (list !== kind) { closeList(); out.push(`<${kind}>`); list = kind; }
      out.push(`<li>${inline((ul ?? ol)[1], cite)}</li>`);
      continue;
    }
    if (!line.trim()) { flushPara(); closeList(); continue; }
    closeList();
    para.push(line.trim());
  }
  if (code !== null) out.push(`<pre><code>${code.join('\n')}</code></pre>`);
  flushPara();
  closeList();
  return out.join('');
}
