import {
  BadRequestException,
  ConflictException,
  Injectable,
  NotFoundException,
} from '@nestjs/common';
import {
  LearningMaterialPurpose,
  LearningMaterialStatus,
  StudyCoachProcessingStatus,
  UserRole,
} from '@prisma/client';
import { AuthenticatedUser } from '../../../../common/interfaces/authenticated-user.interface';
import { normalizeSearchKeyword } from '../../../../common/utils/search-keyword.util';
import { PrismaService } from '../../../../database/prisma.service';
import { S3StorageService } from '../../../academic-data/infrastructure/s3-storage.service';
import { CreateStudyCoachMaterialUploadDto } from '../dto/study-coach.dto';
import { StudyCoachOwnershipService } from './study-coach-ownership.service';

const MATERIAL_NOT_DELETED = { OR: [{ deletedAt: null }, { deletedAt: { isSet: false } }] };

@Injectable()
export class StudyCoachMaterialService {
  constructor(
    private readonly prisma: PrismaService,
    private readonly storage: S3StorageService,
    private readonly ownership: StudyCoachOwnershipService,
  ) {}

  async createUpload(user: AuthenticatedUser, dto: CreateStudyCoachMaterialUploadDto) {
    this.ownership.assertStudent(user);
    this.assertSupportedUpload(dto.fileName, dto.contentType, dto.fileSize);
    const subject = await this.prisma.subject.findFirst({
      where: { id: dto.subjectId, isActive: true, ...MATERIAL_NOT_DELETED },
      select: { id: true },
    });
    if (!subject) throw new BadRequestException('Môn học không tồn tại hoặc không hoạt động.');

    const key = this.storage.buildStudyCoachMaterialKey({
      studentId: user.id,
      fileName: dto.fileName,
    });
    const material = await this.prisma.learningMaterial.create({
      data: {
        teacherId: null,
        ownerId: user.id,
        ownerRole: UserRole.STUDENT,
        purpose: LearningMaterialPurpose.STUDY_COACH,
        subjectId: dto.subjectId,
        originalName: dto.fileName.trim(),
        keyword: normalizeSearchKeyword(dto.fileName, dto.contentType),
        s3Key: key,
        mimeType: dto.contentType.toLowerCase(),
        size: dto.fileSize,
        status: LearningMaterialStatus.PENDING,
        processingStatus: StudyCoachProcessingStatus.PENDING,
        contentVersion: 1,
        deletedAt: null,
      },
    });
    try {
      return {
        material: this.toPublicUploadMaterial(material),
        uploadUrl: await this.storage.createUploadUrl(key, material.mimeType),
        method: 'PUT' as const,
        expiresIn: 600,
      };
    } catch (cause) {
      await this.prisma.learningMaterial.delete({ where: { id: material.id } });
      throw cause;
    }
  }

  async confirmUpload(user: AuthenticatedUser, materialId: string) {
    const material = await this.requireOwned(user, materialId, false);
    this.assertSafeStorageKey(user.id, material.s3Key);
    const metadata = await this.storage.getObjectMetadata(material.s3Key);
    if (
      metadata.size <= 0 ||
      metadata.size !== material.size ||
      metadata.contentType.toLowerCase() !== 'application/pdf'
    ) {
      throw new BadRequestException('Tệp tải lên S3 không hợp lệ hoặc chưa hoàn tất.');
    }
    const confirmed = await this.prisma.learningMaterial.update({
      where: { id: material.id },
      data: {
        status: LearningMaterialStatus.READY,
        processingStatus: StudyCoachProcessingStatus.PENDING,
        processingErrorCode: null,
      },
    });
    return this.toPublicUploadMaterial(confirmed);
  }

  async requireReady(user: AuthenticatedUser, materialId: string) {
    return this.requireOwned(user, materialId, true);
  }

