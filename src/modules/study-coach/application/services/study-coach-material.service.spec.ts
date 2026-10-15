import {
  LearningMaterialPurpose,
  StudyCoachProcessingStatus,
  UserRole as PrismaUserRole,
} from '@prisma/client';
import { PrismaService } from '../../../../database/prisma.service';
import { S3StorageService } from '../../../academic-data/infrastructure/s3-storage.service';
import { UserRole } from '../../../../common/enums/user-role.enum';
import { UserStatus } from '../../../../common/enums/user-status.enum';
import { StudyCoachOwnershipService } from './study-coach-ownership.service';
import { StudyCoachMaterialService } from './study-coach-material.service';

const student = {
  id: '507f1f77bcf86cd799439011',
  sessionId: 'session',
  accountName: 'student',
  role: UserRole.STUDENT,
  status: UserStatus.ACTIVE,
};
const subjectId = '507f1f77bcf86cd799439012';

describe('StudyCoachMaterialService', () => {
  it('derives a required subject and server-side student ownership for uploads', async () => {
    const create = jest.fn().mockImplementation(({ data }) =>
      Promise.resolve({
        id: 'material-id',
        ...data,
        createdAt: new Date('2026-01-01T00:00:00.000Z'),
        updatedAt: new Date('2026-01-01T00:00:00.000Z'),
      }),
    );
    const prisma = {
      subject: { findFirst: jest.fn().mockResolvedValue({ id: subjectId }) },
      learningMaterial: { create, delete: jest.fn() },
    } as unknown as PrismaService;
    const storage = {
      buildStudyCoachMaterialKey: jest.fn().mockReturnValue(`study-coach/${student.id}/file.pdf`),
      createUploadUrl: jest.fn().mockResolvedValue('https://signed.example/upload'),
    } as unknown as S3StorageService;
    const service = new StudyCoachMaterialService(
      prisma,
      storage,
      new StudyCoachOwnershipService(),
    );

    const result = await service.createUpload(student, {
      subjectId,
      fileName: 'lesson.pdf',
      contentType: 'application/pdf',
      fileSize: 1024,
    });

    const [call] = create.mock.calls as unknown as Array<[{ data: Record<string, unknown> }]>;
    expect(call[0].data).toMatchObject({
      subjectId,
      ownerId: student.id,
      ownerRole: PrismaUserRole.STUDENT,
      purpose: LearningMaterialPurpose.STUDY_COACH,
      teacherId: null,
    });
    expect(call[0].data.subjectId).not.toBeNull();
    expect(result.material).toMatchObject({
      id: 'material-id',
      title: 'lesson.pdf',
      uploadStatus: 'PENDING',
    });
    expect(JSON.stringify(result.material)).not.toContain('s3Key');
  });

  it('fails clearly instead of writing a null or fake subject', async () => {
    const create = jest.fn();
    const service = new StudyCoachMaterialService(
      {
        subject: { findFirst: jest.fn().mockResolvedValue(null) },
        learningMaterial: { create },
      } as unknown as PrismaService,
      {} as S3StorageService,
      new StudyCoachOwnershipService(),
    );
    await expect(
      service.createUpload(student, {
        subjectId,
        fileName: 'lesson.pdf',
        contentType: 'application/pdf',
        fileSize: 1024,
      }),
    ).rejects.toThrow('Môn học không tồn tại');
    expect(create).not.toHaveBeenCalled();
  });

  it('prevents Student A from loading Student B material', async () => {
    const service = new StudyCoachMaterialService(
      {
        learningMaterial: { findFirst: jest.fn().mockResolvedValue(null) },
      } as unknown as PrismaService,
      {} as S3StorageService,
      new StudyCoachOwnershipService(),
    );
    await expect(service.requireReady(student, '507f1f77bcf86cd799439099')).rejects.toThrow(
      'Không tìm thấy tài liệu Study Coach',
    );
  });

  it('returns only allow-listed fields after upload confirmation', async () => {
    const owned = {
      id: '507f1f77bcf86cd799439013',
      ownerId: student.id,
      originalName: 'lesson.pdf',
      mimeType: 'application/pdf',
      size: 1024,
      status: 'PENDING',
      processingStatus: 'PENDING',
      contentVersion: 1,
      s3Key: `study-coach/${student.id}/lesson.pdf`,
      createdAt: new Date('2026-01-01T00:00:00.000Z'),
      updatedAt: new Date('2026-01-01T00:00:00.000Z'),
    };
    const update = jest.fn().mockResolvedValue({ ...owned, status: 'READY' });
    const service = new StudyCoachMaterialService(
      {
        learningMaterial: {
          findFirst: jest.fn().mockResolvedValue(owned),
          update,
        },
      } as unknown as PrismaService,
      {
        getObjectMetadata: jest.fn().mockResolvedValue({
          size: 1024,
          contentType: 'application/pdf',
        }),
      } as unknown as S3StorageService,
      new StudyCoachOwnershipService(),
    );

    const result = await service.confirmUpload(student, owned.id);

    expect(result).toMatchObject({ id: owned.id, title: 'lesson.pdf', uploadStatus: 'READY' });
    expect(JSON.stringify(result)).not.toContain('s3Key');
  });

  it('deletes only the owned failed material and its processing records', async () => {
    const owned = {
      id: '507f1f77bcf86cd799439013',
      ownerId: student.id,
      s3Key: `study-coach/${student.id}/lesson.pdf`,
      processingStatus: StudyCoachProcessingStatus.FAILED,
    };
    const tx = {
      aiGenerationJob: { deleteMany: jest.fn().mockResolvedValue({ count: 1 }) },
      learningMaterialChunk: { deleteMany: jest.fn().mockResolvedValue({ count: 0 }) },
      learningMaterial: { updateMany: jest.fn().mockResolvedValue({ count: 1 }) },
    };
    const prisma = {
      learningMaterial: { findFirst: jest.fn().mockResolvedValue(owned) },
      $transaction: jest
        .fn()
        .mockImplementation((callback: (client: typeof tx) => Promise<unknown>) => callback(tx)),
    } as unknown as PrismaService;
    const deleteObject = jest.fn().mockResolvedValue(undefined);
    const storage = {
      deleteObject,
    } as unknown as S3StorageService;
    const service = new StudyCoachMaterialService(
      prisma,
      storage,
      new StudyCoachOwnershipService(),
    );

    await expect(service.deleteUnavailable(student, owned.id)).resolves.toEqual({ id: owned.id });

    expect(deleteObject).toHaveBeenCalledWith(owned.s3Key);
    expect(tx.aiGenerationJob.deleteMany).toHaveBeenCalledWith({
      where: { documentId: owned.id, ownerStudentId: student.id },
    });
    const [updateCall] = tx.learningMaterial.updateMany.mock.calls as unknown as Array<
      [
        {
          where: {
            id: string;
            ownerId: string;
            processingStatus: { in: StudyCoachProcessingStatus[] };
          };
          data: { deletedAt: Date };
        },
      ]
    >;
    expect(updateCall[0].where).toMatchObject({
      id: owned.id,
      ownerId: student.id,
      processingStatus: {
        in: [StudyCoachProcessingStatus.FAILED, StudyCoachProcessingStatus.CANCELLED],
      },
    });
    expect(updateCall[0].data.deletedAt).toBeInstanceOf(Date);
  });

  it('does not delete a ready or processing material', async () => {
    const owned = {
      id: '507f1f77bcf86cd799439013',
      ownerId: student.id,
      s3Key: `study-coach/${student.id}/lesson.pdf`,
      processingStatus: StudyCoachProcessingStatus.COMPLETED,
    };
    const deleteObject = jest.fn();
    const storage = { deleteObject } as unknown as S3StorageService;
    const service = new StudyCoachMaterialService(
      {
        learningMaterial: { findFirst: jest.fn().mockResolvedValue(owned) },
      } as unknown as PrismaService,
      storage,
      new StudyCoachOwnershipService(),
    );

    await expect(service.deleteUnavailable(student, owned.id)).rejects.toThrow(
      'Chỉ có thể xóa tài liệu xử lý thất bại hoặc đã hủy.',
    );
    expect(deleteObject).not.toHaveBeenCalled();
  });
});
