import {
  DeleteObjectCommand,
  GetObjectCommand,
  HeadObjectCommand,
  PutObjectCommand,
  S3Client,
} from '@aws-sdk/client-s3';
import { getSignedUrl } from '@aws-sdk/s3-request-presigner';
import { Injectable, ServiceUnavailableException } from '@nestjs/common';
import { randomUUID } from 'node:crypto';

@Injectable()
export class S3StorageService {
  private client: S3Client | null = null;

  async assertPrivateSubmissionStorage(assignmentId: string, studentId: string): Promise<void> {
    // Check both namespaces before issuing a client PUT. A signed URL alone does
    // not make an object private when the shared bucket permits anonymous reads.
    for (const namespace of ['assignment-uploads', 'assignment-files']) {
      const key = `${namespace}/${assignmentId}/${studentId}/.privacy-check-${randomUUID()}`;
      await this.putObject(key, Buffer.from('submission-privacy-check'), 'text/plain');
      try {
        await this.assertObjectPrivate(key);
      } finally {
        // Only the newly generated non-sensitive probe is deleted, never a user's file.
        await this.deleteObject(key);
      }
    }
  }

  async assertPrivateCourseMaterialStorage(teacherId: string): Promise<void> {
    const key = `teacher-materials/${teacherId}/.privacy-check-${randomUUID()}`;
    await this.putObject(key, Buffer.from('course-resource-privacy-check'), 'text/plain');
    try {
      await this.assertObjectPrivate(key);
    } finally {
      await this.deleteObject(key);
    }
  }

  async assertObjectPrivate(key: string): Promise<void> {
    try {
      const unsignedUrl = new URL(await this.createDownloadUrl(key, 'privacy-check', 60));
      unsignedUrl.search = '';
      const response = await fetch(unsignedUrl, {
        signal: AbortSignal.timeout(10000),
        redirect: 'error',
      });
      await response.body?.cancel();
      if (![403, 404].includes(response.status)) throw new Error('Anonymous object access');
    } catch {
      throw new ServiceUnavailableException(
        'S3 object chưa private hoặc chưa xác minh được; tạm chặn truy cập file',
      );
    }
  }

  async createUploadUrl(key: string, contentType: string): Promise<string> {
    return getSignedUrl(
      this.getClient(),
      new PutObjectCommand({
        Bucket: this.getBucket(),
        Key: key,
        ContentType: contentType,
      }),
      { expiresIn: 600 },
    );
  }

  async createDownloadUrl(key: string, fileName: string, expiresIn = 3600): Promise<string> {
    const encodedName = encodeURIComponent(fileName);
    return getSignedUrl(
      this.getClient(),
      new GetObjectCommand({
        Bucket: this.getBucket(),
        Key: key,
        ResponseContentDisposition: `attachment; filename*=UTF-8''${encodedName}`,
      }),
      { expiresIn },
    );
  }

  async createPreviewUrl(key: string, fileName: string, contentType: string): Promise<string> {
    const encodedName = encodeURIComponent(fileName);
    return getSignedUrl(
      this.getClient(),
      new GetObjectCommand({
        Bucket: this.getBucket(),
        Key: key,
        ResponseContentType: contentType,
        ResponseContentDisposition: `inline; filename*=UTF-8''${encodedName}`,
      }),
      { expiresIn: 900 },
    );
  }

  async getObjectSize(key: string): Promise<number> {
    return (await this.getObjectMetadata(key)).size;
  }

  async getObjectMetadata(key: string): Promise<{
    size: number;
    contentType: string;
    etag: string | null;
    lastModified: Date | null;
    versionId: string | null;
  }> {
    const result = await this.getClient().send(
      new HeadObjectCommand({ Bucket: this.getBucket(), Key: key }),
    );
    return {
      size: result.ContentLength ?? 0,
      contentType: result.ContentType ?? 'application/octet-stream',
      etag: result.ETag ?? null,
      lastModified: result.LastModified ?? null,
      versionId: result.VersionId ?? null,
    };
  }

