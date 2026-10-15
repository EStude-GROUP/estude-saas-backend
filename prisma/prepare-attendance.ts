import { MongoClient } from 'mongodb';

const indexes = [
  { collection: 'attendance_sessions', name: 'attendance_sessions_class_id_subject_id_session_date_slot_key_key',
    key: { class_id: 1, subject_id: 1, session_date: 1, slot_key: 1 }, unique: true },
  { collection: 'attendance_sessions', name: 'attendance_sessions_class_id_subject_id_session_date_idx',
    key: { class_id: 1, subject_id: 1, session_date: 1 }, unique: false },
  { collection: 'attendance_sessions', name: 'attendance_sessions_term_id_status_idx',
    key: { term_id: 1, status: 1 }, unique: false },
  { collection: 'attendance_session_recipients', name: 'attendance_session_recipients_session_id_student_id_key',
    key: { session_id: 1, student_id: 1 }, unique: true },
  { collection: 'attendance_session_recipients', name: 'attendance_session_recipients_student_id_assigned_at_idx',
    key: { student_id: 1, assigned_at: 1 }, unique: false },
  { collection: 'attendance_records', name: 'attendance_records_session_student_present_unique',
    key: { session_id: 1, student_id: 1 }, unique: true,
    partialFilterExpression: { session_id: { $type: 'objectId' } } },
  { collection: 'attendance_audits', name: 'attendance_audits_session_id_created_at_idx',
    key: { session_id: 1, created_at: 1 }, unique: false },
  { collection: 'attendance_audits', name: 'attendance_audits_student_id_created_at_idx',
    key: { student_id: 1, created_at: 1 }, unique: false },
] as const;
const oldIndex = 'attendance_records_class_id_subject_id_student_id_session_date_key';

async function main() {
  if (!process.env.DATABASE_URL) throw new Error('DATABASE_URL is required');
  const args = process.argv.slice(2);
  const apply = args.includes('--apply');
  const expectedDatabase = args[args.indexOf('--database') + 1];
  const client = new MongoClient(process.env.DATABASE_URL);
  await client.connect();
  try {
    const db = client.db();
    const legacyCount = await db.collection('attendance_records').countDocuments({});
    if (apply && (process.env.NODE_ENV === 'production' || expectedDatabase !== db.databaseName ||
      !args.includes('--confirm-attendance-indexes') || legacyCount !== 0))
      throw new Error('Apply requires non-production, exact --database, confirmation and zero legacy AttendanceRecord');
    const existingCollections = new Set((await db.listCollections({}, { nameOnly: true }).toArray()).map((row) => row.name));
    const plan = [];
    for (const definition of indexes) {
      const collection = db.collection(definition.collection);
      const current = existingCollections.has(definition.collection) ? await collection.indexes() : [];
      const found = current.find((row) => row.name === definition.name);
      if (found && (JSON.stringify(found.key) !== JSON.stringify(definition.key) ||
        Boolean(found.unique) !== definition.unique))
        throw new Error(`Index mismatch ${definition.collection}.${definition.name}`);
      plan.push({ collection: definition.collection, name: definition.name, status: found ? 'EXISTS' : 'MISSING' });
      if (apply && !found) await collection.createIndex(definition.key, {
        name: definition.name, unique: definition.unique,
        ...('partialFilterExpression' in definition ? { partialFilterExpression: definition.partialFilterExpression } : {}),
      });
    }
    const records = db.collection('attendance_records');
    const currentRecordIndexes = existingCollections.has('attendance_records') ? await records.indexes() : [];
    const obsolete = currentRecordIndexes.find((row) => row.name === oldIndex);
    if (obsolete && (JSON.stringify(obsolete.key) !== JSON.stringify({ class_id: 1, subject_id: 1,
      student_id: 1, session_date: 1 }) || !obsolete.unique))
      throw new Error('Legacy attendance index definition differs; refusing to drop it');
    if (apply && obsolete) await records.dropIndex(oldIndex);
    process.stdout.write(JSON.stringify({ mode: apply ? 'APPLY' : 'READ_ONLY_PLAN',
      database: db.databaseName, legacyRecords: legacyCount, indexes: plan,
      oldDateUnique: obsolete ? apply ? 'DROPPED' : 'PRESENT_TO_DROP' : 'ABSENT' }, null, 2) + '\n');
  } finally { await client.close(); }
}

void main().catch((error: unknown) => {
  process.stderr.write(error instanceof Error ? error.message + '\n' : 'Attendance index preparation failed\n');
  process.exitCode = 1;
});
