import {
  BadRequestException,
  ConflictException,
  ForbiddenException,
  Injectable,
  NotFoundException,
  Optional,
} from '@nestjs/common';
import {
  ContentStatus,
  LearningMaterialPurpose,
  LearningMaterialStatus,
  Prisma,
} from '@prisma/client';
import { PrismaService } from '../../../../database/prisma.service';
import { normalizeSearchKeyword } from '../../../../common/utils/search-keyword.util';
import { S3StorageService } from '../../infrastructure/s3-storage.service';
import { ProgressService } from './progress.service';
import {
  BulkAssignMaterialsDto,
  CreateClassTopicDto,
  CreateMaterialUploadDto,
  UpdateClassTopicDto,
} from '../dto/academic-data.dto';
import {
  ContentLifecycleDto,
  ContentWindowDto,
  CreateLessonDto,
  CreateLessonResourceDto,
  UpdateLessonDto,
  UpdateLessonResourceDto,
} from '../dto/content.dto';
import {
  isContentVisible,
  legacyLessonId,
  legacyResourceId,
  resourceType,
  topicStatus,
} from '../../domain/content-visibility';
import { courseResourceFileType, verifyCourseResourceBytes } from '../../domain/course-resource-file-policy';
import { assertLessonActivitiesArchivable } from '../../domain/activity-archive-boundary';

export type ContentActor = { id: string; role: string };
type Actor = ContentActor | string;
const live = { OR: [{ deletedAt: null }, { deletedAt: { isSet: false } }] };
const treeInclude = {
  subject: { select: { id: true, code: true, name: true, vietnameseName: true } },
  materials: true,
  materialAssignments: { include: { material: true } },
  lessons: {
    include: {
      resources: { include: { material: true }, orderBy: [{ sortOrder: 'asc' }, { id: 'asc' }] },
    },
    orderBy: [{ sortOrder: 'asc' }, { id: 'asc' }],
  },
} satisfies Prisma.ClassTopicInclude;
type TopicTree = Prisma.ClassTopicGetPayload<{ include: typeof treeInclude }>;
type Db = Prisma.TransactionClient;

function identity(actor: Actor): ContentActor {
  const user = typeof actor === 'string' ? { id: actor, role: 'TEACHER' } : actor;
  if (!['TEACHER', 'ADMIN'].includes(user.role))
    throw new ForbiddenException('Không có quyền quản lý nội dung');
  return user;
}
function title(value: string, min = 2) {
  const trimmed = value.trim();
  if (trimmed.length < min) throw new BadRequestException('Tên nội dung không được để trống');
  return trimmed;
}
function windows(input: ContentWindowDto, existing: ContentWindowDto = {}) {
  const parse = (value?: string | null) => (value ? new Date(value) : null);
  const from =
    input.availableFrom === undefined ? parse(existing.availableFrom) : parse(input.availableFrom);
  const until =
    input.availableUntil === undefined
      ? parse(existing.availableUntil)
      : parse(input.availableUntil);
  if (
    (from && !Number.isFinite(from.getTime())) ||
    (until && !Number.isFinite(until.getTime())) ||
    (from && until && from >= until)
  ) {
    throw new BadRequestException('Thời gian mở phải trước thời gian đóng nội dung');
  }
  return { availableFrom: from, availableUntil: until };
}
function existingWindow(item: {
  availableFrom?: Date | null;
  availableUntil?: Date | null;
}): ContentWindowDto {
  return {
    availableFrom: item.availableFrom?.toISOString() ?? null,
    availableUntil: item.availableUntil?.toISOString() ?? null,
  };
}
function safeMaterial(material: Prisma.LearningMaterialGetPayload<object>) {
  return {
    id: material.id,
    topicId: material.topicId,
    teacherId: material.teacherId,
    originalName: material.originalName,
    mimeType: material.mimeType,
    size: material.size,
    status: material.status,
    createdAt: material.createdAt,
    updatedAt: material.updatedAt,
  };
}

@Injectable()
export class ContentService {
  constructor(
    private readonly prisma: PrismaService,
    private readonly storage: S3StorageService,
    @Optional() private readonly progress?: ProgressService,
  ) {}

  private atomic<T>(work: (db: Db) => Promise<T>): Promise<T> {
    // Allows rollback-only integration tests to inject an existing transaction client.
    const task =
      typeof this.prisma.$transaction === 'function'
        ? this.prisma.$transaction(work, { timeout: 30000 })
        : work(this.prisma);
    return task.catch((error: unknown) => {
      if (
        error instanceof Prisma.PrismaClientKnownRequestError &&
        ['P2034', 'P2002'].includes(error.code)
      )
        throw new ConflictException('Nội dung vừa thay đổi hoặc tên đã tồn tại. Hãy tải lại');
      throw error;
    });
  }

  private async context(actor: Actor, classId: string, subjectId: string, db: Db = this.prisma) {
    const user = identity(actor);
    if (user.role !== 'TEACHER' && user.role !== 'ADMIN')
      throw new ForbiddenException('Không có quyền quản lý nội dung');
    const [schoolClass, subject] = await Promise.all([
      db.schoolClass.findFirst({ where: { id: classId, isActive: true, ...live } }),
      db.subject.findFirst({ where: { id: subjectId, isActive: true, ...live } }),
    ]);
    if (!schoolClass || !subject)
      throw new NotFoundException('Không tìm thấy lớp hoặc môn học đang hoạt động');
    if (user.role !== 'ADMIN') {
      const assignment = await db.subjectTeacherAssignment.findFirst({
        where: { classId, subjectId, teacherId: user.id, isActive: true, ...live },
      });
      if (!assignment) throw new NotFoundException('Không tìm thấy phân công bộ môn phù hợp');
    }
  }

  // Transition boundary: existing content routes remain Class+Subject only. A
  // future Course-owned Topic must not accidentally inherit legacy permissions.
  private legacyResourceScope(topic: { courseOfferingId?: string | null }) {
    if (topic.courseOfferingId) throw new NotFoundException('Nội dung Course chưa được chuyển đổi');
  }

  private async topic(actor: Actor, id: string, db: Db = this.prisma) {
    const topic = await db.classTopic.findFirst({ where: { id, ...live } });
    if (!topic) throw new NotFoundException('Không tìm thấy chủ đề');
    this.legacyResourceScope(topic);
    await this.context(actor, topic.classId, topic.subjectId, db);
    return topic;
  }

