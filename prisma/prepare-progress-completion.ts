import { MongoClient } from 'mongodb';

const definitions = [
  { collection: 'student_resource_progress', name: 'student_resource_progress_student_id_resource_id_key',
    key: { student_id: 1, resource_id: 1 }, unique: true },
  { collection: 'student_resource_progress', name: 'student_resource_progress_resource_id_student_id_idx',
    key: { resource_id: 1, student_id: 1 }, unique: false },
  { collection: 'student_lesson_completions', name: 'student_lesson_completions_student_id_lesson_id_requirement_revision_key',
    key: { student_id: 1, lesson_id: 1, requirement_revision: 1 }, unique: true },
  { collection: 'student_lesson_completions', name: 'student_lesson_completions_lesson_id_student_id_idx',
    key: { lesson_id: 1, student_id: 1 }, unique: false },
  { collection: 'exams', name: 'exams_lesson_id_published_idx',
    key: { lesson_id: 1, published: 1 }, unique: false },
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
    if (apply && (process.env.NODE_ENV === 'production' || !expectedDatabase ||
      expectedDatabase !== db.databaseName || !args.includes('--confirm-progress-indexes')))
      throw new Error('Apply requires non-production, --database <actual name>, and --confirm-progress-indexes');
    const plan = [];
    for (const definition of definitions) {
      const collection = db.collection(definition.collection);
      const exists = (await db.listCollections({ name: definition.collection }).toArray()).length > 0;
      const indexes = exists ? await collection.indexes() : [];
      const match = indexes.find((index) => index.name === definition.name);
      if (match && (JSON.stringify(match.key) !== JSON.stringify(definition.key) ||
        Boolean(match.unique) !== definition.unique))
        throw new Error(`Index definition mismatch: ${definition.collection}.${definition.name}`);
      if (!match && definition.unique && exists) {
        const duplicate = await collection.aggregate([
          { $group: { _id: Object.fromEntries(Object.keys(definition.key).map((key) => [key, `$${key}`])), count: { $sum: 1 } } },
          { $match: { count: { $gt: 1 } } }, { $limit: 1 },
        ]).toArray();
        if (duplicate.length) throw new Error(`Duplicate data prevents unique index: ${definition.collection}.${definition.name}`);
      }
      plan.push({ collection: definition.collection, name: definition.name, status: match ? 'EXISTS' : 'MISSING' });
      if (apply && !match) await collection.createIndex(definition.key, { name: definition.name, unique: definition.unique });
    }
    process.stdout.write(JSON.stringify({ database: db.databaseName, mode: apply ? 'APPLY' : 'READ_ONLY_PLAN', indexes: plan }, null, 2) + '\n');
  } finally {
    await client.close();
  }
}

void main().catch((error: unknown) => {
  process.stderr.write(error instanceof Error ? error.message + '\n' : 'Progress index preparation failed\n');
  process.exitCode = 1;
});
