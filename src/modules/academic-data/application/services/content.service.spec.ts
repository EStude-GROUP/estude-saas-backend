import { ConflictException, NotFoundException } from '@nestjs/common';
import { PrismaService } from '../../../../database/prisma.service';
import { S3StorageService } from '../../infrastructure/s3-storage.service';
import { ContentService } from './content.service';
import { isContentVisible, legacyLessonId } from '../../domain/content-visibility';

const tid = '111111111111111111111111';
const lid = '222222222222222222222222';
const rid = '333333333333333333333333';
function invocation(mock: jest.Mock) {
  const calls = mock.mock.calls as unknown as Array<
    [{ data: Record<string, unknown>; where: Record<string, unknown> }]
  >;
  return calls[0][0];
}
function setup() {
  const material = {
    id: '444444444444444444444444',
    topicId: null,
    teacherId: 'teacher-a',
    originalName: 'lesson.pdf',
    s3Key: 'private-key',
    mimeType: 'application/pdf',
    size: 10,
    status: 'READY',
    purpose: 'COURSE_MATERIAL',
    createdAt: new Date(),
    updatedAt: new Date(),
    deletedAt: null,
  };
  const resource = {
    id: rid,
    lessonId: lid,
    title: 'PDF',
    type: 'PDF',
    materialId: material.id,
    material,
    status: 'PUBLISHED',
    publishedAt: new Date(),
    sortOrder: 0,
    createdBy: 'teacher-a',
    createdAt: new Date(),
    deletedAt: null,
  };
  const lesson = {
    id: lid,
    topicId: tid,
    title: 'Lesson',
    description: '',
    content: '',
    status: 'PUBLISHED',
    publishedAt: new Date(),
    sortOrder: 0,
    createdBy: 'teacher-a',
    createdAt: new Date(),
    deletedAt: null,
    resources: [resource],
  };
  const topic = {
    id: tid,
    classId: 'class',
    subjectId: 'subject',
    teacherId: 'teacher-a',
    name: 'Topic',
    status: 'PUBLISHED',
    publishedAt: new Date(),
    sortOrder: 0,
    createdAt: new Date(),
    deletedAt: null,
    subject: { id: 'subject' },
    materials: [],
    materialAssignments: [],
    lessons: [lesson],
  };
  const db = {
    schoolClass: { findFirst: jest.fn().mockResolvedValue({ id: 'class' }), findMany: jest.fn().mockResolvedValue([]), update: jest.fn() },
    subject: { findFirst: jest.fn().mockResolvedValue({ id: 'subject' }) },
    subjectTeacherAssignment: {
      findFirst: jest.fn().mockResolvedValue({ id: 'assignment' }),
      findMany: jest.fn().mockResolvedValue([{ classId: 'class', subjectId: 'subject' }]),
    },
    classStudentEnrollment: { findFirst: jest.fn().mockResolvedValue({ joinedAt: new Date() }) },
    classTopic: {
      findFirst: jest.fn().mockResolvedValue(topic),
      findMany: jest.fn().mockResolvedValue([topic]),
      findUnique: jest.fn().mockResolvedValue(null),
      findUniqueOrThrow: jest.fn().mockResolvedValue(topic),
      create: jest.fn().mockImplementation(({ data }: { data: Record<string, unknown> }) => ({
        ...topic,
        ...data,
      })),
      update: jest.fn().mockImplementation(({ data }: { data: Record<string, unknown> }) => ({
        ...topic,
        ...data,
      })),
    },
    lesson: {
      findFirst: jest.fn().mockImplementation(() => ({ ...lesson, topic })),
      findMany: jest.fn().mockResolvedValue([lesson]),
      findUniqueOrThrow: jest.fn().mockResolvedValue(lesson),
      upsert: jest.fn().mockResolvedValue(lesson),
      create: jest.fn().mockImplementation(({ data }: { data: Record<string, unknown> }) => ({
        ...lesson,
        ...data,
      })),
      update: jest.fn().mockImplementation(({ data }: { data: Record<string, unknown> }) => ({
        ...lesson,
        ...data,
      })),
    },
    lessonResource: {
      findFirst: jest
        .fn()
        .mockImplementation(() => ({ ...resource, lesson: { ...lesson, topic } })),
      findMany: jest.fn().mockResolvedValue([resource]),
      findUniqueOrThrow: jest.fn().mockResolvedValue(resource),
      create: jest.fn().mockImplementation(({ data }: { data: Record<string, unknown> }) => ({
        ...resource,
        ...data,
      })),
      update: jest.fn().mockImplementation(({ data }: { data: Record<string, unknown> }) => ({
        ...resource,
        ...data,
      })),
    },
    learningMaterial: { findFirst: jest.fn().mockResolvedValue(material), findMany: jest.fn().mockResolvedValue([]), create: jest.fn(), update: jest.fn() },
    assignment: { findFirst: jest.fn().mockResolvedValue(null), findMany: jest.fn().mockResolvedValue([]) },
    exam: { findFirst: jest.fn().mockResolvedValue(null), findMany: jest.fn().mockResolvedValue([]) },
    examAttempt: { count: jest.fn().mockResolvedValue(0) },
    examStudentTeacherReview: { count: jest.fn().mockResolvedValue(0) },
    submission: { count: jest.fn().mockResolvedValue(0) },
    gradeItem: { findMany: jest.fn().mockResolvedValue([]) },
    studentGrade: { count: jest.fn().mockResolvedValue(0) },
    $transaction: jest.fn(),
  };
  db.$transaction.mockImplementation((work: (client: typeof db) => Promise<unknown>) => work(db));
  const storage = {
    createPreviewUrl: jest.fn().mockResolvedValue('signed-preview'),
    createDownloadUrl: jest.fn().mockResolvedValue('signed-download'),
    assertObjectPrivate: jest.fn().mockResolvedValue(undefined),
    assertPrivateCourseMaterialStorage: jest.fn().mockResolvedValue(undefined),
    buildLibraryMaterialKey: jest.fn().mockReturnValue('teacher-materials/teacher-a/sample.pdf'),
    createUploadUrl: jest.fn().mockResolvedValue('signed-put'),
    getObjectMetadata: jest.fn(),
    getObjectBuffer: jest.fn(),
    deleteObject: jest.fn(),
  };
  return {
    db,
    topic,
    lesson,
    resource,
    material,
    storage,
    service: new ContentService(
      db as unknown as PrismaService,
      storage as unknown as S3StorageService,
    ),
  };
}