  private async lesson(actor: Actor, id: string, db: Db = this.prisma) {
    let lesson = await db.lesson.findFirst({ where: { id, ...live }, include: { topic: true } });
    if (!lesson) {
      // Virtual default lessons for unmigrated topics become real only on a teacher mutation.
      const candidates = await db.classTopic.findMany({ where: live });
      const legacy = candidates.find((row) => legacyLessonId(row.id) === id);
      if (legacy) {
        await this.ensureDefaultLesson(actor, legacy.id, db);
        lesson = await db.lesson.findFirst({ where: { id, ...live }, include: { topic: true } });
      }
    }
    if (!lesson || lesson.topic.deletedAt) throw new NotFoundException('Không tìm thấy bài học');
    this.legacyResourceScope(lesson.topic);
    await this.context(actor, lesson.topic.classId, lesson.topic.subjectId, db);
    return lesson;
  }

  // Shared authorization for lesson activities. History does not require active parents,
  // but teachers still need the current subject assignment, never creator ownership.
  async authorizeTeacherLesson(actor: Actor, id: string, db: Db = this.prisma, history = false) {
    const user = identity(actor);
    const lesson = await db.lesson.findUnique({ where: { id }, include: { topic: true } });
    if (!lesson || (!history && (lesson.deletedAt || lesson.topic.deletedAt)))
      throw new NotFoundException('Không tìm thấy bài học');
    this.legacyResourceScope(lesson.topic);
    if (!history) await this.context(actor, lesson.topic.classId, lesson.topic.subjectId, db);
    else if (user.role !== 'ADMIN') {
      const assigned = await db.subjectTeacherAssignment.findFirst({
        where: {
          classId: lesson.topic.classId,
          subjectId: lesson.topic.subjectId,
          teacherId: user.id,
          isActive: true,
          ...live,
        },
      });
      if (!assigned) throw new NotFoundException('Không tìm thấy phân công bộ môn phù hợp');
    }
    return lesson;
  }

  async authorizeStudentLesson(
    studentId: string,
    id: string,
    db: Db = this.prisma,
    now = new Date(),
  ) {
    const lesson = await db.lesson.findUnique({ where: { id }, include: { topic: true } });
    if (!lesson || !isContentVisible(lesson, now) || !isContentVisible(lesson.topic, now, true))
      throw new NotFoundException('Không tìm thấy bài học được công bố');
    this.legacyResourceScope(lesson.topic);
    await this.studentContext(studentId, lesson.topic.classId, lesson.topic.subjectId, db);
    return lesson;
  }

  private lifecycle(
    item: {
      status?: ContentStatus | null;
      publishedAt?: Date | null;
      createdAt: Date;
      availableFrom?: Date | null;
      availableUntil?: Date | null;
    },
    dto: ContentLifecycleDto,
    isTopic = false,
  ) {
    return {
      status: dto.status,
      publishedAt:
        item.publishedAt ??
        (isTopic && !item.status ? item.createdAt : dto.status === 'PUBLISHED' ? new Date() : null),
      ...windows(dto, existingWindow(item)),
    };
  }

  private assertDeletable(
    item: { status?: string | null; publishedAt?: Date | null },
    isTopic = false,
  ) {
    if (item.publishedAt || (isTopic ? topicStatus(item) : item.status) !== 'DRAFT')
      throw new ConflictException('Nội dung đã công bố phải được lưu trữ, không được xóa');
  }

  private async lockContext(db: Db, classId: string) {
    await db.schoolClass.update({ where: { id: classId }, data: { updatedAt: new Date() } });
  }

  private async arrange(
    db: Db,
    kind: 'topic' | 'lesson' | 'resource',
    parentId: string,
    ids: string[],
    subjectId?: string,
  ) {
    const where =
      kind === 'topic'
        ? { classId: parentId, subjectId, ...live }
        : kind === 'lesson'
          ? { topicId: parentId, ...live }
          : { lessonId: parentId, ...live };
    const rows =
      kind === 'topic'
        ? await db.classTopic.findMany({ where, select: { id: true } })
        : kind === 'lesson'
          ? await db.lesson.findMany({ where, select: { id: true } })
          : await db.lessonResource.findMany({ where, select: { id: true } });
    if (
      ids.length !== rows.length ||
      new Set(ids).size !== ids.length ||
      rows.some((r) => !ids.includes(r.id))
    )
      throw new ConflictException('Danh sách đã thay đổi. Hãy tải lại trước khi sắp xếp');
    for (const [sortOrder, id] of ids.entries()) {
      if (kind === 'topic') await db.classTopic.update({ where: { id }, data: { sortOrder } });
      else if (kind === 'lesson') await db.lesson.update({ where: { id }, data: { sortOrder } });
      else await db.lessonResource.update({ where: { id }, data: { sortOrder } });
    }
    return { ids };
  }

  private moved(rows: Array<{ id: string }>, id: string, position?: number) {
    const ids = rows.map((row) => row.id).filter((value) => value !== id);
    ids.splice(Math.min(position ?? ids.length, ids.length), 0, id);
    return ids;
  }

  async listTopics(actor: Actor, classId: string, subjectId?: string) {
    const user = identity(actor);
    const assignments = await this.prisma.subjectTeacherAssignment.findMany({
      where: {
        classId,
        ...(user.role === 'ADMIN' ? {} : { teacherId: user.id }),
        isActive: true,
        ...live,
      },
      select: { subjectId: true },
    });
    const ids = assignments.map((a) => a.subjectId);
    if (subjectId) await this.context(actor, classId, subjectId);
    if (!ids.length && user.role !== 'ADMIN') {
      const homeroom = await this.prisma.classTeacherAssignment.findFirst({
        where: { classId, teacherId: user.id, isActive: true, ...live },
      });
      if (!homeroom) throw new NotFoundException('Không tìm thấy lớp được phân công');
      return [];
    }
    const topics = await this.prisma.classTopic.findMany({
      where: {
        classId,
        ...(subjectId ? { subjectId } : user.role === 'ADMIN' ? {} : { subjectId: { in: ids } }),
        AND: [live, { subject: { isActive: true, ...live } },
          { OR: [{ courseOfferingId: null }, { courseOfferingId: { isSet: false } }] }],
      },
      include: treeInclude,
      orderBy: [{ sortOrder: 'asc' }, { id: 'asc' }],
    });
    return topics.map((row) => this.project(row, false));
  }

  async previewTopic(actor: Actor, id: string) {
    await this.topic(actor, id);
    const row = await this.prisma.classTopic.findUniqueOrThrow({
      where: { id },
      include: treeInclude,
    });
    return this.project(row, false);
  }

