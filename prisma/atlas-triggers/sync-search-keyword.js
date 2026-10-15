// MongoDB Atlas Trigger function.
// Configure one database trigger per collection listed in README.md and point all of them here.
exports = async function syncSearchKeyword(changeEvent) {
  if (!changeEvent.fullDocument || changeEvent.operationType === 'delete') return;

  const service = context.services.get('mongodb-atlas');
  const db = service.db(changeEvent.ns.db);
  const collectionName = changeEvent.ns.coll;
  const document = changeEvent.fullDocument;

  const normalize = (...values) => values
    .flat(Infinity)
    .filter((value) => typeof value === 'string' || typeof value === 'number')
    .join(' ')
    .normalize('NFD')
    .replace(/[\u0300-\u036f]/g, '')
    .replace(/[đĐ]/g, 'd')
    .toLowerCase()
    .replace(/[^a-z0-9]+/g, ' ')
    .trim()
    .replace(/\s+/g, ' ');

  const syncAssignment = async (assignment) => {
    const [teacher, subject, schoolClass] = await Promise.all([
      db.collection('users').findOne({ _id: assignment.teacher_id }),
      db.collection('subjects').findOne({ _id: assignment.subject_id }),
      db.collection('school_classes').findOne({ _id: assignment.class_id }),
    ]);
    const keyword = normalize(
      teacher?.full_name,
      teacher?.account_name,
      subject?.code,
      subject?.name,
      subject?.vietnamese_name,
      schoolClass?.code,
      schoolClass?.name,
    );
    if (assignment.keyword !== keyword) {
      await db.collection('subject_teacher_assignments').updateOne(
        { _id: assignment._id },
        { $set: { keyword } },
      );
    }
  };

  const syncMaterial = async (material) => {
    const assignments = await db.collection('learning_material_assignments')
      .find({ material_id: material._id })
      .toArray();
    const topicIds = [material.topic_id, ...assignments.map((item) => item.topic_id)]
      .filter(Boolean);
    const topics = topicIds.length
      ? await db.collection('class_topics').find({ _id: { $in: topicIds } }).toArray()
      : [];
    const [classes, subjects] = await Promise.all([
      db.collection('school_classes').find({
        _id: { $in: topics.map((topic) => topic.class_id) },
      }).toArray(),
      db.collection('subjects').find({
        _id: { $in: topics.map((topic) => topic.subject_id) },
      }).toArray(),
    ]);
    const classesById = new Map(classes.map((item) => [String(item._id), item]));
    const subjectsById = new Map(subjects.map((item) => [String(item._id), item]));
    const keyword = normalize(
      material.original_name,
      material.mime_type,
      topics.flatMap((topic) => {
        const schoolClass = classesById.get(String(topic.class_id));
        const subject = subjectsById.get(String(topic.subject_id));
        return [
          topic.name,
          topic.description,
          schoolClass?.code,
          schoolClass?.name,
          subject?.code,
          subject?.name,
          subject?.vietnamese_name,
        ];
      }),
    );
    if (material.keyword !== keyword) {
      await db.collection('learning_materials').updateOne(
        { _id: material._id },
        { $set: { keyword } },
      );
    }
  };

  const directFields = {
    users: ['full_name', 'account_name'],
    subjects: ['code', 'name', 'vietnamese_name', 'description'],
    school_classes: ['code', 'name'],
    topics: ['name', 'description'],
    class_topics: ['name', 'description'],
    questions: ['content', 'subject_name', 'topic_name', 'explanation'],
    exams: ['title', 'subject_name', 'class_name', 'topic_name', 'description'],
  };

  if (directFields[collectionName]) {
    const keyword = normalize(directFields[collectionName].map((field) => document[field]));
    if (document.keyword !== keyword) {
      await db.collection(collectionName).updateOne(
        { _id: document._id },
        { $set: { keyword } },
      );
    }
  } else if (collectionName === 'subject_teacher_assignments') {
    await syncAssignment(document);
  } else if (collectionName === 'learning_materials') {
    await syncMaterial(document);
  }

  if (collectionName === 'users') {
    const assignments = await db.collection('subject_teacher_assignments')
      .find({ teacher_id: document._id })
      .toArray();
    await Promise.all(assignments.map(syncAssignment));
  }

  if (collectionName === 'subjects' || collectionName === 'school_classes') {
    const assignmentFilter = collectionName === 'subjects'
      ? { subject_id: document._id }
      : { class_id: document._id };
    const topicFilter = collectionName === 'subjects'
      ? { subject_id: document._id }
      : { class_id: document._id };
    const [assignments, topics] = await Promise.all([
      db.collection('subject_teacher_assignments').find(assignmentFilter).toArray(),
      db.collection('class_topics').find(topicFilter).toArray(),
    ]);
    await Promise.all(assignments.map(syncAssignment));
    if (topics.length) {
      const topicIds = topics.map((topic) => topic._id);
      const materialLinks = await db.collection('learning_material_assignments')
        .find({ topic_id: { $in: topicIds } })
        .toArray();
      const materialIds = [
        ...materialLinks.map((item) => item.material_id),
        ...(await db.collection('learning_materials')
          .find({ topic_id: { $in: topicIds } }, { projection: { _id: 1 } })
          .toArray())
          .map((item) => item._id),
      ];
      const materials = materialIds.length
        ? await db.collection('learning_materials').find({ _id: { $in: materialIds } }).toArray()
        : [];
      await Promise.all(materials.map(syncMaterial));
    }
  }

  if (collectionName === 'class_topics') {
    const links = await db.collection('learning_material_assignments')
      .find({ topic_id: document._id })
      .toArray();
    const materialIds = [
      ...links.map((item) => item.material_id),
      ...(await db.collection('learning_materials')
        .find({ topic_id: document._id }, { projection: { _id: 1 } })
        .toArray())
        .map((item) => item._id),
    ];
    const materials = materialIds.length
      ? await db.collection('learning_materials').find({ _id: { $in: materialIds } }).toArray()
      : [];
    await Promise.all(materials.map(syncMaterial));
  }
};
