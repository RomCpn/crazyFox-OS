// Hook PostToolUse (Edit, Write, MultiEdit) : contrôles rapides du fichier modifié.
// Code de sortie 2 = message renvoyé à Claude pour qu'il corrige.
import { readFileSync } from 'node:fs';
import { execFileSync } from 'node:child_process';
import { relative } from 'node:path';

const input = JSON.parse(readFileSync(0, 'utf8'));
const ti = input.tool_input || {};
const file = ti.file_path;
if (!file) process.exit(0);
const root = process.env.CLAUDE_PROJECT_DIR || input.cwd || process.cwd();
const rel = relative(root, file);
if (rel.startsWith('..') || /(^|\/)(vendor|node_modules)\//.test(rel)) process.exit(0);

const added = [ti.content, ti.new_string, ...(ti.edits || []).map(e => e.new_string)].filter(Boolean).join('\n');
const problems = [];

// Tiret simple dans tout texte produit pour CrazyFox.
if (added.includes('—')) problems.push('Tiret cadratin « — » ajouté : utiliser « - » (règle du projet).');

const run = (cmd, args, opts = {}) => {
  try { return { ok: true, out: execFileSync(cmd, args, { encoding: 'utf8', stdio: 'pipe', ...opts }) }; }
  catch (e) { return { ok: false, out: `${e.stdout || ''}${e.stderr || ''}` || e.message }; }
};

if (rel.endsWith('.go')) {
  const r = run('gofmt', ['-l', file]);
  if (r.ok && r.out.trim()) problems.push(`${rel} n'est pas formaté : lancer \`gofmt -w ${rel}\`.`);
  if (!r.ok) problems.push(`gofmt : ${r.out.trim()}`);
} else if (rel.endsWith('.json')) {
  try { JSON.parse(readFileSync(file, 'utf8')); }
  catch (e) { problems.push(`${rel} : JSON invalide (${e.message}).`); }
  if (rel.startsWith('catalog/')) problems.push(`${rel} modifié : sa signature .sig n'est plus valide. Augmenter "version" et demander à l'utilisateur s'il faut signer (voir .claude/rules/catalog.md).`);
} else if (/\.m?js$/.test(rel)) {
  const r = run('node', ['--check', file]);
  if (!r.ok) problems.push(`Erreur de syntaxe JS dans ${rel} :\n${r.out.trim()}`);
} else if (rel.endsWith('.sh') || /^debian\/.*\.(postinst|prerm|postrm|preinst)$/.test(rel)) {
  const r = run('sh', ['-n', file]);
  if (!r.ok) problems.push(`Erreur de syntaxe shell dans ${rel} :\n${r.out.trim()}`);
}

if (problems.length) {
  process.stderr.write(problems.join('\n') + '\n');
  process.exit(2);
}