  async createTopic(actor: Actor, classId: string, dto: CreateClassTopicDto) {
    return this.atomic(async (db) => {
      await this.context(actor, classId, dto.subjectId, db);
      await this.lockContext(db, classId);
      const name = title(dto.name);
      if (
        await db.classTopic.findUnique({
          where: { classId_subjectId_name: { classId, subjectId: dto.subjectId, name } },
        })
      )
        throw new ConflictException('Tên chủ đề đã tồn tại (kể cả lịch sử đã xóa)');
      const row = await db.classTopic.create({
        data: {
          classId,
          subjectId: dto.subjectId,
          teacherId: identity(actor).id,
          name,
          description: dto.description?.trim() ?? '',
          keyword: normalizeSearchKeyword(name, dto.description),
          status: 'DRAFT',
          deletedAt: null,
          ...windows(dto),
        },
      });
      const rows = await db.classTopic.findMany({
        where: { classId, subjectId: dto.subjectId, ...live },
        orderBy: [{ sortOrder: 'asc' }, { id: 'asc' }],
      });
      await this.arrange(
        db,
        'topic',
        classId,
        this.moved(rows, row.id, dto.sortOrder),
        dto.subjectId,
      );
      return db.classTopic.findUniqueOrThrow({ where: { id: row.id } });
    });
  }

  async updateTopic(actor: Actor, id: string, dto: UpdateClassTopicDto) {
    return this.atomic(async (db) => {
      const row = await this.topic(actor, id, db);
      await this.lockContext(db, row.classId);
      const name = dto.name === undefined ? row.name : title(dto.name);
      const duplicate = await db.classTopic.findUnique({
        where: { classId_subjectId_name: { classId: row.classId, subjectId: row.subjectId, name } },
      });
      if (duplicate && duplicate.id !== id) throw new ConflictException('Tên chủ đề đã tồn tại');
      await db.classTopic.update({
        where: { id },
        data: {
          name,
          description: dto.description?.trim() ?? row.description,
          keyword: normalizeSearchKeyword(name, dto.description ?? row.description),
          ...windows(dto, existingWindow(row)),
        },
      });
      if (dto.sortOrder !== undefined) {
        const rows = await db.classTopic.findMany({
          where: { classId: row.classId, subjectId: row.subjectId, ...live },
          orderBy: [{ sortOrder: 'asc' }, { id: 'asc' }],
        });
        await this.arrange(
          db,
          'topic',
          row.classId,
          this.moved(rows, id, dto.sortOrder),
          row.subjectId,
        );
      }
      return db.classTopic.findUniqueOrThrow({ where: { id } });
    });
  }

  async setTopicStatus(actor: Actor, id: string, dto: ContentLifecycleDto) {
    return this.atomic(async (db) => {
      const row = await this.topic(actor, id, db);
      if (dto.status === 'ARCHIVED') {
        const lessons = await db.lesson.findMany({ where: { topicId: id }, select: { id: true } });
        await assertLessonActivitiesArchivable(db, lessons.map((lesson) => lesson.id));
      }
      return db.classTopic.update({ where: { id }, data: this.lifecycle(row, dto, true) });
    });
  }

  async deleteTopic(actor: Actor, id: string) {
    return this.atomic(async (db) => {
      const row = await this.topic(actor, id, db);
      this.assertDeletable(row, true);
      const children = await db.lesson.findMany({
        where: { topicId: id },
        include: { resources: true },
      });
      if (
        children.some(
          (l) =>
            l.publishedAt ||
            l.status !== 'DRAFT' ||
            l.resources.some((r) => r.publishedAt || r.status !== 'DRAFT'),
        )
      )
        throw new ConflictException('Chủ đề có nội dung đã sử dụng. Hãy lưu trữ');
      if (
        await db.assignment.findFirst({
          where: {
            lessonId: { in: children.map((child) => child.id) },
            OR: [{ publishedAt: { not: null } }, { submissions: { some: {} } }],
          },
        })
      )
        throw new ConflictException('Chủ đề có bài tập đã sử dụng. Hãy lưu trữ');
      return db.classTopic.update({ where: { id }, data: { deletedAt: new Date() } });
    });
  }

  async reorderTopics(actor: Actor, classId: string, subjectId: string, ids: string[]) {
    return this.atomic(async (db) => {
      await this.context(actor, classId, subjectId, db);
      await this.lockContext(db, classId);
      return this.arrange(db, 'topic', classId, ids, subjectId);
    });
  }

  async createLesson(actor: Actor, topicId: string, dto: CreateLessonDto) {
    return this.atomic(async (db) => {
      const parent = await this.topic(actor, topicId, db);
      if (topicStatus(parent) === 'ARCHIVED')
        throw new ConflictException('Khôi phục chủ đề trước khi thêm bài học');
      if (!parent.status) {
        const legacy = await db.learningMaterial.findFirst({
          where: { OR: [{ topicId }, { assignments: { some: { topicId } } }] },
          select: { id: true },
        });
        if (legacy) await this.ensureDefaultLesson(actor, topicId, db);
      }
      await db.classTopic.update({
        where: { id: topicId },
        data: { contentRevision: (parent.contentRevision ?? 0) + 1 },
      });
      const row = await db.lesson.create({
        data: {
          topicId,
          title: title(dto.title),
          description: dto.description?.trim() ?? '',
          content: dto.content ?? '',
          status: 'DRAFT',
          createdBy: identity(actor).id,
          requiredForCompletion: dto.requiredForCompletion ?? true,
          ...windows(dto),
        },
      });
      const rows = await db.lesson.findMany({
        where: { topicId, ...live },
        orderBy: [{ sortOrder: 'asc' }, { id: 'asc' }],
      });
      await this.arrange(db, 'lesson', topicId, this.moved(rows, row.id, dto.sortOrder));
      return db.lesson.findUniqueOrThrow({ where: { id: row.id } });
    });
  }

  async updateLesson(actor: Actor, id: string, dto: UpdateLessonDto) {
    return this.atomic(async (db) => {
      const row = await this.lesson(actor, id, db);
      await db.classTopic.update({
        where: { id: row.topicId },
        data: { contentRevision: { increment: 1 } },
      });
      await db.lesson.update({
        where: { id },
        data: {
          ...(dto.title === undefined ? {} : { title: title(dto.title) }),
          ...(dto.description === undefined ? {} : { description: dto.description.trim() }),
          ...(dto.content === undefined ? {} : { content: dto.content }),
          ...(dto.requiredForCompletion === undefined ? {} : { requiredForCompletion: dto.requiredForCompletion }),
          ...windows(dto, existingWindow(row)),
        },
      });
      if (dto.sortOrder !== undefined) {
        const rows = await db.lesson.findMany({
          where: { topicId: row.topicId, ...live },
          orderBy: [{ sortOrder: 'asc' }, { id: 'asc' }],
        });
        await this.arrange(db, 'lesson', row.topicId, this.moved(rows, id, dto.sortOrder));
      }
      return db.lesson.findUniqueOrThrow({ where: { id } });
    });
  }

