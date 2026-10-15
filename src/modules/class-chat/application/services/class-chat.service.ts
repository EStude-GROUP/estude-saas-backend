import { BadRequestException, ConflictException, ForbiddenException, Injectable, NotFoundException } from '@nestjs/common';
import { Prisma } from '@prisma/client';
import { UserRole } from '../../../../common/enums/user-role.enum';
import { AuthenticatedUser } from '../../../../common/interfaces/authenticated-user.interface';
import { PrismaService } from '../../../../database/prisma.service';
import { S3StorageService } from '../../../academic-data/infrastructure/s3-storage.service';
import { CreateClassChatUploadUrlDto, ListClassChatMessagesDto } from '../dto/class-chat.dto';

const MAX_MESSAGE_LENGTH = 2_000;
const MAX_ATTACHMENTS = 5;
const messageInclude = { sender: { select: { id: true, fullName: true, accountName: true, avatarUrl: true, role: true } }, attachments: true } satisfies Prisma.ClassChatMessageInclude;

type ChatAttachmentInput = {
  fileName: string;
  contentType: string;
  size: number;
  s3Key: string;
};

@Injectable()
export class ClassChatService {
  constructor(
    private readonly prisma: PrismaService,
    private readonly s3Storage: S3StorageService,
  ) {}

  async listMessages(user: AuthenticatedUser, classId: string, query: ListClassChatMessagesDto) {
    await this.requireParticipant(user, classId);
    if ((query.before && query.after) || (query.beforeId && !query.before) || (query.afterId && !query.after)) {
      throw new BadRequestException('Tham số phân trang không hợp lệ');
    }
    const timestamp = query.before ?? query.after;
    const date = timestamp ? new Date(timestamp) : undefined;
    if (date && Number.isNaN(date.getTime())) throw new BadRequestException('Mốc thời gian không hợp lệ');
    const cursorId = query.beforeId ?? query.afterId;
    const comparison = query.after ? 'gt' : 'lt';
    const boundary: Prisma.ClassChatMessageWhereInput = date ? {
      OR: [
        { createdAt: { [comparison]: date } },
        ...(cursorId ? [{ createdAt: date, id: { [comparison]: cursorId } }] : []),
      ],
    } : {};
    const direction = query.after ? 'asc' : 'desc';
    const messages = await this.prisma.classChatMessage.findMany({
      where: { classId, AND: [{ OR: [{ deletedAt: null }, { deletedAt: { isSet: false } }] }, boundary] },
      include: messageInclude,
      orderBy: [{ createdAt: direction }, { id: direction }],
      take: query.limit ?? 40,
    });
    return query.after ? messages : messages.reverse();
  }

  async createUploadUrl(user: AuthenticatedUser, classId: string, dto: CreateClassChatUploadUrlDto) {
    await this.requireParticipant(user, classId);
    const contentType = this.requireContentType(dto.contentType);
    if (!dto.fileName.trim()) throw new BadRequestException('Tên tệp không được để trống');
    const s3Key = this.s3Storage.buildClassChatAttachmentKey({ classId, userId: user.id, fileName: dto.fileName });
    return { s3Key, uploadUrl: await this.s3Storage.createUploadUrl(s3Key, contentType), method: 'PUT', expiresIn: 600 };
  }

  async sendMessage(user: AuthenticatedUser, classId: string, input: { content?: unknown; attachments?: unknown; clientMessageId?: unknown }) {
    await this.requireParticipant(user, classId);
    const id = input.clientMessageId;
    if (id !== undefined && (typeof id !== 'string' || !/^[a-f\d]{24}$/.test(id))) throw new BadRequestException('Mã tin nhắn không hợp lệ');
    if (input.content !== undefined && typeof input.content !== 'string') throw new BadRequestException('Nội dung tin nhắn không hợp lệ');
    const content = typeof input.content === 'string' ? input.content.trim() : '';
    if (content.length > MAX_MESSAGE_LENGTH) throw new BadRequestException(`Tin nhắn tối đa ${MAX_MESSAGE_LENGTH} ký tự`);
    const attachments = this.parseAttachments(input.attachments);
    if (!content && !attachments.length) throw new BadRequestException('Tin nhắn không được để trống');

    // The client retains this ID across retries, including when the acknowledgement is lost.
    const findExisting = async () => {
      if (typeof id !== 'string') return null;
      const existing = await this.prisma.classChatMessage.findUnique({ where: { id }, include: messageInclude });
      if (!existing) return null;
      if (existing.senderId !== user.id || existing.classId !== classId || existing.deletedAt || existing.content !== content ||
        existing.attachments.length !== attachments.length || attachments.some((item) => !existing.attachments.some((saved) =>
          saved.s3Key === item.s3Key && saved.originalName === item.fileName && saved.mimeType === item.contentType && saved.size === item.size))) {
        throw new ConflictException('Mã tin nhắn đã được sử dụng cho nội dung khác');
      }
      return existing;
    };
    const existing = await findExisting();
    if (existing) return existing;

    const keyPrefix = `class-chat/${classId}/${user.id}/`;
    for (const attachment of attachments) {
      if (!attachment.s3Key.startsWith(keyPrefix)) throw new ForbiddenException('Tệp đính kèm không hợp lệ');
      const uploaded = await this.s3Storage.getObjectMetadata(attachment.s3Key).catch((error: unknown) => {
        if (error instanceof Error && ['NotFound', 'NoSuchKey'].includes(error.name)) {
          throw new BadRequestException(`Tệp ${attachment.fileName} chưa được tải lên hoàn tất`);
        }
        throw error;
      });
      if (uploaded.size <= 0 || uploaded.size !== attachment.size || uploaded.contentType !== attachment.contentType) {
        throw new BadRequestException(`Tệp ${attachment.fileName} chưa được tải lên hoàn tất`);
      }
    }

    try {
      return await this.prisma.classChatMessage.create({
        data: {
          ...(typeof id === 'string' ? { id } : {}),
          classId,
          senderId: user.id,
          content,
          attachments: { create: attachments.map((item) => ({ originalName: item.fileName, mimeType: item.contentType, size: item.size, s3Key: item.s3Key })) },
        },
        include: messageInclude,
      });
    } catch (error) {
      if (error instanceof Prisma.PrismaClientKnownRequestError && error.code === 'P2002') {
        const saved = await findExisting();
        if (saved) return saved;
        throw new ConflictException('Tệp đính kèm đã được sử dụng trong tin nhắn khác');
      }
      throw error;
    }
  }

