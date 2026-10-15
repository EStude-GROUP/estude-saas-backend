import { MongoClient } from 'mongodb';

const definitions = [
  { collection: 'lms_assignments', name: 'lms_assignments_due_at_status_idx',
    key: { due_at: 1, status: 1 } },
  { collection: 'exams', name: 'exams_published_settings_starts_at_idx',
    key: { published: 1, 'settings.startsAt': 1 } },
  { collection: 'exams', name: 'exams_published_settings_ends_at_idx',
    key: { published: 1, 'settings.endsAt': 1 } },
] as const;

async function main() {
  if (!process.env.DATABASE_URL) throw new Error('DATABASE_URL is required');
  const args = process.argv.slice(2);
  const apply = args.includes('--apply');
  const expectedDatabase = args[args.indexOf('--database') + 1];
  const client = new MongoClient(process.env.DATABASE_URL);
  await client.connect();
  try {
    const db = client.db();
    if (apply && (process.env.NODE_ENV === 'production' || expectedDatabase !== db.databaseName ||
      !args.includes('--confirm-calendar-indexes')))
      throw new Error('Apply requires non-production, exact --database and confirmation');
    const collections = new Set((await db.listCollections({}, { nameOnly: true }).toArray()).map((row) => row.name));
    const plan = [];
    for (const definition of definitions) {
      const collection = db.collection(definition.collection);
      const indexes = collections.has(definition.collection) ? await collection.indexes() : [];
      const existing = indexes.find((row) => row.name === definition.name);
      if (existing && JSON.stringify(existing.key) !== JSON.stringify(definition.key))
        throw new Error(`Index definition mismatch: ${definition.name}`);
      plan.push({ collection: definition.collection, name: definition.name,
        status: existing ? 'EXISTS' : 'MISSING' });
      if (apply && !existing) await collection.createIndex(definition.key, { name: definition.name });
    }
    process.stdout.write(JSON.stringify({ mode: apply ? 'APPLIED' : 'READ_ONLY_PLAN',
      database: db.databaseName, indexes: plan }, null, 2) + '\n');
  } finally { await client.close(); }
}

void main().catch((error: unknown) => {
  process.stderr.write(error instanceof Error ? error.message + '\n' : 'Calendar index preparation failed\n');
  process.exitCode = 1;
});