  async setLessonStatus(actor: Actor, id: string, dto: ContentLifecycleDto) {
    return this.atomic(async (db) => {
      const row = await this.lesson(actor, id, db);
      if (dto.status === 'ARCHIVED') await assertLessonActivitiesArchivable(db, [id]);
      await db.classTopic.update({
        where: { id: row.topicId },
        data: { contentRevision: { increment: 1 } },
      });
      return db.lesson.update({ where: { id }, data: this.lifecycle(row, dto) });
    });
  }

  async deleteLesson(actor: Actor, id: string) {
    return this.atomic(async (db) => {
      const row = await this.lesson(actor, id, db);
      this.assertDeletable(row);
      await db.classTopic.update({
        where: { id: row.topicId },
        data: { contentRevision: { increment: 1 } },
      });
      const resources = await db.lessonResource.findMany({ where: { lessonId: id } });
      if (resources.some((r) => r.publishedAt || r.status !== 'DRAFT'))
        throw new ConflictException('Bài học có tài nguyên đã sử dụng. Hãy lưu trữ');
      if (
        await db.assignment.findFirst({
          where: {
            lessonId: id,
            OR: [{ publishedAt: { not: null } }, { submissions: { some: {} } }],
          },
        })
      )
        throw new ConflictException('Bài học có bài tập đã sử dụng. Hãy lưu trữ');
      return db.lesson.update({ where: { id }, data: { deletedAt: new Date() } });
    });
  }

  async reorderLessons(actor: Actor, topicId: string, ids: string[]) {
    return this.atomic(async (db) => {
      await this.topic(actor, topicId, db);
      if (ids.includes(legacyLessonId(topicId))) await this.ensureDefaultLesson(actor, topicId, db);
      await db.classTopic.update({
        where: { id: topicId },
        data: { contentRevision: { increment: 1 } },
      });
      return this.arrange(db, 'lesson', topicId, ids);
    });
  }

  private async ensureDefaultLesson(actor: Actor, topicId: string, db: Db) {
    const topic = await this.topic(actor, topicId, db);
    const id = legacyLessonId(topicId);
    const legacy = !topic.status;
    const lesson = await db.lesson.upsert({
      where: { id },
      update: {},
      create: {
        id,
        topicId,
        title: 'Nội dung',
        status: legacy ? 'PUBLISHED' : 'DRAFT',
        publishedAt: legacy ? topic.createdAt : null,
        createdBy: topic.teacherId,
        sortOrder: 0,
      },
    });
    if (lesson.deletedAt || lesson.status === 'ARCHIVED')
      throw new ConflictException('Bài mặc định đã lưu trữ. Hãy chọn bài học khác');
    const materials = await db.learningMaterial.findMany({
      where: { OR: [{ topicId }, { assignments: { some: { topicId } } }] },
    });
    for (const material of materials) {
      const exists = await db.lessonResource.findFirst({
        where: { materialId: material.id, lesson: { topicId } },
      });
      if (!exists)
        await db.lessonResource.upsert({
          where: { id: legacyResourceId(topicId, material.id) },
          update: {},
          create: {
            id: legacyResourceId(topicId, material.id),
            lessonId: id,
            materialId: material.id,
            title: material.originalName,
            type: resourceType(material.mimeType),
            status: 'PUBLISHED',
            publishedAt: material.createdAt,
            createdBy: material.teacherId ?? topic.teacherId,
          },
        });
    }
    return lesson;
  }

  private async material(actor: Actor, id: string, ready = true, db: Db = this.prisma) {
    const material = await db.learningMaterial.findFirst({
      where: { id, ...live, ...(ready ? { status: 'READY' } : {}) },
      include: {
        lessonResources: { include: { lesson: { include: { topic: true } } } },
        assignments: { include: { topic: true } },
        topic: true,
      },
    });
    if (!material || material.purpose === 'STUDY_COACH')
      throw new NotFoundException('Không tìm thấy tài liệu');
    const user = identity(actor);
    if (user.role === 'ADMIN') return material;
    const topics = [
      ...material.lessonResources.map((r) => r.lesson.topic),
      ...material.assignments.map((a) => a.topic),
      ...(material.topic ? [material.topic] : []),
    ].filter((t) => !t.deletedAt && !t.courseOfferingId);
    if (!topics.length && material.teacherId === user.id) return material;
    for (const t of topics) {
      try {
        await this.context(actor, t.classId, t.subjectId, db);
        return material;
      } catch (error) {
        if (!(error instanceof NotFoundException)) throw error;
      }
    }
    throw new NotFoundException('Không tìm thấy tài liệu trong phạm vi phụ trách');
  }

  async addResource(actor: Actor, lessonId: string, dto: CreateLessonResourceDto) {
    return this.atomic(async (db) => {
      const parent = await this.lesson(actor, lessonId, db);
      if (parent.status === 'ARCHIVED' || topicStatus(parent.topic) === 'ARCHIVED')
        throw new ConflictException('Khôi phục nội dung trước khi thêm tài nguyên');
      if (dto.type === 'LINK') {
        if (!dto.linkUrl || dto.materialId)
          throw new BadRequestException('Liên kết cần URL và không được gắn file');
        const url = new URL(dto.linkUrl);
        if (url.protocol !== 'https:' || url.username || url.password)
          throw new BadRequestException('URL không hợp lệ');
      } else {
        if (!dto.materialId || dto.linkUrl)
          throw new BadRequestException('Tài nguyên file cần materialId');
        const material = await this.material(actor, dto.materialId, true, db);
        if (dto.type !== 'FILE' && dto.type !== resourceType(material.mimeType))
          throw new BadRequestException('Loại tài nguyên không phù hợp với file');
        const existing = await db.lessonResource.findFirst({
          where: { lessonId, materialId: dto.materialId, ...live },
        });
        if (existing) throw new ConflictException('File đã có trong bài học');
      }
      await db.lesson.update({ where: { id: lessonId }, data: { revision: { increment: 1 } } });
      const row = await db.lessonResource.create({
        data: {
          lessonId,
          title: title(dto.title, 1),
          description: dto.description?.trim() ?? '',
          type: dto.type,
          materialId: dto.materialId,
          linkUrl: dto.linkUrl,
          status: 'DRAFT',
          createdBy: identity(actor).id,
          requiredForCompletion: dto.requiredForCompletion ?? true,
          ...windows(dto),
        },
      });
      const rows = await db.lessonResource.findMany({
        where: { lessonId, ...live },
        orderBy: [{ sortOrder: 'asc' }, { id: 'asc' }],
      });
      await this.arrange(db, 'resource', lessonId, this.moved(rows, row.id, dto.sortOrder));
      return db.lessonResource.findUniqueOrThrow({ where: { id: row.id } });
    });
  }

