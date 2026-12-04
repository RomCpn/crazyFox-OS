// Hook Stop : avant que Claude rende la main, `make test` si du code testé a changé.
// En cas d'échec, Claude est renvoyé au travail une fois (stop_hook_active évite la boucle),
// puis l'utilisateur est prévenu. Un même état du dépôt n'est testé qu'une fois.
import { readFileSync, writeFileSync, existsSync } from 'node:fs';
import { execFileSync, spawnSync } from 'node:child_process';
import { createHash } from 'node:crypto';
import { tmpdir } from 'node:os';
import { join } from 'node:path';

const input = JSON.parse(readFileSync(0, 'utf8'));
const root = process.env.CLAUDE_PROJECT_DIR || input.cwd || process.cwd();
const git = (...a) => execFileSync('git', ['-C', root, ...a], { encoding: 'utf8', maxBuffer: 64 << 20 });
const say = msg => { process.stdout.write(JSON.stringify({ systemMessage: msg })); process.exit(0); };

const TESTED = /^(foxd|shell|tools|tests|catalog)\//;
const changed = git('-c', 'core.quotePath=false', 'status', '--porcelain', '-uall').split('\n').filter(Boolean)
  .map(l => l.slice(3).replace(/^.* -> /, '')).filter(p => TESTED.test(p));
if (!changed.length) process.exit(0);

// Empreinte de l'état testé : diff + contenu des fichiers non suivis.
const h = createHash('sha256').update(git('diff', 'HEAD', '--', 'foxd', 'shell', 'tools', 'tests', 'catalog'));
for (const p of changed) { const f = join(root, p); if (existsSync(f)) h.update(p).update(readFileSync(f)); }
const stamp = join(tmpdir(), `crazyfox-claude-tests-${createHash('sha256').update(root).digest('hex').slice(0, 8)}`);
const digest = h.digest('hex');
if (existsSync(stamp) && readFileSync(stamp, 'utf8') === digest) process.exit(0);

const notes = [];
if (changed.some(p => /^catalog\/[^/]+\.json$/.test(p))) {
  const files = changed.filter(p => /^catalog\/[^/]+\.json$/.test(p)).map(p => join('..', p));
  const v = spawnSync('go', ['run', './cmd/sign-catalog', '-verify', ...files], { cwd: join(root, 'foxd'), encoding: 'utf8' });
  if (v.status !== 0) notes.push('Catalogue modifié non signé : foxd le refusera tant qu\'il n\'est pas signé (sign-catalog, clé dans keys/).');
}

const t = spawnSync('make', ['-C', root, 'test'], { encoding: 'utf8', timeout: 280_000, maxBuffer: 64 << 20 });
if (t.status === 0) {
  writeFileSync(stamp, digest);
  if (notes.length) say(notes.join('\n'));
  process.exit(0);
}
const lines = `${t.stdout || ''}${t.stderr || ''}`.trim().split('\n');
const failed = lines.filter(l => /not ok|--- FAIL|^FAIL|\.go:\d+:|rreur|manquant|AssertionError/.test(l)).slice(0, 25);
const tail = [...failed, '…', ...lines.slice(-8)].join('\n');
if (input.stop_hook_active) say(`make test échoue toujours :\n${tail}\n${notes.join('\n')}`);
process.stderr.write(`make test échoue, corriger avant de terminer :\n${tail}\n`);
process.exit(2);