  async getAttachmentUrl(user: AuthenticatedUser, attachmentId: string, preview: boolean) {
    this.requireObjectId(attachmentId);
    const attachment = await this.prisma.classChatAttachment.findUnique({
      where: { id: attachmentId },
      include: { message: { select: { classId: true, deletedAt: true } } },
    });
    if (!attachment || attachment.message.deletedAt) throw new NotFoundException('Không tìm thấy tệp đính kèm');
    await this.requireParticipant(user, attachment.message.classId);
    const isImage = ['image/png', 'image/jpeg', 'image/gif', 'image/webp', 'image/avif'].includes(attachment.mimeType);
    const url = preview && isImage
      ? await this.s3Storage.createPreviewUrl(attachment.s3Key, attachment.originalName, attachment.mimeType)
      : await this.s3Storage.createDownloadUrl(attachment.s3Key, attachment.originalName);
    return { url, isPreview: preview && isImage };
  }

  async requireParticipant(user: AuthenticatedUser, classId: string): Promise<void> {
    this.requireObjectId(classId);
    const notDeleted = { OR: [{ deletedAt: null }, { deletedAt: { isSet: false } }] };
    const activeClass = { isActive: true, ...notDeleted };
    const membership = { classId, isActive: true, ...notDeleted, schoolClass: activeClass };
    const isTeacher = user.role === UserRole.TEACHER && (
      await this.prisma.classTeacherAssignment.findFirst({ where: { ...membership, teacherId: user.id }, select: { id: true } }) ||
      await this.prisma.subjectTeacherAssignment.findFirst({ where: { ...membership, teacherId: user.id, subject: { isActive: true } }, select: { id: true } })
    );
    const isStudent = user.role === UserRole.STUDENT && await this.prisma.classStudentEnrollment.findFirst({ where: { ...membership, studentId: user.id }, select: { id: true } });
    if (!isTeacher && !isStudent) throw new ForbiddenException('Bạn không thuộc lớp học này');
  }

  private parseAttachments(value: unknown): ChatAttachmentInput[] {
    if (value === undefined) return [];
    if (!Array.isArray(value) || value.length > MAX_ATTACHMENTS) throw new BadRequestException(`Tối đa ${MAX_ATTACHMENTS} tệp đính kèm`);
    const keys = new Set<string>();
    return value.map((item) => {
      if (!item || typeof item !== 'object') throw new BadRequestException('Tệp đính kèm không hợp lệ');
      const attachment = item as Record<string, unknown>;
      const fileName = typeof attachment.fileName === 'string' ? attachment.fileName.trim() : '';
      const contentType = this.requireContentType(attachment.contentType);
      const s3Key = typeof attachment.s3Key === 'string' ? attachment.s3Key : '';
      const size = attachment.size;
      if (!fileName || fileName.length > 180 || !s3Key || s3Key.length > 1024 || keys.has(s3Key) || !Number.isInteger(size) || (size as number) < 1 || (size as number) > 10 * 1024 * 1024) {
        throw new BadRequestException('Thông tin tệp đính kèm không hợp lệ');
      }
      keys.add(s3Key);
      return { fileName, contentType, s3Key, size: size as number };
    });
  }

  private requireContentType(value: unknown): string {
    if (typeof value !== 'string') throw new BadRequestException('Loại tệp không hợp lệ');
    const type = value.trim().toLowerCase() || 'application/octet-stream';
    if (type.length > 120 || !/^[\w.+-]+\/[\w.+-]+$/.test(type) || ['application/x-msdownload', 'application/x-sh'].includes(type)) {
      throw new BadRequestException('Loại tệp này không được hỗ trợ');
    }
    return type;
  }

  private requireObjectId(value: string): void {
    if (!/^[a-f\d]{24}$/i.test(value)) throw new BadRequestException('Mã định danh không hợp lệ');
  }
}
