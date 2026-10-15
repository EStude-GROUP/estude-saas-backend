import { MongoClient, BSON, ObjectId, Document } from 'mongodb';
import { readFile, writeFile } from 'node:fs/promises';
import { resolve } from 'node:path';
import { isDeepStrictEqual } from 'node:util';
import {
  legacyLessonId,
  legacyResourceId,
  resourceType,
} from '../src/modules/academic-data/domain/content-visibility';

type Change = { collection: string; id: ObjectId; before: Document | null; after: Document };
type Backup = { version: 1; database: string; createdAt: Date; changes: Change[] };
interface RawTopic extends Document {
  _id: ObjectId;
  class_id: ObjectId;
  subject_id: ObjectId;
  teacher_id: ObjectId;
  sort_order?: number;
  status?: string | null;
  published_at?: Date | null;
  content_revision?: number;
  created_at?: Date;
}
interface RawMaterial extends Document {
  _id: ObjectId;
  topic_id?: ObjectId | null;
  teacher_id?: ObjectId | null;
  original_name: string;
  mime_type: string;
  created_at?: Date;
}
interface RawAssignment extends Document {
  _id: ObjectId;
  topic_id: ObjectId;
  material_id: ObjectId;
}
interface RawLesson extends Document {
  _id: ObjectId;
  topic_id: ObjectId;
}
interface RawResource extends Document {
  _id: ObjectId;
  lesson_id: ObjectId;
  material_id?: ObjectId | null;
}
const args = process.argv.slice(2);
const option = (name: string) => args[args.indexOf(name) + 1];