  async getObjectBuffer(key: string, abortSignal?: AbortSignal): Promise<Buffer> {
    const result = await this.getClient().send(
      new GetObjectCommand({ Bucket: this.getBucket(), Key: key }),
      abortSignal ? { abortSignal } : undefined,
    );
    if (!result.Body) {
      throw new ServiceUnavailableException('S3 không trả về nội dung tài liệu');
    }
    return Buffer.from(await result.Body.transformToByteArray());
  }

  async putObject(key: string, body: Buffer, contentType: string): Promise<void> {
    await this.getClient().send(
      new PutObjectCommand({
        Bucket: this.getBucket(),
        Key: key,
        Body: body,
        ContentType: contentType,
      }),
    );
  }

  async deleteObject(key: string): Promise<void> {
    await this.getClient().send(new DeleteObjectCommand({ Bucket: this.getBucket(), Key: key }));
  }

  buildMaterialKey(input: {
    classId: string;
    topicId: string;
    teacherId: string;
    fileName: string;
  }): string {
    const safeName = this.sanitizeFileName(input.fileName);
    const randomPart = Math.random().toString(36).slice(2, 10);
    return `class-materials/${input.classId}/${input.topicId}/${input.teacherId}/${Date.now()}-${randomPart}-${safeName}`;
  }

  buildLibraryMaterialKey(input: { teacherId: string; fileName: string }): string {
    const safeName = this.sanitizeFileName(input.fileName);
    const randomPart = Math.random().toString(36).slice(2, 10);
    return `teacher-materials/${input.teacherId}/${Date.now()}-${randomPart}-${safeName}`;
  }

  buildStudyCoachMaterialKey(input: { studentId: string; fileName: string }): string {
    const safeName = this.sanitizeFileName(input.fileName);
    const randomPart = Math.random().toString(36).slice(2, 10);
    return `study-coach/${input.studentId}/${Date.now()}-${randomPart}-${safeName}`;
  }

  buildAvatarKey(userId: string, extension: string): string {
    return `avatars/${userId}/${Date.now()}-${Math.random().toString(36).slice(2, 10)}.${extension}`;
  }

  buildClassChatAttachmentKey(input: {
    classId: string;
    userId: string;
    fileName: string;
  }): string {
    const safeName = this.sanitizeFileName(input.fileName);
    const randomPart = Math.random().toString(36).slice(2, 10);
    return `class-chat/${input.classId}/${input.userId}/${Date.now()}-${randomPart}-${safeName}`;
  }

  buildQuestionImageKey(input: { teacherId: string; questionId: string }): string {
    return `question-images/${input.teacherId}/${input.questionId}/${Date.now()}-${Math.random().toString(36).slice(2, 10)}.png`;
  }

  private sanitizeFileName(fileName: string): string {
    const baseName = fileName.replace(/\\/g, '/').split('/').pop() || 'file';
    const sanitized = baseName
      .normalize('NFD')
      .replace(/[\u0300-\u036f]/g, '')
      .replace(/[^a-zA-Z0-9._-]/g, '_')
      .replace(/_+/g, '_');
    return sanitized.slice(-180) || 'file';
  }

  private getClient(): S3Client {
    if (this.client) return this.client;
    const region = process.env.AWS_REGION?.trim();
    const accessKeyId = process.env.AWS_ACCESS_KEY_ID?.trim();
    const secretAccessKey = process.env.AWS_SECRET_ACCESS_KEY?.trim();
    if (!region || !accessKeyId || !secretAccessKey) {
      throw new ServiceUnavailableException('Chưa cấu hình thông tin kết nối AWS S3');
    }
    this.client = new S3Client({
      region,
      credentials: { accessKeyId, secretAccessKey },
    });
    return this.client;
  }

  private getBucket(): string {
    const bucket = process.env.S3_BUCKET_NAME?.trim();
    if (!bucket) throw new ServiceUnavailableException('Chưa cấu hình S3_BUCKET_NAME');
    return bucket;
  }
}
