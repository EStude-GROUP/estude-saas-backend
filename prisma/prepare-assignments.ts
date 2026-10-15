import { MongoClient, BSON } from 'mongodb';
import { writeFile } from 'node:fs/promises';

const definitions = [
  [
    'lms_assignments',
    { lesson_id: 1, created_at: 1 },
    'lms_assignments_lesson_id_created_at_idx',
    false,
  ],
  ['lms_assignments', { term_id: 1, status: 1 }, 'lms_assignments_term_id_status_idx', false],
  [
    'assignment_recipients',
    { assignment_id: 1, student_id: 1 },
    'assignment_recipients_assignment_id_student_id_key',
    true,
  ],
  [
    'assignment_recipients',
    { student_id: 1, assigned_at: 1 },
    'assignment_recipients_student_id_assigned_at_idx',
    false,
  ],
  [
    'assignment_submissions',
    { assignment_id: 1, student_id: 1, attempt_number: 1 },
    'assignment_submissions_assignment_id_student_id_attempt_number_key',
    true,
  ],
  [
    'assignment_submissions',
    { assignment_id: 1, student_id: 1, idempotency_key: 1 },
    'assignment_submissions_assignment_id_student_id_idempotency_key_key',
    true,
  ],
  [
    'assignment_submissions',
    { assignment_id: 1, submitted_at: 1 },
    'assignment_submissions_assignment_id_submitted_at_idx',
    false,
  ],
  [
    'assignment_submissions',
    { student_id: 1, submitted_at: 1 },
    'assignment_submissions_student_id_submitted_at_idx',
    false,
  ],
  ['submission_files', { upload_key: 1 }, 'submission_files_upload_key_key', true],
  [
    'submission_files',
    { assignment_id: 1, student_id: 1 },
    'submission_files_assignment_id_student_id_idx',
    false,
  ],
  ['submission_files', { submission_id: 1 }, 'submission_files_submission_id_idx', false],
  [
    'grade_record_audits',
    { assignment_id: 1, student_id: 1, created_at: 1 },
    'grade_record_audits_assignment_id_student_id_created_at_idx',
    false,
  ],
  [
    'grade_record_audits',
    { submission_id: 1, created_at: 1 },
    'grade_record_audits_submission_id_created_at_idx',
    false,
  ],
] as const;

async function main() {
  const args = process.argv.slice(2);
  const option = (name: string) => {
    const i = args.indexOf(name);
    return i >= 0 ? args[i + 1] : undefined;
  };
  const apply = args.includes('--apply');
  if (!process.env.DATABASE_URL) throw new Error('DATABASE_URL is required');
  const client = new MongoClient(process.env.DATABASE_URL);
  await client.connect();
  try {
    const db = client.db();
    if (
      apply &&
      (process.env.NODE_ENV === 'production' ||
        option('--database') !== db.databaseName ||
        !option('--backup'))
    )
      throw new Error(
        'Apply requires a non-production environment, matching --database and exclusive --backup',
      );
    const existingCollections = new Set(
      (await db.listCollections({}, { nameOnly: true }).toArray()).map((row) => row.name),
    );
    const inventory = await Promise.all(
      [...new Set(definitions.map(([collection]) => collection))].map(async (name) => ({
        name,
        count: existingCollections.has(name) ? await db.collection(name).countDocuments() : 0,
        indexes: existingCollections.has(name)
          ? await db.collection(name).listIndexes().toArray()
          : [],
      })),
    );
    const planned = definitions.filter(
      ([collection, , name]) =>
        !inventory
          .find((row) => row.name === collection)
          ?.indexes.some((index: { name?: string }) => index.name === name),
    );
    for (const [collection, key, , unique] of planned) {
      if (!unique || !existingCollections.has(collection)) continue;
      const fields = Object.keys(key);
      const duplicates = await db
        .collection(collection)
        .aggregate([
          {
            $group: {
              _id: Object.fromEntries(fields.map((field) => [field, `$${field}`])),
              count: { $sum: 1 },
            },
          },
          { $match: { count: { $gt: 1 } } },
          { $limit: 1 },
        ])
        .toArray();
      if (duplicates.length)
        throw new Error(
          `Duplicate assignment data in ${collection}; audit required before unique indexes`,
        );
    }
    const counts = Object.fromEntries(inventory.map((row) => [row.name, row.count]));
    console.log(
      JSON.stringify({
        database: db.databaseName,
        mode: apply ? 'apply' : 'audit',
        counts,
        plannedIndexes: planned.length,
      }),
    );
    if (!apply || !planned.length) {
      console.log(JSON.stringify({ applied: 0, alreadyPrepared: planned.length === 0 }));
      return;
    }
    await writeFile(
      option('--backup')!,
      BSON.EJSON.stringify(
        { version: 1, database: db.databaseName, at: new Date(), inventory, planned },
        null,
        2,
      ),
      { flag: 'wx' },
    );
    for (const [collection, key, name, unique] of planned)
      await db.collection(collection).createIndex(key, { name, unique });
    console.log(
      JSON.stringify({ applied: planned.length, documentChanges: 0, backup: option('--backup') }),
    );
  } finally {
    await client.close();
  }
}
main().catch((error: unknown) => {
  console.error(error instanceof Error ? error.message : 'Assignment index preparation failed');
  process.exitCode = 1;
});