  private async resource(actor: Actor, id: string, db: Db = this.prisma) {
    let row = await db.lessonResource.findFirst({
      where: { id, ...live },
      include: { material: true },
    });
    if (!row) {
      const topics = await db.classTopic.findMany({
        where: live,
        include: { materials: true, materialAssignments: { include: { material: true } } },
      });
      const legacy = topics.find((t) =>
        [...t.materials, ...t.materialAssignments.map((a) => a.material)].some(
          (m) => legacyResourceId(t.id, m.id) === id,
        ),
      );
      if (legacy) {
        await this.ensureDefaultLesson(actor, legacy.id, db);
        row = await db.lessonResource.findFirst({
          where: { id, ...live },
          include: { material: true },
        });
      }
    }
    if (!row) throw new NotFoundException('Không tìm thấy tài nguyên');
    await this.lesson(actor, row.lessonId, db);
    return row;
  }

  async updateResource(actor: Actor, id: string, dto: UpdateLessonResourceDto) {
    return this.atomic(async (db) => {
      const row = await this.resource(actor, id, db);
      if (dto.sortOrder !== undefined)
        throw new BadRequestException('Sử dụng chức năng sắp xếp tài nguyên');
      if (row.status === 'PUBLISHED' && (dto.requiredForCompletion !== undefined &&
        dto.requiredForCompletion !== row.requiredForCompletion || dto.availableFrom !== undefined ||
        dto.availableUntil !== undefined))
        await db.lesson.update({ where: { id: row.lessonId }, data: { requirementRevision: { increment: 1 } } });
      return db.lessonResource.update({ where: { id }, data: {
        ...(dto.title === undefined ? {} : { title: title(dto.title, 1) }),
        ...(dto.description === undefined ? {} : { description: dto.description.trim() }),
        ...(dto.requiredForCompletion === undefined ? {} : { requiredForCompletion: dto.requiredForCompletion }),
        ...windows(dto, existingWindow(row)),
      } });
    });
  }

  async setResourceStatus(actor: Actor, id: string, dto: ContentLifecycleDto) {
    return this.atomic(async (db) => {
      const row = await this.resource(actor, id, db);
      const parent = await this.lesson(actor, row.lessonId, db);
      await db.classTopic.update({
        where: { id: parent.topicId },
        data: { contentRevision: { increment: 1 } },
      });
      await db.lesson.update({ where: { id: row.lessonId }, data: {
        revision: { increment: 1 },
        ...(row.status !== dto.status && row.requiredForCompletion !== false
          ? { requirementRevision: { increment: 1 } } : {}),
      } });
      if (
        dto.status === 'PUBLISHED' &&
        row.type !== 'LINK' &&
        (!row.material || row.material.deletedAt || row.material.status !== 'READY')
      )
        throw new ConflictException('Tài liệu chưa tải lên hoàn tất');
      return db.lessonResource.update({ where: { id }, data: this.lifecycle(row, dto) });
    });
  }

  // One teacher action may reveal the selected file and its two containers, but
  // must never reveal another lesson, file, assignment, or exam by accident.
  async showResourceToStudents(actor: Actor, id: string) {
    return this.atomic(async (db) => {
      const row = await this.resource(actor, id, db);
      const lesson = await this.lesson(actor, row.lessonId, db);
      const topic = lesson.topic;
      if (row.status === 'ARCHIVED' || lesson.status === 'ARCHIVED' || topicStatus(topic) === 'ARCHIVED')
        throw new ConflictException('Hãy dùng lại mục đã lưu trữ trước khi cho học sinh xem');
      if (row.type !== 'LINK' && (!row.material || row.material.deletedAt || row.material.status !== 'READY'))
        throw new ConflictException('Tài liệu chưa tải lên hoàn tất');
      if (row.type !== 'LINK' && row.material) {
        try {
          await this.storage.getObjectMetadata(row.material.s3Key);
          await this.storage.assertObjectPrivate(row.material.s3Key);
        } catch {
          throw new ConflictException('Chưa xác minh được file gốc hoặc quyền riêng tư của file. Tài liệu vẫn được giữ riêng tư.');
        }
      }

      if (topicStatus(topic) !== 'PUBLISHED') {
        const [otherLesson, legacyMaterial] = await Promise.all([
          db.lesson.findFirst({ where: { topicId: topic.id, id: { not: lesson.id }, status: 'PUBLISHED', ...live }, select: { id: true } }),
          db.learningMaterial.findFirst({ where: { AND: [live, { OR: [{ topicId: topic.id }, { assignments: { some: { topicId: topic.id } } }] }], ...(row.materialId ? { id: { not: row.materialId } } : {}), status: 'READY' }, select: { id: true } }),
        ]);
        if (otherLesson || legacyMaterial)
          throw new ConflictException('Chủ đề có nội dung khác đang sẵn sàng hiển thị. Hãy kiểm tra và bật chủ đề riêng trước.');
      }
      if (lesson.status !== 'PUBLISHED' || topicStatus(topic) !== 'PUBLISHED') {
        if (lesson.status !== 'PUBLISHED' && (lesson.content.trim() || lesson.description.trim()))
          throw new ConflictException('Bài học có nội dung riêng. Hãy kiểm tra và bật bài học trước khi chia sẻ tài liệu.');
        const [otherResource, assignment, exam] = await Promise.all([
          db.lessonResource.findFirst({ where: { lessonId: lesson.id, id: { not: id }, status: 'PUBLISHED', ...live }, select: { id: true } }),
          db.assignment.findFirst({ where: { lessonId: lesson.id, status: 'PUBLISHED', ...live }, select: { id: true } }),
          db.exam.findFirst({ where: { lessonId: lesson.id, published: true, ...live }, select: { id: true } }),
        ]);
        if (otherResource || assignment || exam)
          throw new ConflictException('Bài học có nội dung khác đang sẵn sàng hiển thị. Hãy kiểm tra và bật bài học riêng trước.');
      }
      const openTopic = topicStatus(topic) !== 'PUBLISHED';
      const openLesson = lesson.status !== 'PUBLISHED';
      const openResource = row.status !== 'PUBLISHED';
      if (!openTopic && !openLesson && !openResource) return row;
      await db.classTopic.update({ where: { id: topic.id }, data: {
        ...(openTopic ? this.lifecycle(topic, { status: 'PUBLISHED' }, true) : {}),
        contentRevision: { increment: 1 },
      } });
      await db.lesson.update({ where: { id: lesson.id }, data: {
        ...(openLesson ? this.lifecycle(lesson, { status: 'PUBLISHED' }) : {}),
        revision: { increment: 1 },
        ...(openResource && row.requiredForCompletion !== false ? { requirementRevision: { increment: 1 } } : {}),
      } });
      if (!openResource) return row;
      return db.lessonResource.update({ where: { id }, data: this.lifecycle(row, { status: 'PUBLISHED' }) });
    });
  }

