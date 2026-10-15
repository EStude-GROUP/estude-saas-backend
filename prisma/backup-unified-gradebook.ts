import { createHash } from 'node:crypto';
import { existsSync, createReadStream, renameSync, statSync } from 'node:fs';
import { resolve, dirname, relative } from 'node:path';
import { spawnSync } from 'node:child_process';

// Full logical backup before the Unified Gradebook database migration.
// Reads MongoDB and writes only one local archive inside D:/Estude/backups.
async function main() {
  const backupRoot = resolve(process.cwd(), '..', 'backups');
  const archive = resolve(process.argv[2] ?? '');
  if (dirname(archive) !== backupRoot || !archive.endsWith('.archive.gz')) {
    throw new Error('BACKUP_PATH_MUST_BE_IN_WORKSPACE_BACKUPS');
  }
  const temporary = `${archive}.partial`;
  if (existsSync(archive) || existsSync(temporary)) throw new Error('BACKUP_TARGET_ALREADY_EXISTS');
  const uri = process.env.DATABASE_URL;
  if (!uri || new URL(uri).pathname !== '/estude') throw new Error('UNEXPECTED_DATABASE');
  const executable = process.platform === 'win32'
    ? 'C:/Program Files/MongoDB/Tools/100/bin/mongodump.exe'
    : 'mongodump';
  const result = spawnSync(executable, [
    '--uri', uri, '--db', 'estude', `--archive=${temporary}`, '--gzip', '--quiet',
  ], { stdio: 'ignore', timeout: 300_000 });
  if (result.error || result.status !== 0) throw new Error('MONGODUMP_FAILED_PARTIAL_FILE_MAY_REMAIN');
  const hash = createHash('sha256');
  for await (const chunk of createReadStream(temporary)) hash.update(chunk as Buffer);
  const sizeBytes = statSync(temporary).size;
  if (sizeBytes === 0) throw new Error('EMPTY_BACKUP_ARCHIVE');
  renameSync(temporary, archive);
  process.stdout.write(`${JSON.stringify({
    database: 'estude',
    archive: relative(resolve(process.cwd(), '..'), archive).replaceAll('\\', '/'),
    sizeBytes,
    sha256: hash.digest('hex'),
    completedAt: new Date().toISOString(),
  }, null, 2)}\n`);
}

void main().catch((error: unknown) => {
  process.stderr.write(`${error instanceof Error ? error.message : 'BACKUP_FAILED'}\n`);
  process.exitCode = 1;
});