async function main() {
  const uri = process.env.DATABASE_URL;
  if (!uri) throw new Error('DATABASE_URL is required');
  const client = new MongoClient(uri);
  await client.connect();
  try {
    const db = client.db();
    const mutate = args.includes('--apply') || args.includes('--rollback');
    if (
      mutate &&
      (process.env.NODE_ENV === 'production' ||
        !args.includes('--database') ||
        option('--database') !== db.databaseName ||
        !args.includes('--backup'))
    )
      throw new Error(
        'Mutation requires non-production NODE_ENV, --database matching the target, and --backup path',
      );
    if (args.includes('--apply') && args.includes('--rollback'))
      throw new Error('Choose apply or rollback');
    const backupPath = args.includes('--backup') ? resolve(option('--backup')) : '';
    if (args.includes('--rollback')) {
      const backup = BSON.EJSON.parse(await readFile(backupPath, 'utf8')) as Backup;
      if (backup.version !== 1 || backup.database !== db.databaseName)
        throw new Error('Backup target mismatch');
      // Refuse to erase teacher/student changes made after migration.
      for (const c of backup.changes) {
        const current = await db.collection(c.collection).findOne({ _id: c.id });
        if (!isDeepStrictEqual(current, c.after))
          throw new Error(
            `Post-migration edits detected: ${c.collection}/${c.id.toHexString()}. Restore manually from backup.`,
          );
      }
      const session = client.startSession();
      try {
        await session.withTransaction(async () => {
          for (const c of [...backup.changes].reverse()) {
            const current = await db.collection(c.collection).findOne({ _id: c.id }, { session });
            if (!isDeepStrictEqual(current, c.after))
              throw new Error('Concurrent edit detected during rollback');
            if (c.before)
              await db.collection(c.collection).replaceOne({ _id: c.id }, c.before, { session });
            else await db.collection(c.collection).deleteOne({ _id: c.id }, { session });
          }
        });
      } finally {
        await session.endSession();
      }
      console.log(
        JSON.stringify({
          mode: 'rollback',
          database: db.databaseName,
          restored: backup.changes.length,
        }),
      );
      return;
    }

    const [topics, materials, assignments, lessons, resources] = await Promise.all([
      db.collection<RawTopic>('class_topics').find({}).toArray(),
      db.collection<RawMaterial>('learning_materials').find({}).toArray(),
      db.collection<RawAssignment>('learning_material_assignments').find({}).toArray(),
      db.collection<RawLesson>('lessons').find({}).toArray(),
      db.collection<RawResource>('lesson_resources').find({}).toArray(),
    ]);
    const changes: Change[] = [];
    const now = new Date();
    const contextOrders = new Map<string, number>();
    const contexts = new Map<string, RawTopic[]>();
    for (const topic of topics.filter((t) => !t.deleted_at)) {
      const key = `${topic.class_id.toHexString()}/${topic.subject_id.toHexString()}`;
      contexts.set(key, [...(contexts.get(key) ?? []), topic]);
    }
    for (const siblings of contexts.values())
      siblings
        .sort(
          (a, b) =>
            (a.sort_order ?? 0) - (b.sort_order ?? 0) ||
            (a.created_at?.getTime() ?? 0) - (b.created_at?.getTime() ?? 0) ||
            a._id.toHexString().localeCompare(b._id.toHexString()),
        )
        .forEach((t, order) => contextOrders.set(t._id.toHexString(), order));
    for (const topic of topics) {
      const tid = topic._id.toString();
      const order = contextOrders.get(tid) ?? topic.sort_order ?? 0;
      if (!topic.status || topic.sort_order !== order)
        changes.push({
          collection: 'class_topics',
          id: topic._id,
          before: topic,
          after: {
            ...topic,
            status: topic.status ?? 'PUBLISHED',
            published_at: topic.published_at ?? (!topic.status ? (topic.created_at ?? now) : null),
            sort_order: order,
            content_revision: topic.content_revision ?? 0,
            updated_at: now,
          },
        });
      const linkedIds = new Set(
        assignments
          .filter((a) => a.topic_id.toString() === tid)
          .map((a) => a.material_id.toString()),
      );
      const linked = materials.filter(
        (m) => m.topic_id?.toString() === tid || linkedIds.has(m._id.toString()),
      );
      const topicLessonIds = new Set(
        lessons.filter((l) => l.topic_id.toString() === tid).map((l) => l._id.toString()),
      );
      const represented = new Set(
        resources
          .filter((r) => topicLessonIds.has(r.lesson_id.toString()))
          .map((r) => r.material_id?.toString()),
      );
      const remaining = linked.filter((m) => !represented.has(m._id.toString()));
      if (!remaining.length) continue;
      const lid = new ObjectId(legacyLessonId(tid));
      const existing = lessons.find((l) => l._id.equals(lid));
      if (!existing)
        changes.push({
          collection: 'lessons',
          id: lid,
          before: null,
          after: {
            _id: lid,
            topic_id: topic._id,
            title: 'Nội dung',
            description: '',
            content: '',
            sort_order: lessons.filter((l) => l.topic_id.toString() === tid).length,
            status: 'PUBLISHED',
            published_at: topic.created_at ?? now,
            available_from: null,
            available_until: null,
            created_by: topic.teacher_id,
            revision: 0,
            created_at: topic.created_at ?? now,
            updated_at: now,
            deleted_at: null,
          },
        });
      for (const [order, m] of remaining.entries()) {
        const rid = new ObjectId(legacyResourceId(tid, m._id.toString()));
        if (resources.some((r) => r._id.equals(rid))) continue;
        changes.push({
          collection: 'lesson_resources',
          id: rid,
          before: null,
          after: {
            _id: rid,
            lesson_id: lid,
            material_id: m._id,
            title: m.original_name,
            type: resourceType(m.mime_type),
            link_url: null,
            sort_order:
              (existing ? resources.filter((r) => r.lesson_id.equals(lid)).length : 0) + order,
            status: 'PUBLISHED',
            published_at: m.created_at ?? now,
            available_from: null,
            available_until: null,
            created_by: m.teacher_id ?? topic.teacher_id,
            created_at: m.created_at ?? now,
            updated_at: now,
            deleted_at: null,
          },
        });
      }
    }
    const orphanLinks = assignments.filter(
      (a) =>
        !topics.some((t) => t._id.equals(a.topic_id)) ||
        !materials.some((m) => m._id.equals(a.material_id)),
    ).length;
    const orphanMaterials = materials.filter(
      (m) => m.topic_id && !topics.some((t) => t._id.equals(m.topic_id)),
    ).length;
    console.log(
      JSON.stringify({
        mode: args.includes('--apply') ? 'apply' : 'audit',
        database: db.databaseName,
        topics: topics.length,
        materials: materials.length,
        legacyAssignments: assignments.length,
        existingLessons: lessons.length,
        existingResources: resources.length,
        changes: changes.length,
        orphanLinks,
        orphanMaterials,
      }),
    );
    if (!args.includes('--apply')) return;
    if (orphanLinks || orphanMaterials)
      throw new Error('Resolve orphan legacy references before migration');
    if (!changes.length) {
      console.log(JSON.stringify({ applied: 0, alreadyMigrated: true }));
      return;
    }
    const backup: Backup = { version: 1, database: db.databaseName, createdAt: now, changes };
    // Exclusive creation: never overwrite a previous recovery point.
    await writeFile(backupPath, BSON.EJSON.stringify(backup, { relaxed: false }), { flag: 'wx' });
    await db.collection('lessons').createIndex({ topic_id: 1, sort_order: 1 });
    await db.collection('lesson_resources').createIndex({ lesson_id: 1, sort_order: 1 });
    await db.collection('lesson_resources').createIndex({ material_id: 1 });
    const session = client.startSession();
    try {
      await session.withTransaction(async () => {
        for (const c of changes) {
          const current = await db.collection(c.collection).findOne({ _id: c.id }, { session });
          if (!isDeepStrictEqual(current, c.before))
            throw new Error('Data changed since audit; retry with a new backup');
          if (c.before)
            await db.collection(c.collection).replaceOne({ _id: c.id }, c.after, { session });
          else await db.collection(c.collection).insertOne(c.after, { session });
        }
      });
    } finally {
      await session.endSession();
    }
    console.log(
      JSON.stringify({ applied: changes.length, backup: backupPath, originalsPreserved: true }),
    );
  } finally {
    await client.close();
  }
}

main().catch((error: Error) => {
  console.error(error.message.replace(/mongodb(?:\+srv)?:\/\/[^\s]+/g, '[redacted]'));
  process.exitCode = 1;
});