  async deleteResource(actor: Actor, id: string) {
    return this.atomic(async (db) => {
      const row = await this.resource(actor, id, db);
      this.assertDeletable(row);
      return db.lessonResource.update({ where: { id }, data: { deletedAt: new Date() } });
    });
  }

  async reorderResources(actor: Actor, lessonId: string, ids: string[]) {
    return this.atomic(async (db) => {
      await this.lesson(actor, lessonId, db);
      await db.lesson.update({ where: { id: lessonId }, data: { revision: { increment: 1 } } });
      return this.arrange(db, 'resource', lessonId, ids);
    });
  }

  private project(row: TopicTree, student: boolean, now = new Date()) {
    const represented = new Set(row.lessons.flatMap((l) => l.resources.map((r) => r.materialId)));
    const legacyMaterials = [
      ...row.materials,
      ...row.materialAssignments.map((a) => a.material),
    ].filter((m, i, all) => !represented.has(m.id) && all.findIndex((x) => x.id === m.id) === i);
    const defaultId = legacyLessonId(row.id);
    const legacyResources = legacyMaterials.map((material, sortOrder) => ({
      id: legacyResourceId(row.id, material.id),
      lessonId: defaultId,
      materialId: material.id,
      title: material.originalName,
      type: resourceType(material.mimeType),
      linkUrl: null,
      sortOrder,
      status: 'PUBLISHED' as const,
      publishedAt: material.createdAt,
      availableFrom: null,
      availableUntil: null,
      createdBy: material.teacherId ?? row.teacherId,
      createdAt: material.createdAt,
      updatedAt: material.updatedAt,
      deletedAt: null,
      material,
      legacy: true,
    }));
    const existingDefault = row.lessons.find((l) => l.id === defaultId);
    const allLessons = [
      ...row.lessons.map((l) => ({
        ...l,
        resources: l.id === defaultId ? [...l.resources, ...legacyResources] : l.resources,
        legacy: false,
      })),
      ...(!existingDefault && legacyResources.length
        ? [
            {
              id: defaultId,
              topicId: row.id,
              title: 'Nội dung',
              description: '',
              content: '',
              sortOrder: 0,
              status: 'PUBLISHED' as const,
              publishedAt: row.createdAt,
              availableFrom: null,
              availableUntil: null,
              createdBy: row.teacherId,
              createdAt: row.createdAt,
              updatedAt: row.updatedAt,
              deletedAt: null,
              revision: 0,
              resources: legacyResources,
              legacy: true,
            },
          ]
        : []),
    ];
    const lessons = allLessons
      .filter((l) => !l.deletedAt && (!student || isContentVisible(l, now)))
      .sort((a, b) => a.sortOrder - b.sortOrder || a.id.localeCompare(b.id))
      .map((l) => ({
        ...l,
        resources: l.resources
          .filter(
            (r) =>
              !r.deletedAt &&
              (!r.material || !r.material.deletedAt) &&
              (!student ||
                (isContentVisible(r, now) &&
                  (r.type === 'LINK' || r.material?.status === 'READY'))),
          )
          .map((r) => ({
            ...r,
            material: r.material ? (student ? safeMaterial(r.material) : r.material) : null,
          })),
      }));
    const {
      materials: _materials,
      materialAssignments: _assignments,
      lessons: _lessons,
      ...topic
    } = row;
    const materials = lessons
      .flatMap((l) => l.resources.flatMap((r) => (r.material ? [r.material] : [])))
      .filter((m, i, all) => all.findIndex((x) => x.id === m.id) === i);
    return { ...topic, createdBy: row.teacherId, status: topicStatus(row), lessons, materials };
  }

  private async studentContext(
    studentId: string,
    classId: string,
    subjectId: string,
    db: Db = this.prisma,
  ) {
    const [enrollment, assignment] = await Promise.all([
      db.classStudentEnrollment.findFirst({
        where: { studentId, classId, isActive: true, ...live },
        select: { joinedAt: true },
      }),
      db.subjectTeacherAssignment.findFirst({
        where: {
          classId,
          subjectId,
          isActive: true,
          ...live,
          schoolClass: { isActive: true, ...live },
          subject: { isActive: true, ...live },
        },
        include: {
          teacher: {
            select: {
              id: true,
              fullName: true,
              accountName: true,
              email: true,
              avatarUrl: true,
              status: true,
            },
          },
          subject: {
            select: { id: true, code: true, name: true, vietnameseName: true, description: true },
          },
          schoolClass: { select: { id: true, code: true, name: true, academicYearId: true } },
        },
      }),
    ]);
    if (!enrollment || !assignment)
      throw new NotFoundException('Không tìm thấy môn học trong lớp của học sinh');
    return { enrollment, assignment };
  }

  async studentTopics(studentId: string, classId: string, subjectId: string) {
    await this.studentContext(studentId, classId, subjectId);
    const now = new Date();
    const rows = await this.prisma.classTopic.findMany({
      where: { classId, subjectId, AND: [live,
        { OR: [{ courseOfferingId: null }, { courseOfferingId: { isSet: false } }] }] },
      include: treeInclude,
      orderBy: [{ sortOrder: 'asc' }, { id: 'asc' }],
    });
    return rows
      .filter((t) => isContentVisible(t, now, true))
      .map((t) => this.project(t, true, now));
  }

  async studentCourse(studentId: string, classId: string, subjectId: string) {
    const { enrollment, assignment } = await this.studentContext(studentId, classId, subjectId);
    const [topics, academicYear, terms, studentCount] = await Promise.all([
      this.studentTopics(studentId, classId, subjectId),
      this.prisma.academicYear.findFirst({
        where: { id: assignment.schoolClass.academicYearId, ...live },
        select: { id: true, name: true, startsAt: true, endsAt: true, status: true },
      }),
      this.prisma.term.findMany({
        where: { academicYearId: assignment.schoolClass.academicYearId, ...live },
        orderBy: { displayOrder: 'asc' },
      }),
      this.prisma.classStudentEnrollment.count({ where: { classId, isActive: true, ...live } }),
    ]);
    return { ...assignment, enrollment, academicYear, terms, studentCount, topics };
  }

  async studentLesson(studentId: string, id: string) {
    const lesson = await this.prisma.lesson.findFirst({
      where: { id, ...live },
      include: { topic: true },
    });
    if (!lesson) throw new NotFoundException('Không tìm thấy bài học');
    const topics = await this.studentTopics(
      studentId,
      lesson.topic.classId,
      lesson.topic.subjectId,
    );
    const result = topics.flatMap((t) => t.lessons).find((l) => l.id === id);
    if (!result) throw new NotFoundException('Không tìm thấy bài học');
    return result;
  }

