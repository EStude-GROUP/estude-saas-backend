import { BadRequestException, ConflictException, ForbiddenException, NotFoundException } from '@nestjs/common';
import { Prisma } from '@prisma/client';
import { UserRole } from '../../../../common/enums/user-role.enum';
import { UserStatus } from '../../../../common/enums/user-status.enum';
import { PrismaService } from '../../../../database/prisma.service';
import { S3StorageService } from '../../../academic-data/infrastructure/s3-storage.service';
import { ClassChatService } from './class-chat.service';

const user = {
  id: '66c9f848f3512d670b292001',
  sessionId: '66c9f848f3512d670b292002',
  accountName: 'teacher01',
  role: UserRole.TEACHER,
  status: UserStatus.ACTIVE,
};
const classId = '66c9f848f3512d670b292003';

describe('ClassChatService', () => {
  const teacherFindFirst = jest.fn();
  const studentFindFirst = jest.fn();
  const subjectTeacherFindFirst = jest.fn();
  const createMessage = jest.fn();
  const getObjectMetadata = jest.fn();
  const findMessage = jest.fn();
  const findMessages = jest.fn<Promise<Array<{ id: string }>>, [Prisma.ClassChatMessageFindManyArgs]>();
  const findAttachment = jest.fn();
  const createPreviewUrl = jest.fn();
  const createDownloadUrl = jest.fn();
  const prisma = {
    classTeacherAssignment: { findFirst: teacherFindFirst },
    subjectTeacherAssignment: { findFirst: subjectTeacherFindFirst },
    classStudentEnrollment: { findFirst: studentFindFirst },
    classChatMessage: { create: createMessage, findMany: findMessages, findUnique: findMessage },
    classChatAttachment: { findUnique: findAttachment },
  } as unknown as PrismaService;
  const storage = { getObjectMetadata, createPreviewUrl, createDownloadUrl, buildClassChatAttachmentKey: jest.fn(), createUploadUrl: jest.fn() } as unknown as S3StorageService;
  const service = new ClassChatService(prisma, storage);

  beforeEach(() => {
    jest.resetAllMocks();
    teacherFindFirst.mockResolvedValue({ id: 'assignment' });
    findMessage.mockResolvedValue(null);
  });

  it('cho phép giáo viên được phân công tham gia kênh của lớp', async () => {
    teacherFindFirst.mockResolvedValue({ id: 'assignment' });

    await expect(service.requireParticipant(user, classId)).resolves.toBeUndefined();
  });

  it('từ chối người không thuộc lớp', async () => {
    teacherFindFirst.mockResolvedValue(null);

    await expect(service.requireParticipant(user, classId)).rejects.toBeInstanceOf(ForbiddenException);
  });

  it('chỉ lưu tin nhắn khi tệp đã tải đúng vào vùng S3 của người gửi', async () => {
    teacherFindFirst.mockResolvedValue({ id: 'assignment' });
    getObjectMetadata.mockResolvedValue({ size: 1024, contentType: 'application/pdf' });
    createMessage.mockResolvedValue({ id: 'message', content: '', attachments: [] });

    await service.sendMessage(user, classId, {
      attachments: [{ fileName: 'bai-tap.pdf', contentType: 'application/pdf', size: 1024, s3Key: `class-chat/${classId}/${user.id}/file.pdf` }],
    });

    expect(createMessage).toHaveBeenCalledWith(expect.objectContaining({
      // Jest's asymmetric matcher is intentionally untyped here.
      // eslint-disable-next-line @typescript-eslint/no-unsafe-assignment
      data: expect.objectContaining({ classId, senderId: user.id }),
    }));
  });

  it('cho phép học sinh đang thuộc lớp', async () => {
    studentFindFirst.mockResolvedValue({ id: 'enrollment' });
    await expect(service.requireParticipant({ ...user, role: UserRole.STUDENT }, classId)).resolves.toBeUndefined();
    expect(teacherFindFirst).not.toHaveBeenCalled();
  });

  it('từ chối ID lớp và ID tệp sai định dạng trước khi truy vấn DB', async () => {
    await expect(service.requireParticipant(user, 'invalid')).rejects.toBeInstanceOf(BadRequestException);
    await expect(service.getAttachmentUrl(user, 'invalid', false)).rejects.toBeInstanceOf(BadRequestException);
    expect(teacherFindFirst).not.toHaveBeenCalled();
    expect(findAttachment).not.toHaveBeenCalled();
  });

  it.each([
    {}, { content: '   ' }, { content: 42 }, { content: 'a'.repeat(2001) },
    { content: 'hello', clientMessageId: 'invalid' }, { attachments: {} },
    { attachments: Array.from({ length: 6 }, () => ({})) },
  ])('từ chối tin nhắn không hợp lệ: %j', async (input) => {
    await expect(service.sendMessage(user, classId, input)).rejects.toBeInstanceOf(BadRequestException);
    expect(createMessage).not.toHaveBeenCalled();
  });

  const attachment = { fileName: 'test.pdf', contentType: 'application/pdf', size: 1024, s3Key: `class-chat/${classId}/${user.id}/test.pdf` };
  const id = '66c9f848f3512d670b292004';
  const saved = {
    id, classId, senderId: user.id, deletedAt: null, content: 'hello',
    attachments: [{ originalName: attachment.fileName, mimeType: attachment.contentType, size: attachment.size, s3Key: attachment.s3Key }],
  };

  it('trả lại tin đã lưu khi gửi lại cùng mã, không kiểm tra hoặc tải lại S3', async () => {
    findMessage.mockResolvedValue(saved);
    await expect(service.sendMessage(user, classId, { clientMessageId: id, content: 'hello', attachments: [attachment] })).resolves.toEqual(saved);
    expect(createMessage).not.toHaveBeenCalled();
    expect(getObjectMetadata).not.toHaveBeenCalled();
  });

  it('xử lý hai lần gửi đồng thời có cùng mã', async () => {
    findMessage.mockResolvedValueOnce(null).mockResolvedValueOnce(saved);
    getObjectMetadata.mockResolvedValue({ size: 1024, contentType: 'application/pdf' });
    createMessage.mockRejectedValue(new Prisma.PrismaClientKnownRequestError('duplicate', { code: 'P2002', clientVersion: 'test' }));
    await expect(service.sendMessage(user, classId, { clientMessageId: id, content: 'hello', attachments: [attachment] })).resolves.toEqual(saved);
  });

  it.each([
    { content: 'changed' }, { senderId: 'another-user' }, { classId: 'another-class' },
    { deletedAt: new Date() }, { attachments: [] },
  ])('không dùng lại mã tin cho nội dung/người/lớp khác: %j', async (change) => {
    findMessage.mockResolvedValue({ ...saved, ...change });
    await expect(service.sendMessage(user, classId, { clientMessageId: id, content: 'hello', attachments: [attachment] })).rejects.toBeInstanceOf(ConflictException);
    expect(createMessage).not.toHaveBeenCalled();
  });

  it('không cho đính kèm tệp thuộc người khác', async () => {
    await expect(service.sendMessage(user, classId, { attachments: [{ ...attachment, s3Key: `class-chat/${classId}/other/test.pdf` }] })).rejects.toBeInstanceOf(ForbiddenException);
    expect(getObjectMetadata).not.toHaveBeenCalled();
  });

  it.each([
    { size: 0, contentType: 'application/pdf' },
    { size: 2000, contentType: 'application/pdf' },
    { size: 1024, contentType: 'text/html' },
  ])('kiểm tra kích thước và MIME thật của tệp: %j', async (metadata) => {
    getObjectMetadata.mockResolvedValue(metadata);
    await expect(service.sendMessage(user, classId, { attachments: [attachment] })).rejects.toBeInstanceOf(BadRequestException);
    expect(createMessage).not.toHaveBeenCalled();
  });

  it('từ chối khóa S3 trùng trong một tin nhắn', async () => {
    await expect(service.sendMessage(user, classId, { attachments: [attachment, attachment] })).rejects.toBeInstanceOf(BadRequestException);
  });

  it('không bỏ qua loại tệp bị chặn bằng payload socket', async () => {
    await expect(service.sendMessage(user, classId, { attachments: [{ ...attachment, contentType: 'application/x-sh' }] })).rejects.toBeInstanceOf(BadRequestException);
  });

  it('không truy cập tệp của tin nhắn đã xóa', async () => {
    findAttachment.mockResolvedValue({ message: { classId, deletedAt: new Date() } });
    await expect(service.getAttachmentUrl(user, id, true)).rejects.toBeInstanceOf(NotFoundException);
  });

  it('SVG được tải xuống thay vì hiển thị nội tuyến', async () => {
    findAttachment.mockResolvedValue({ s3Key: 'key', originalName: 'image.svg', mimeType: 'image/svg+xml', message: { classId, deletedAt: null } });
    createDownloadUrl.mockResolvedValue('download-url');
    await expect(service.getAttachmentUrl(user, id, true)).resolves.toEqual({ url: 'download-url', isPreview: false });
    expect(createPreviewUrl).not.toHaveBeenCalled();
  });

  it('phân trang tin cũ dùng cả thời gian và ID khi nhiều tin cùng thời điểm', async () => {
    const before = '2026-09-08T01:00:00.000Z';
    findMessages.mockResolvedValue([{ id: 'newer' }, { id: 'older' }]);
    await expect(service.listMessages(user, classId, { before, beforeId: id })).resolves.toEqual([{ id: 'older' }, { id: 'newer' }]);
    expect(findMessages.mock.calls[0][0]).toMatchObject({
      where: { AND: [{ OR: [{ deletedAt: null }, { deletedAt: { isSet: false } }] }, { OR: [{ createdAt: { lt: new Date(before) } }, { createdAt: new Date(before), id: { lt: id } }] }] },
      orderBy: [{ createdAt: 'desc' }, { id: 'desc' }],
    });
  });

  it('tải bù tin mới theo thứ tự tăng dần để không bỏ sót khi có hơn một trang', async () => {
    const after = '2026-09-08T01:00:00.000Z';
    findMessages.mockResolvedValue([{ id: 'first' }, { id: 'last' }]);
    await expect(service.listMessages(user, classId, { after, afterId: id, limit: 100 })).resolves.toEqual([{ id: 'first' }, { id: 'last' }]);
    expect(findMessages.mock.calls[0][0]).toMatchObject({
      where: { AND: [{ OR: [{ deletedAt: null }, { deletedAt: { isSet: false } }] }, { OR: [{ createdAt: { gt: new Date(after) } }, { createdAt: new Date(after), id: { gt: id } }] }] },
      orderBy: [{ createdAt: 'asc' }, { id: 'asc' }], take: 100,
    });
  });

  it.each([{ before: 'invalid' }, { beforeId: id }, { afterId: id }, { before: '2026-01-01', after: '2026-01-02' }])('từ chối cursor sai: %j', async (query) => {
    await expect(service.listMessages(user, classId, query)).rejects.toBeInstanceOf(BadRequestException);
    expect(findMessages).not.toHaveBeenCalled();
  });

  it('cho phép giáo viên bộ môn dù không phải giáo viên chủ nhiệm', async () => {
    teacherFindFirst.mockResolvedValue(null);
    subjectTeacherFindFirst.mockResolvedValue({ id: 'subject-assignment' });
    await expect(service.requireParticipant(user, classId)).resolves.toBeUndefined();
    expect(subjectTeacherFindFirst).toHaveBeenCalled();
  });

});