  async deleteUnavailable(user: AuthenticatedUser, materialId: string) {
    const material = await this.requireOwned(user, materialId, false);
    if (
      material.processingStatus !== StudyCoachProcessingStatus.FAILED &&
      material.processingStatus !== StudyCoachProcessingStatus.CANCELLED
    ) {
      throw new ConflictException({
        message: 'Chỉ có thể xóa tài liệu xử lý thất bại hoặc đã hủy.',
        errorCode: 'MATERIAL_NOT_DELETABLE',
      });
    }

    const deletedAt = new Date();
    await this.prisma.$transaction(async (tx) => {
      const deleted = await tx.learningMaterial.updateMany({
        where: {
          id: material.id,
          ownerId: user.id,
          processingStatus: {
            in: [StudyCoachProcessingStatus.FAILED, StudyCoachProcessingStatus.CANCELLED],
          },
          ...MATERIAL_NOT_DELETED,
        },
        data: { deletedAt },
      });
      if (deleted.count !== 1) {
        throw new ConflictException({
          message: 'Trạng thái tài liệu đã thay đổi. Vui lòng tải lại danh sách.',
          errorCode: 'MATERIAL_STATE_CHANGED',
        });
      }
      await tx.aiGenerationJob.deleteMany({
        where: { documentId: material.id, ownerStudentId: user.id },
      });
      await tx.learningMaterialChunk.deleteMany({
        where: { learningMaterialId: material.id },
      });
    });

    try {
      await this.storage.deleteObject(material.s3Key);
    } catch (cause) {
      await this.prisma.learningMaterial.updateMany({
        where: { id: material.id, ownerId: user.id, deletedAt },
        data: { deletedAt: null },
      });
      throw cause;
    }

    return { id: material.id };
  }

  async validateProcessingObject(
    studentId: string,
    material: { s3Key: string; size: number; mimeType: string },
  ) {
    this.assertSafeStorageKey(studentId, material.s3Key);
    const metadata = await this.storage.getObjectMetadata(material.s3Key);
    if (
      metadata.size <= 0 ||
      metadata.size > 50 * 1024 * 1024 ||
      metadata.size !== material.size ||
      material.mimeType.toLowerCase() !== 'application/pdf' ||
      metadata.contentType.toLowerCase() !== 'application/pdf'
    ) {
      throw new BadRequestException('Tệp PDF trên S3 không hợp lệ hoặc đã bị thay đổi.');
    }
    return metadata;
  }

  async requireOwned(user: AuthenticatedUser, materialId: string, readyOnly: boolean) {
    this.ownership.assertStudent(user);
    const material = await this.prisma.learningMaterial.findFirst({
      where: {
        id: materialId,
        ownerId: user.id,
        ownerRole: UserRole.STUDENT,
        purpose: LearningMaterialPurpose.STUDY_COACH,
        ...MATERIAL_NOT_DELETED,
        ...(readyOnly ? { status: LearningMaterialStatus.READY } : {}),
      },
    });
    if (!material) throw new NotFoundException('Không tìm thấy tài liệu Study Coach.');
    this.ownership.assertOwner(user, material.ownerId ?? '');
    this.assertSafeStorageKey(user.id, material.s3Key);
    return material;
  }

  private assertSupportedUpload(fileName: string, contentType: string, fileSize: number): void {
    if (
      contentType.toLowerCase() !== 'application/pdf' ||
      !fileName.toLowerCase().endsWith('.pdf')
    ) {
      throw new BadRequestException('AI Study Coach hiện chỉ hỗ trợ tệp PDF.');
    }
    if (!Number.isInteger(fileSize) || fileSize <= 0 || fileSize > 50 * 1024 * 1024) {
      throw new BadRequestException('Kích thước tài liệu phải từ 1 byte đến 50 MB.');
    }
  }

  private assertSafeStorageKey(studentId: string, key: string): void {
    if (!key.startsWith(`study-coach/${studentId}/`)) {
      throw new NotFoundException('Không tìm thấy tài liệu Study Coach.');
    }
  }

  private toPublicUploadMaterial(material: {
    id: string;
    originalName: string;
    mimeType: string;
    size: number;
    status: LearningMaterialStatus;
    processingStatus: StudyCoachProcessingStatus | null;
    contentVersion: number | null;
    createdAt: Date;
    updatedAt: Date;
  }) {
    return {
      id: material.id,
      title: material.originalName,
      mimeType: material.mimeType,
      size: material.size,
      uploadStatus: material.status,
      processingStatus: material.processingStatus,
      version: material.contentVersion ?? 1,
      createdAt: material.createdAt,
      updatedAt: material.updatedAt,
    };
  }
}