  private async accessFile(
    material: { s3Key: string; originalName: string; mimeType: string },
    preview: boolean,
  ) {
    try {
      await this.storage.getObjectMetadata(material.s3Key);
    } catch (error) {
      if (error instanceof Error && error.name === 'NotFound')
        throw new NotFoundException('File tài liệu không còn trên S3');
      throw error;
    }
    await this.storage.assertObjectPrivate(material.s3Key);
    const url = preview
      ? await this.storage.createPreviewUrl(
          material.s3Key,
          material.originalName,
          material.mimeType,
        )
      : await this.storage.createDownloadUrl(material.s3Key, material.originalName);
    return { url, expiresIn: preview ? 900 : 3600, kind: 'FILE' };
  }

  async studentResourceAccess(studentId: string, id: string, preview = true) {
    const resource = await this.prisma.lessonResource.findFirst({
      where: { id, ...live },
      include: { lesson: { include: { topic: true } }, material: true },
    });
    if (!resource) throw new NotFoundException('Không tìm thấy tài nguyên');
    const topics = await this.studentTopics(
      studentId,
      resource.lesson.topic.classId,
      resource.lesson.topic.subjectId,
    );
    if (
      !topics
        .flatMap((t) => t.lessons)
        .flatMap((l) => l.resources)
        .some((r) => r.id === id)
    )
      throw new NotFoundException('Không tìm thấy tài nguyên');
    if (resource.type === 'LINK') {
      const access = { url: resource.linkUrl!, expiresIn: 0, kind: 'LINK' };
      await this.progress?.recordResourceAccess(studentId, id);
      return access;
    }
    if (!resource.material) throw new NotFoundException('Không tìm thấy tài liệu');
    const access = await this.accessFile(resource.material, preview);
    await this.progress?.recordResourceAccess(studentId, id);
    return access;
  }

  async teacherResourceAccess(actor: Actor, id: string, preview = true) {
    const resource = await this.resource(actor, id);
    if (resource.type === 'LINK') return { url: resource.linkUrl!, expiresIn: 0, kind: 'LINK' };
    if (!resource.material || resource.material.deletedAt || resource.material.status !== 'READY')
      throw new NotFoundException('Tài liệu chưa sẵn sàng');
    return this.accessFile(resource.material, preview);
  }

  async studentMaterialAccess(studentId: string, materialId: string, preview: boolean) {
    const material = await this.prisma.learningMaterial.findFirst({
      where: { id: materialId, status: 'READY', ...live },
    });
    if (!material || material.purpose === 'STUDY_COACH')
      throw new NotFoundException('Không tìm thấy tài liệu');
    const courses = await this.prisma.subjectTeacherAssignment.findMany({
      where: {
        isActive: true,
        ...live,
        schoolClass: {
          isActive: true,
          ...live,
          studentEnrollments: { some: { studentId, isActive: true, ...live } },
        },
        subject: { isActive: true, ...live },
      },
      select: { classId: true, subjectId: true },
    });
    for (const course of courses) {
      const topics = await this.studentTopics(studentId, course.classId, course.subjectId);
      if (topics.some((t) => t.materials.some((m) => m.id === materialId)))
        return this.accessFile(material, preview);
    }
    throw new NotFoundException('Không tìm thấy tài liệu');
  }

  async materialAccess(actor: Actor, materialId: string, preview: boolean) {
    return this.accessFile(await this.material(actor, materialId), preview);
  }

  private validateUpload(dto: CreateMaterialUploadDto) {
    courseResourceFileType(dto.fileName, dto.contentType, dto.fileSize);
  }

  async uploadLibrary(actor: Actor, dto: CreateMaterialUploadDto) {
    const user = identity(actor);
    this.validateUpload(dto);
    await this.storage.assertPrivateCourseMaterialStorage(user.id);
    const key = this.storage.buildLibraryMaterialKey({
      teacherId: user.id,
      fileName: dto.fileName,
    });
    const uploadUrl = await this.storage.createUploadUrl(key, dto.contentType);
    const material = await this.prisma.learningMaterial.create({
      data: {
        teacherId: user.id,
        ownerId: user.id,
        ownerRole: user.role === 'ADMIN' ? 'ADMIN' : 'TEACHER',
        purpose: LearningMaterialPurpose.COURSE_MATERIAL,
        originalName: title(dto.fileName, 1),
        mimeType: dto.contentType,
        size: dto.fileSize,
        s3Key: key,
        keyword: normalizeSearchKeyword(dto.fileName, dto.contentType),
        status: 'PENDING',
      },
    });
    return { material, uploadUrl, method: 'PUT', expiresIn: 600 };
  }

  async uploadLesson(actor: Actor, lessonId: string, dto: CreateMaterialUploadDto) {
    const lesson = await this.lesson(actor, lessonId);
    if (lesson.status === 'ARCHIVED' || topicStatus(lesson.topic) === 'ARCHIVED')
      throw new ConflictException('Khôi phục nội dung trước khi tải file');
    const session = await this.uploadLibrary(actor, dto);
    const resource = await this.atomic(async (db) => {
      await db.lesson.update({ where: { id: lessonId }, data: { revision: { increment: 1 } } });
      const rows = await db.lessonResource.findMany({
        where: { lessonId, ...live },
        orderBy: [{ sortOrder: 'asc' }, { id: 'asc' }],
      });
      return db.lessonResource.create({
        data: {
          lessonId,
          materialId: session.material.id,
          title: session.material.originalName,
          type: resourceType(dto.contentType),
          createdBy: identity(actor).id,
          status: 'DRAFT',
          sortOrder: rows.length,
        },
      });
    });
    return { ...session, resource };
  }

  async uploadTopic(actor: Actor, topicId: string, dto: CreateMaterialUploadDto) {
    // Reject invalid file intents before materializing a virtual default lesson.
    this.validateUpload(dto);
    const lesson = await this.atomic((db) => this.ensureDefaultLesson(actor, topicId, db));
    return this.uploadLesson(actor, lesson.id, dto);
  }

  async confirmUpload(actor: Actor, materialId: string) {
    const material = await this.material(actor, materialId, false);
    if (material.status === LearningMaterialStatus.READY) return material;
    const metadata = await this.storage.getObjectMetadata(material.s3Key);
    if (metadata.size <= 0 || metadata.size !== material.size || metadata.contentType !== material.mimeType)
      throw new BadRequestException('File chưa tải lên hoàn tất');
    await this.storage.assertObjectPrivate(material.s3Key);
    const bytes = await this.storage.getObjectBuffer(material.s3Key);
    if (bytes.length !== metadata.size) throw new BadRequestException('Dung lượng file không khớp');
    verifyCourseResourceBytes(material.originalName, material.mimeType, bytes);
    return this.prisma.learningMaterial.update({
      where: { id: materialId },
      data: { status: LearningMaterialStatus.READY },
    });
  }