describe('Content publication and access', () => {
  it('shares one ready resource and its draft parents in one transaction', async () => {
    const { service, db, topic, lesson, resource } = setup();
    topic.status = lesson.status = resource.status = 'DRAFT';
    db.lessonResource.findFirst.mockImplementation(() => ({ ...resource, lesson: { ...lesson, topic } }));
    db.lessonResource.findFirst.mockResolvedValueOnce({ ...resource, lesson: { ...lesson, topic } }).mockResolvedValueOnce(null);
    db.lesson.findFirst.mockResolvedValueOnce({ ...lesson, topic }).mockResolvedValueOnce({ ...lesson, topic }).mockResolvedValueOnce(null);
    db.learningMaterial.findFirst.mockResolvedValueOnce(null);
    await service.showResourceToStudents('teacher-a', rid);
    expect(db.$transaction).toHaveBeenCalledTimes(1);
    expect(JSON.stringify(db.classTopic.update.mock.calls)).toContain('"status":"PUBLISHED"');
    expect(JSON.stringify(db.lesson.update.mock.calls)).toContain('"status":"PUBLISHED"');
    expect(JSON.stringify(db.lessonResource.update.mock.calls)).toContain('"status":"PUBLISHED"');
  });

  it('does not reveal sibling content while opening a draft parent', async () => {
    const { service, db, topic, lesson, resource } = setup();
    topic.status = lesson.status = resource.status = 'DRAFT';
    db.lessonResource.findFirst.mockResolvedValueOnce({ ...resource, lesson: { ...lesson, topic } });
    db.lesson.findFirst.mockResolvedValueOnce({ ...lesson, topic }).mockResolvedValueOnce({ ...lesson, topic }).mockResolvedValueOnce({ id: 'other' });
    db.learningMaterial.findFirst.mockResolvedValueOnce(null);
    await expect(service.showResourceToStudents('teacher-a', rid)).rejects.toBeInstanceOf(ConflictException);
    expect(db.classTopic.update).not.toHaveBeenCalled();
    expect(db.lessonResource.update).not.toHaveBeenCalled();
  });

  it.each(['resource', 'assignment', 'exam'] as const)('does not reveal another published %s in the lesson', async (kind) => {
    const { service, db, topic, lesson, resource } = setup();
    topic.status = lesson.status = resource.status = 'DRAFT';
    db.lessonResource.findFirst.mockResolvedValueOnce({ ...resource, lesson: { ...lesson, topic } }).mockResolvedValueOnce(kind === 'resource' ? { id: 'other' } : null);
    db.lesson.findFirst.mockResolvedValueOnce({ ...lesson, topic }).mockResolvedValueOnce({ ...lesson, topic }).mockResolvedValueOnce(null);
    db.learningMaterial.findFirst.mockResolvedValueOnce(null);
    if (kind === 'assignment') db.assignment.findFirst.mockResolvedValueOnce({ id: 'other' });
    if (kind === 'exam') db.exam.findFirst.mockResolvedValueOnce({ id: 'other' });
    await expect(service.showResourceToStudents('teacher-a', rid)).rejects.toBeInstanceOf(ConflictException);
    expect(db.classTopic.update).not.toHaveBeenCalled();
  });

  it('rejects unfinished files before changing any visibility', async () => {
    const { service, db, resource, material } = setup();
    material.status = 'PENDING'; resource.status = 'DRAFT';
    await expect(service.showResourceToStudents('teacher-a', rid)).rejects.toBeInstanceOf(ConflictException);
    expect(db.classTopic.update).not.toHaveBeenCalled();
  });

  it('does not share a READY record when the source file cannot be verified', async () => {
    const { service, db, storage } = setup();
    storage.getObjectMetadata.mockRejectedValue(new Error('missing object'));
    await expect(service.showResourceToStudents('teacher-a', rid)).rejects.toBeInstanceOf(ConflictException);
    expect(storage.assertObjectPrivate).not.toHaveBeenCalled();
    expect(db.classTopic.update).not.toHaveBeenCalled();
  });

  it('does not rewrite already visible content', async () => {
    const { service, db } = setup();
    await service.showResourceToStudents('teacher-a', rid);
    expect(db.classTopic.update).not.toHaveBeenCalled();
    expect(db.lesson.update).not.toHaveBeenCalled();
    expect(db.lessonResource.update).not.toHaveBeenCalled();
  });

  it('never opens an archived parent', async () => {
    const { service, db, topic } = setup();
    topic.status = 'ARCHIVED';
    await expect(service.showResourceToStudents('teacher-a', rid)).rejects.toBeInstanceOf(ConflictException);
    expect(db.lessonResource.update).not.toHaveBeenCalled();
  });
  it('teacher library filters dangling or inactive Subject topics before required relation includes', async () => {
    const { service, db } = setup();
    await expect(service.library({ id: 'teacher-a', role: 'TEACHER' })).resolves.toEqual([]);
    const calls = db.classTopic.findMany.mock.calls as unknown as Array<[{ where: { AND: unknown[] } }]>;
    const query = calls[0][0];
    expect(query.where.AND).toContainEqual({ subject: {
      isActive: true,
      OR: [{ deletedAt: null }, { deletedAt: { isSet: false } }],
    } });
  });
  it('teacher topic list excludes dangling Subject contexts before loading required relations', async () => {
    const { service, db } = setup();
    await service.listTopics({ id: 'teacher-a', role: 'TEACHER' }, 'class');
    const calls = db.classTopic.findMany.mock.calls as unknown as Array<[{ where: { AND: unknown[] } }]>;
    expect(calls[0][0].where.AND).toContainEqual({ subject: {
      isActive: true,
      OR: [{ deletedAt: null }, { deletedAt: { isSet: false } }],
    } });
  });
  it.each(['topic', 'lesson', 'resource'] as const)(
    'future %s blocks direct resource access',
    async (kind) => {
      const data = setup();
      Object.assign(data[kind], { availableFrom: new Date('2999-01-01') });
      await expect(data.service.studentResourceAccess('student', rid)).rejects.toBeInstanceOf(
        NotFoundException,
      );
    },
  );
  it.each(['topic', 'lesson', 'resource'] as const)(
    'expired %s blocks direct resource access',
    async (kind) => {
      const data = setup();
      Object.assign(data[kind], { availableUntil: new Date('2000-01-01') });
      await expect(data.service.studentResourceAccess('student', rid)).rejects.toBeInstanceOf(
        NotFoundException,
      );
    },
  );
  it('admin manages content without teacher assignment', async () => {
    const { service, db } = setup();
    await service.setTopicStatus({ id: 'admin', role: 'ADMIN' }, tid, { status: 'ARCHIVED' });
    expect(db.subjectTeacherAssignment.findFirst).not.toHaveBeenCalled();
  });
  it('a draft parent with published descendants must be archived instead of deleted', async () => {
    const { service, topic } = setup();
    Object.assign(topic, { status: 'DRAFT', publishedAt: null });
    await expect(service.deleteTopic('teacher-b', tid)).rejects.toBeInstanceOf(ConflictException);
  });
  it('resource cannot be published before its upload is ready', async () => {
    const { service, material } = setup();
    material.status = 'PENDING';
    await expect(
      service.setResourceStatus('teacher-b', rid, { status: 'PUBLISHED' }),
    ).rejects.toBeInstanceOf(ConflictException);
  });
  it.each(['topic', 'lesson'] as const)(
    'cannot delete draft %s containing an ever-published assignment',
    async (kind) => {
      const { service, db, topic, lesson, resource } = setup();
      for (const node of [topic, lesson, resource]) {
        Object.assign(node, { status: 'DRAFT', publishedAt: null });
      }
      db.assignment.findFirst.mockResolvedValue({ id: 'published-assignment' });
      await expect(
        kind === 'topic'
          ? service.deleteTopic('teacher-b', tid)
          : service.deleteLesson('teacher-b', lid),
      ).rejects.toBeInstanceOf(ConflictException);
      expect(db.assignment.findFirst).toHaveBeenCalled();
      expect(db.lesson.update).not.toHaveBeenCalled();
      if (kind === 'topic') expect(db.classTopic.update).not.toHaveBeenCalled();
      else expect(invocation(db.classTopic.update).data).not.toHaveProperty('deletedAt');
    },
  );
  it('an assigned reusable file cannot be deleted globally', async () => {
    const { service, db, material } = setup();
    db.learningMaterial.findFirst.mockResolvedValue({
      ...material,
      topic: null,
      assignments: [],
      lessonResources: [{ lesson: { topic: setup().topic } }],
    });
    await expect(service.deleteMaterial('teacher-a', material.id)).rejects.toBeInstanceOf(
      ConflictException,
    );
  });
  it('bulk assignment cannot bind a lesson from another context', async () => {
    const { service, db, material } = setup();
    db.learningMaterial.findFirst.mockResolvedValue({
      ...material,
      topic: null,
      assignments: [],
      lessonResources: [],
    });
    await expect(
      service.bulkAssign('teacher-a', {
        materialIds: [material.id],
        targets: [
          { classId: 'different-class', subjectId: 'subject', topicId: tid, lessonId: lid },
        ],
      }),
    ).rejects.toThrow('Bài học không thuộc');
  });
  it.each(['DRAFT', 'PUBLISHED', 'ARCHIVED'])('topic %s gates student listing', async (status) => {
    const { service, topic } = setup();
    topic.status = status;
    expect((await service.studentTopics('student', 'class', 'subject')).length).toBe(
      status === 'PUBLISHED' ? 1 : 0,
    );
  });
  it.each(['DRAFT', 'PUBLISHED', 'ARCHIVED'])('lesson %s gates student listing', async (status) => {
    const { service, lesson } = setup();
    lesson.status = status;
    const result = await service.studentTopics('student', 'class', 'subject');
    expect(result[0].lessons.length).toBe(status === 'PUBLISHED' ? 1 : 0);
  });
  it.each(['DRAFT', 'PUBLISHED', 'ARCHIVED'])(
    'resource %s gates student listing',
    async (status) => {
      const { service, resource } = setup();
      resource.status = status;
      const result = await service.studentTopics('student', 'class', 'subject');
      expect(result[0].lessons[0].resources.length).toBe(status === 'PUBLISHED' ? 1 : 0);
    },
  );
  it.each(['topic', 'lesson', 'resource'] as const)(
    'direct access rejects draft %s without issuing a signed URL',
    async (kind) => {
      const data = setup();
      data[kind].status = 'DRAFT';
      await expect(data.service.studentResourceAccess('student', rid)).rejects.toBeInstanceOf(
        NotFoundException,
      );
      expect(data.storage.createPreviewUrl).not.toHaveBeenCalled();
    },
  );
  it.each(['topic', 'lesson', 'resource'] as const)(
    'direct access rejects archived %s',
    async (kind) => {
      const data = setup();
      data[kind].status = 'ARCHIVED';
      await expect(data.service.studentResourceAccess('student', rid)).rejects.toBeInstanceOf(
        NotFoundException,
      );
    },
  );
  it('allows published file and strips private storage keys from student response', async () => {
    const { service, storage } = setup();
    expect(await service.studentResourceAccess('student', rid)).toMatchObject({
      url: 'signed-preview',
    });
    expect(storage.createPreviewUrl).toHaveBeenCalledTimes(1);
    expect(
      JSON.stringify(await service.studentTopics('student', 'class', 'subject')),
    ).not.toContain('private-key');
  });
  it('does not issue a signed URL for a Material whose S3 object is missing', async () => {
    const { service, storage } = setup();
    storage.getObjectMetadata.mockRejectedValue(Object.assign(new Error('missing'), { name: 'NotFound' }));
    await expect(service.studentResourceAccess('student', rid)).rejects.toBeInstanceOf(NotFoundException);
    expect(storage.assertObjectPrivate).not.toHaveBeenCalled();
    expect(storage.createPreviewUrl).not.toHaveBeenCalled();
  });
  it('rejects another class or removed student at direct access', async () => {
    const { service, db } = setup();
    db.classStudentEnrollment.findFirst.mockResolvedValue(null);
    await expect(service.studentResourceAccess('other', rid)).rejects.toBeInstanceOf(
      NotFoundException,
    );
  });
  it('legacy material URL rechecks parent lifecycle', async () => {
    const { service, topic, material, db, storage } = setup();
    topic.status = 'DRAFT';
    db.learningMaterial.findFirst.mockResolvedValue(material);
    await expect(
      service.studentMaterialAccess('student', material.id, true),
    ).rejects.toBeInstanceOf(NotFoundException);
    expect(storage.createPreviewUrl).not.toHaveBeenCalled();
  });
  it('preview includes drafts without publishing', async () => {
    const { service, topic, db } = setup();
    topic.status = 'DRAFT';
    const preview = await service.previewTopic('teacher-b', tid);
    expect(preview.status).toBe('DRAFT');
    expect(db.classTopic.update).not.toHaveBeenCalled();
  });
  it('new topic is draft and creator is recorded', async () => {
    const { service, db } = setup();
    await service.createTopic('teacher-b', 'class', { subjectId: 'subject', name: 'New topic' });
    expect(invocation(db.classTopic.create).data).toMatchObject({
      status: 'DRAFT',
      teacherId: 'teacher-b',
    });
  });
  it('new lesson is draft', async () => {
    const { service, db } = setup();
    await service.createLesson('teacher-b', tid, { title: 'New lesson' });
    expect(invocation(db.lesson.create).data).toMatchObject({
      status: 'DRAFT',
      createdBy: 'teacher-b',
    });
  });
  it('new resource is draft even in a published lesson', async () => {
    const { service, db } = setup();
    await service.addResource('teacher-b', lid, {
      title: 'Reference',
      type: 'LINK',
      linkUrl: 'https://example.org',
    });
    expect(invocation(db.lessonResource.create).data).toMatchObject({ status: 'DRAFT' });
  });
  it('replacement teacher manages predecessor topic but preserves creator', async () => {
    const { service, db } = setup();
    await service.updateTopic('teacher-b', tid, { name: 'Updated' });
    expect(invocation(db.subjectTeacherAssignment.findFirst).where).toMatchObject({
      teacherId: 'teacher-b',
      classId: 'class',
      subjectId: 'subject',
    });
    expect(invocation(db.classTopic.update).data).not.toHaveProperty('teacherId');
  });
  it('unassigned teacher cannot edit topic or lesson', async () => {
    const { service, db } = setup();
    db.subjectTeacherAssignment.findFirst.mockResolvedValue(null);
    await expect(service.updateTopic('other', tid, { name: 'Forbidden' })).rejects.toBeInstanceOf(
      NotFoundException,
    );
    await expect(service.updateLesson('other', lid, { title: 'Forbidden' })).rejects.toBeInstanceOf(
      NotFoundException,
    );
  });
  it('unpublish keeps original publishedAt', async () => {
    const { service, topic } = setup();
    expect(await service.setTopicStatus('teacher-b', tid, { status: 'DRAFT' })).toMatchObject({
      status: 'DRAFT',
      publishedAt: topic.publishedAt,
    });
  });
  it.each(['topic', 'lesson', 'resource'] as const)(
    'cannot delete ever-published %s',
    async (kind) => {
      const { service } = setup();
      const action =
        kind === 'topic'
          ? service.deleteTopic('teacher-b', tid)
          : kind === 'lesson'
            ? service.deleteLesson('teacher-b', lid)
            : service.deleteResource('teacher-b', rid);
      await expect(action).rejects.toBeInstanceOf(ConflictException);
    },
  );
  it('archive topic preserves lessons/material links and S3 file', async () => {
    const { service, db, storage } = setup();
    await service.setTopicStatus('teacher-b', tid, { status: 'ARCHIVED' });
    expect(db.lesson.update).not.toHaveBeenCalled();
    expect(db.lessonResource.update).not.toHaveBeenCalled();
    expect(storage.deleteObject).not.toHaveBeenCalled();
  });
  it('archive lesson preserves resources and file', async () => {
    const { service, db, storage } = setup();
    await service.setLessonStatus('teacher-b', lid, { status: 'ARCHIVED' });
    expect(db.lessonResource.update).not.toHaveBeenCalled();
    expect(storage.deleteObject).not.toHaveBeenCalled();
  });
  it('reorder rejects duplicate or missing siblings', async () => {
    const { service } = setup();
    await expect(service.reorderLessons('teacher-b', tid, [lid, lid])).rejects.toBeInstanceOf(
      ConflictException,
    );
    await expect(service.reorderLessons('teacher-b', tid, [])).rejects.toBeInstanceOf(
      ConflictException,
    );
  });
  it('reorder writes explicit positions inside a transaction', async () => {
    const { service, db } = setup();
    await service.reorderLessons('teacher-b', tid, [lid]);
    expect(db.$transaction).toHaveBeenCalled();
    expect(db.lesson.update).toHaveBeenCalledWith({ where: { id: lid }, data: { sortOrder: 0 } });
  });
  it('inserts a lesson between existing lessons and normalizes duplicate positions', async () => {
    const { service, db } = setup();
    const firstId = '555555555555555555555555';
    const lastId = '666666666666666666666666';
    db.lesson.findMany.mockResolvedValue([
      { id: firstId, sortOrder: 0 },
      { id: lid, sortOrder: 0 },
      { id: lastId, sortOrder: 1 },
    ]);
    await service.createLesson('teacher-b', tid, { title: 'Middle lesson', sortOrder: 1 });
    expect(db.$transaction).toHaveBeenCalledTimes(1);
    for (const [sortOrder, id] of [firstId, lid, lastId].entries()) {
      expect(db.lesson.update).toHaveBeenNthCalledWith(sortOrder + 1, {
        where: { id },
        data: { sortOrder },
      });
    }
  });
  it('moves an existing lesson to the end without duplicating a sibling', async () => {
    const { service, db } = setup();
    const middleId = '555555555555555555555555';
    const lastId = '666666666666666666666666';
    db.lesson.findMany.mockResolvedValue([
      { id: lid, sortOrder: 0 },
      { id: middleId, sortOrder: 1 },
      { id: lastId, sortOrder: 2 },
    ]);
    await service.updateLesson('teacher-b', lid, { sortOrder: 2 });
    expect(db.lesson.update).toHaveBeenCalledTimes(4);
    for (const [sortOrder, id] of [middleId, lastId, lid].entries()) {
      expect(db.lesson.update).toHaveBeenNthCalledWith(sortOrder + 2, {
        where: { id },
        data: { sortOrder },
      });
    }
  });
  it('legacy material is projected into a stable default lesson without changing files', async () => {
    const { service, topic, material, storage } = setup();
    topic.lessons = [];
    topic.materials = [material] as never;
    const result = await service.studentTopics('student', 'class', 'subject');
    expect(result[0].lessons[0].id).toBe(legacyLessonId(tid));
    expect(result[0].lessons[0].resources[0].material?.id).toBe(material.id);
    expect(storage.deleteObject).not.toHaveBeenCalled();
  });
  it('legacy link cannot bypass an archived explicit placement', async () => {
    const { service, topic, material, resource } = setup();
    topic.materials = [material] as never;
    resource.status = 'ARCHIVED';
    expect((await service.studentTopics('student', 'class', 'subject'))[0].materials).toEqual([]);
  });
  it('pending upload remains inaccessible despite published parents', async () => {
    const { service, material } = setup();
    material.status = 'PENDING';
    await expect(service.studentResourceAccess('student', rid)).rejects.toBeInstanceOf(
      NotFoundException,
    );
  });
  it('refuses upload intent when Resource S3 privacy cannot be verified, before DB insert', async () => {
    const { service, db, storage } = setup();
    storage.assertPrivateCourseMaterialStorage.mockRejectedValue(new Error('public object'));
    await expect(service.uploadLibrary('teacher-a', { fileName: 'sample.pdf',
      contentType: 'application/pdf', fileSize: 10 })).rejects.toThrow('public object');
    expect(db.learningMaterial.create).not.toHaveBeenCalled();
  });
  it('issues Resource upload without enabling either CourseOffering flag', async () => {
    const { service, db, storage } = setup();
    db.learningMaterial.create.mockImplementation(({ data }: { data: Record<string, unknown> }) => ({ id: 'new-material', ...data }));
    const oldPrepared = process.env.COURSE_OFFERING_DB_PREPARED;
    const oldCutover = process.env.COURSE_OFFERING_CUTOVER_READY;
    delete process.env.COURSE_OFFERING_DB_PREPARED;
    delete process.env.COURSE_OFFERING_CUTOVER_READY;
    try {
      const session = await service.uploadLibrary('teacher-a', { fileName: 'sample.pdf',
        contentType: 'application/pdf', fileSize: 10 });
      expect(session.uploadUrl).toBe('signed-put');
      expect(storage.assertPrivateCourseMaterialStorage).toHaveBeenCalledWith('teacher-a');
      expect(db.learningMaterial.create).toHaveBeenCalled();
    } finally {
      if (oldPrepared === undefined) delete process.env.COURSE_OFFERING_DB_PREPARED;
      else process.env.COURSE_OFFERING_DB_PREPARED = oldPrepared;
      if (oldCutover === undefined) delete process.env.COURSE_OFFERING_CUTOVER_READY;
      else process.env.COURSE_OFFERING_CUTOVER_READY = oldCutover;
    }
  });
  it('rejects invalid Topic file intent before creating a default Lesson', async () => {
    const { service, db } = setup();
    await expect(service.uploadTopic('teacher-a', tid, { fileName: 'unsafe.exe',
      contentType: 'application/pdf', fileSize: 10 })).rejects.toThrow();
    expect(db.lesson.upsert).not.toHaveBeenCalled();
    expect(db.learningMaterial.create).not.toHaveBeenCalled();
  });
  it('uploads a Topic PDF through its default Lesson and confirms READY only after byte verification', async () => {
    const { service, db, storage, topic, lesson, material, resource } = setup();
    const defaultId = legacyLessonId(tid);
    const defaultLesson = { ...lesson, id: defaultId, title: 'Nội dung', status: 'DRAFT', topic };
    db.lesson.upsert.mockResolvedValue(defaultLesson);
    db.lesson.findFirst.mockResolvedValue(defaultLesson);
    db.learningMaterial.create.mockImplementation(({ data }: { data: Record<string, unknown> }) =>
      ({ ...material, ...data, id: material.id }));
    db.lessonResource.create.mockImplementation(({ data }: { data: Record<string, unknown> }) =>
      ({ ...resource, ...data, id: rid }));
    const bytes = Buffer.from('%PDF-1.4\n');
    const session = await service.uploadTopic('teacher-a', tid, { fileName: 'lesson.pdf',
      contentType: 'application/pdf', fileSize: bytes.length });
    const upserts = db.lesson.upsert.mock.calls as unknown as Array<[
      { where: { id: string }; create: { status: string } },
    ]>;
    expect(upserts[0][0]).toMatchObject({ where: { id: defaultId }, create: { status: 'DRAFT' } });
    expect(session.resource.lessonId).toBe(defaultId);
    expect(session.resource.status).toBe('DRAFT');
    expect(session.material.status).toBe('PENDING');
    db.learningMaterial.findFirst.mockResolvedValue({ ...session.material,
      topic: null, assignments: [], lessonResources: [] });
    storage.getObjectMetadata.mockResolvedValue({ size: bytes.length, contentType: 'application/pdf' });
    storage.getObjectBuffer.mockResolvedValue(bytes);
    await service.confirmUpload('teacher-a', session.material.id);
    expect(db.learningMaterial.update).toHaveBeenCalledWith({
      where: { id: session.material.id }, data: { status: 'READY' },
    });
  });
  it.each(['javascript:alert(1)', 'data:text/html,<script>', 'file:///secret', 'http://unencrypted.example'])('rejects unsafe LINK URL %s', async (url) => {
    const { service, db } = setup();
    await expect(service.addResource('teacher-a', lid, { title: 'Unsafe', type: 'LINK', linkUrl: url })).rejects.toThrow();
    expect(db.lessonResource.create).not.toHaveBeenCalled();
  });
  it('finalize rejects object metadata or bytes mismatch and only READY after verification', async () => {
    const { service, db, storage, material } = setup();
    material.status = 'PENDING';
    db.learningMaterial.findFirst.mockResolvedValue({ ...material, topic: null, assignments: [], lessonResources: [] });
    material.size = 9;
    db.learningMaterial.findFirst.mockResolvedValue({ ...material, topic: null, assignments: [], lessonResources: [] });
    storage.getObjectMetadata.mockResolvedValue({ size: 9, contentType: 'image/png' });
    await expect(service.confirmUpload({ id: 'admin', role: 'ADMIN' }, material.id)).rejects.toThrow();
    expect(db.learningMaterial.update).not.toHaveBeenCalled();
    storage.getObjectMetadata.mockResolvedValue({ size: 9, contentType: 'application/pdf' });
    storage.getObjectBuffer.mockResolvedValue(Buffer.from('MZevilxxx'));
    await expect(service.confirmUpload({ id: 'admin', role: 'ADMIN' }, material.id)).rejects.toThrow();
    expect(db.learningMaterial.update).not.toHaveBeenCalled();
    storage.getObjectBuffer.mockResolvedValue(Buffer.from('%PDF-1.4\n'));
    await service.confirmUpload({ id: 'admin', role: 'ADMIN' }, material.id);
    expect(db.learningMaterial.update).toHaveBeenCalledWith({ where: { id: material.id }, data: { status: 'READY' } });
  });
  it('removing one draft placement never removes the shared material or S3 object', async () => {
    const { service, db, storage, resource } = setup();
    resource.status = 'DRAFT'; resource.publishedAt = null as never;
    await service.deleteResource('teacher-a', rid);
    expect(invocation(db.lessonResource.update).where).toEqual({ id: rid });
    expect(invocation(db.lessonResource.update).data.deletedAt).toBeInstanceOf(Date);
    expect(db.learningMaterial.update).not.toHaveBeenCalled();
    expect(storage.deleteObject).not.toHaveBeenCalled();
  });
  it('rejects an invalid visibility window', async () => {
    const { service } = setup();
    await expect(
      service.setLessonStatus('teacher-b', lid, {
        status: 'PUBLISHED',
        availableFrom: '2026-10-10',
        availableUntil: '2026-10-01',
      }),
    ).rejects.toThrow('Thời gian');
  });
});

describe('Visibility windows', () => {
  const now = new Date('2026-10-01T12:00:00Z');
  it.each([
    [null, null, true],
    ['2026-10-01T12:00:00Z', null, true],
    ['2026-10-01T12:00:01Z', null, false],
    [null, '2026-10-01T12:00:00Z', false],
    [null, '2026-10-01T12:00:01Z', true],
  ])('uses inclusive from/exclusive until (%s, %s)', (from, until, expected) => {
    expect(
      isContentVisible(
        {
          status: 'PUBLISHED',
          availableFrom: from ? new Date(String(from)) : null,
          availableUntil: until ? new Date(String(until)) : null,
        },
        now,
      ),
    ).toBe(expected);
  });
});