  async library(actor: Actor) {
    const user = identity(actor);
    const assignments = await this.prisma.subjectTeacherAssignment.findMany({
      where: { ...(user.role === 'ADMIN' ? {} : { teacherId: user.id }), isActive: true, ...live },
      select: { classId: true, subjectId: true },
    });
    const topics = await this.prisma.classTopic.findMany({
      where: {
        AND: [
          live,
          // Legacy dangling Subject references must not make the entire teacher library fail.
          { subject: { isActive: true, ...live } },
          { OR: [{ courseOfferingId: null }, { courseOfferingId: { isSet: false } }] },
          {
            OR: assignments.length
              ? assignments.map((a) => ({ classId: a.classId, subjectId: a.subjectId }))
              : [{ id: '000000000000000000000000' }],
          },
        ],
      },
      include: treeInclude,
    });
    const trees = topics.map((t) => this.project(t, false));
    const ids = trees.flatMap((t) => t.materials.map((m) => m.id));
    const materials = await this.prisma.learningMaterial.findMany({
      where: {
        AND: [
          live,
          { OR: [{ teacherId: user.id }, { id: { in: ids } }] },
          {
            OR: [
              { purpose: LearningMaterialPurpose.COURSE_MATERIAL },
              { purpose: null },
              { purpose: { isSet: false } },
            ],
          },
        ],
        status: 'READY',
      },
      orderBy: { createdAt: 'desc' },
    });
    const classes = await this.prisma.schoolClass.findMany({
      where: { id: { in: assignments.map((a) => a.classId) } },
      select: { id: true, name: true, code: true },
    });
    return materials.map((m) => ({
      ...m,
      keyword: normalizeSearchKeyword(
        m.originalName,
        m.mimeType,
        trees
          .filter((t) => t.materials.some((x) => x.id === m.id))
          .flatMap((t) => [
            t.name,
            t.description,
            t.subject.name,
            t.subject.vietnameseName,
            classes.find((c) => c.id === t.classId)?.name,
            t.lessons.flatMap((l) => [l.title, l.description]),
          ]),
      ),
      assignments: trees
        .filter((t) => t.materials.some((x) => x.id === m.id))
        .map((t) => ({ ...t, schoolClass: classes.find((c) => c.id === t.classId) })),
    }));
  }

  async bulkAssign(actor: Actor, dto: BulkAssignMaterialsDto) {
    return this.atomic(async (db) => {
      const materials = await Promise.all(
        [...new Set(dto.materialIds)].map((id) => this.material(actor, id, true, db)),
      );
      let assignedCount = 0;
      let skippedCount = 0;
      const resolved = [];
      for (const target of dto.targets) {
        await this.context(actor, target.classId, target.subjectId, db);
        if (target.topicId && target.topicName)
          throw new BadRequestException('Chỉ chọn một chủ đề');
        let topicId = target.topicId;
        if (!topicId && target.topicName) {
          const name = title(target.topicName);
          const existing = await db.classTopic.findUnique({
            where: {
              classId_subjectId_name: {
                classId: target.classId,
                subjectId: target.subjectId,
                name,
              },
            },
          });
          if (existing?.deletedAt) throw new ConflictException('Chủ đề đã xóa. Hãy dùng tên khác');
          if (existing) topicId = existing.id;
          else {
            await this.lockContext(db, target.classId);
            const created = await db.classTopic.create({
              data: {
                classId: target.classId,
                subjectId: target.subjectId,
                teacherId: identity(actor).id,
                name,
                status: 'DRAFT',
              },
            });
            topicId = created.id;
            const rows = await db.classTopic.findMany({
              where: { classId: target.classId, subjectId: target.subjectId, ...live },
              orderBy: [{ sortOrder: 'asc' }, { id: 'asc' }],
            });
            await this.arrange(
              db,
              'topic',
              target.classId,
              this.moved(rows, created.id),
              target.subjectId,
            );
          }
        }
        const lesson = target.lessonId
          ? await this.lesson(actor, target.lessonId, db)
          : topicId
            ? await this.ensureDefaultLesson(actor, topicId, db)
            : null;
        if (!lesson) throw new BadRequestException('Chọn chủ đề và bài học');
        const topic = await this.topic(actor, lesson.topicId, db);
        if (
          topic.classId !== target.classId ||
          topic.subjectId !== target.subjectId ||
          (topicId && topicId !== lesson.topicId)
        )
          throw new BadRequestException('Bài học không thuộc lớp/môn/chủ đề');
        if (lesson.status === 'ARCHIVED' || topicStatus(topic) === 'ARCHIVED')
          throw new ConflictException('Nội dung đã lưu trữ');
        resolved.push({ lesson, topic });
      }
      for (const { lesson } of resolved) {
        await db.lesson.update({ where: { id: lesson.id }, data: { revision: { increment: 1 } } });
        const rows = await db.lessonResource.findMany({
          where: { lessonId: lesson.id },
          orderBy: { sortOrder: 'asc' },
        });
        for (const material of materials) {
          if (rows.some((r) => r.materialId === material.id && !r.deletedAt)) {
            skippedCount++;
            continue;
          }
          const resource = await db.lessonResource.create({
            data: {
              lessonId: lesson.id,
              materialId: material.id,
              title: material.originalName,
              type: resourceType(material.mimeType),
              createdBy: identity(actor).id,
              status: 'DRAFT',
              sortOrder: rows.length,
            },
          });
          rows.push(resource);
          assignedCount++;
        }
      }
      return {
        assignedCount,
        skippedCount,
        materialCount: materials.length,
        topicCount: new Set(resolved.map((r) => r.topic.id)).size,
      };
    });
  }

  async removeFromTopic(actor: Actor, topicId: string, materialId: string) {
    await this.atomic(async (db) => {
      await this.ensureDefaultLesson(actor, topicId, db);
      // Preserve placement IDs and source files; legacy link remains but projection suppresses it.
      await db.lessonResource.updateMany({
        where: { materialId, lesson: { topicId } },
        data: { status: 'ARCHIVED' },
      });
    });
    return { topicId, materialId };
  }

  async deleteMaterial(actor: Actor, materialId: string) {
    const material = await this.material(actor, materialId, false);
    if (material.teacherId !== identity(actor).id && identity(actor).role !== 'ADMIN')
      throw new ForbiddenException('Chỉ người tải lên được xóa file khỏi thư viện');
    if (material.topicId || material.assignments.length || material.lessonResources.length)
      throw new ConflictException(
        'File có lịch sử sử dụng. Hãy lưu trữ tài nguyên trong từng bài học',
      );
    return this.prisma.learningMaterial.update({
      where: { id: materialId },
      data: { deletedAt: new Date() },
    });
  }
}
