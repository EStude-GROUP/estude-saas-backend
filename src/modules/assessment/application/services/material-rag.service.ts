import { BadRequestException, Injectable, Logger, NotFoundException } from '@nestjs/common';
import { ConfigService } from '@nestjs/config';
import { LearningMaterialStatus } from '@prisma/client';
import { PrismaService } from '../../../../database/prisma.service';
import { S3StorageService } from '../../../academic-data/infrastructure/s3-storage.service';
import { extractPdfTextPages } from '../../../academic-data/infrastructure/pdf-text-extractor';
import { normalizeVietnameseText } from '../../../../common/utils/vietnamese-text.util';
import { GeminiQuestionService, SourceChunk } from './gemini-question.service';

interface RawVectorChunk {
  documentName?: unknown;
  content?: unknown;
  page?: unknown;
  chunkIndex?: unknown;
  score?: unknown;
}

@Injectable()
export class MaterialRagService {
  private readonly logger = new Logger(MaterialRagService.name);
  private readonly processing = new Map<string, Promise<void>>();

  constructor(
    private readonly prisma: PrismaService,
    private readonly storage: S3StorageService,
    private readonly gemini: GeminiQuestionService,
    private readonly config: ConfigService,
  ) {}

  async retrieveContext(
    teacherId: string,
    materialId: string,
    topic: string,
    limit = 8,
  ): Promise<SourceChunk[]> {
    await this.ensureChunks(teacherId, materialId);
    const expandedQuery = `${topic} định nghĩa đặc điểm nguyên lý thao tác ứng dụng ví dụ`;
    const queryVector = await this.measure(materialId, 'embed_query', () =>
      this.gemini.embedQuery(expandedQuery),
    );
    return this.measure(materialId, 'search_chunks', () =>
      this.searchChunks(materialId, queryVector, limit),
    );
  }

  async retrieveContextAcrossMaterials(
    teacherId: string,
    materialIds: string[],
    query: string,
    limit = 5,
  ): Promise<SourceChunk[]> {
    const ids = [...new Set(materialIds)];
    if (!ids.length) return [];
    await Promise.all(ids.map((materialId) => this.ensureChunks(teacherId, materialId)));
    const queryVector = await this.gemini.embedQuery(query);
    const chunks = await Promise.all(
      ids.map((materialId) =>
        this.searchChunks(materialId, queryVector, Math.max(2, limit)).then((items) =>
          items.map((item) => ({ ...item, materialId })),
        ),
      ),
    );
    return chunks
      .flat()
      .sort((left, right) => (right.score ?? 0) - (left.score ?? 0))
      .slice(0, limit);
  }

  private async ensureChunks(teacherId: string, materialId: string): Promise<void> {
    const material = await this.prisma.learningMaterial.findFirst({
      where: {
        id: materialId,
        teacherId,
        status: LearningMaterialStatus.READY,
        OR: [{ deletedAt: null }, { deletedAt: { isSet: false } }],
      },
    });
    if (!material)
      throw new NotFoundException('Không tìm thấy tài liệu trong thư viện của giáo viên.');
    if (!material.teacherId) {
      throw new NotFoundException('Không tìm thấy tài liệu trong thư viện của giáo viên.');
    }
    if (
      material.mimeType !== 'application/pdf' &&
      !material.originalName.toLowerCase().endsWith('.pdf')
    ) {
      throw new BadRequestException('Tạo câu hỏi AI hiện chỉ hỗ trợ tài liệu PDF có lớp văn bản.');
    }

    const chunkCount = await this.prisma.learningMaterialChunk.count({
      where: { learningMaterialId: materialId },
    });
    if (chunkCount > 0) {
      this.logger.log(`material=${materialId} cache=hit chunks=${chunkCount}`);
      return;
    }

    const current = this.processing.get(materialId);
    if (current) return current;

    const task = this.indexMaterial({
      id: material.id,
      teacherId: material.teacherId,
      s3Key: material.s3Key,
      originalName: material.originalName,
    });
    this.processing.set(materialId, task);
    try {
      await task;
    } finally {
      this.processing.delete(materialId);
    }
  }

  private async indexMaterial(material: {
    id: string;
    teacherId: string;
    s3Key: string;
    originalName: string;
  }): Promise<void> {
    const buffer = await this.measure(material.id, 'download', () =>
      this.storage.getObjectBuffer(material.s3Key),
    );
    const pages = await this.measure(material.id, 'extract_text', () =>
      extractPdfTextPages(buffer),
    );
    const rawChunks = pages.flatMap((page) => splitPage(page.text, page.pageNumber));
    this.logger.log(
      `material=${material.id} pages=${pages.length} textPages=${new Set(rawChunks.map((chunk) => chunk.page)).size} chunks=${rawChunks.length}`,
    );
    if (!rawChunks.length) {
      throw new BadRequestException(
        'PDF không có đủ văn bản để tạo câu hỏi. Hãy dùng PDF có lớp chữ có thể chọn và sao chép; tài liệu scan không được hỗ trợ.',
      );
    }

    const embeddings = await this.measure(material.id, 'embed_documents', () =>
      this.gemini.embedDocuments(rawChunks.map((chunk) => chunk.content)),
    );
    await this.prisma.learningMaterialChunk.deleteMany({
      where: { learningMaterialId: material.id },
    });
    await this.measure(material.id, 'persist_chunks', () =>
      this.prisma.learningMaterialChunk.createMany({
        data: rawChunks.map((chunk, chunkIndex) => ({
          learningMaterialId: material.id,
          teacherId: material.teacherId,
          documentName: material.originalName,
          content: chunk.content,
          page: chunk.page,
          chunkIndex,
          embedding: embeddings[chunkIndex],
        })),
      }),
    );
  }

  private async measure<T>(
    materialId: string,
    stage: string,
    action: () => Promise<T>,
  ): Promise<T> {
    const startedAt = Date.now();
    let status = 'failed';
    try {
      const result = await action();
      status = 'ok';
      return result;
    } finally {
      this.logger.log(
        `material=${materialId} stage=${stage} status=${status} durationMs=${Date.now() - startedAt}`,
      );
    }
  }

  private async searchChunks(
    materialId: string,
    queryVector: number[],
    limit: number,
  ): Promise<SourceChunk[]> {
    const fallbackEnabled = this.asBoolean(
      this.config.get<boolean | string>('VECTOR_SEARCH_FALLBACK'),
      true,
    );

    try {
      const rows = (await this.prisma.learningMaterialChunk.aggregateRaw({
        pipeline: [
          {
            $vectorSearch: {
              index: this.config.get<string>('VECTOR_SEARCH_INDEX', 'embedding_vector_index'),
              path: 'embedding',
              queryVector,
              numCandidates: Math.max(limit * 20, 100),
              limit,
              filter: { learning_material_id: { $oid: materialId } },
            },
          },
          {
            $project: {
              _id: 0,
              documentName: '$document_name',
              content: 1,
              page: 1,
              chunkIndex: '$chunk_index',
              score: { $meta: 'vectorSearchScore' },
            },
          },
        ],
      })) as unknown as RawVectorChunk[];
      const chunks = rows
        .map((row) => this.parseRawChunk(row))
        .filter((row): row is SourceChunk => Boolean(row));
      if (chunks.length || !fallbackEnabled) return chunks;
    } catch (error) {
      if (!fallbackEnabled) throw error;
    }

    const chunks = await this.prisma.learningMaterialChunk.findMany({
      where: { learningMaterialId: materialId },
    });
    return chunks
      .map((chunk) => ({
        documentName: chunk.documentName,
        content: normalizeVietnameseText(chunk.content),
        page: chunk.page,
        chunkIndex: chunk.chunkIndex,
        score: normalizedVectorScore(chunk.embedding, queryVector),
      }))
      .sort((left, right) => (right.score ?? 0) - (left.score ?? 0))
      .slice(0, limit);
  }

  private parseRawChunk(row: RawVectorChunk): SourceChunk | null {
    if (
      typeof row.documentName !== 'string' ||
      typeof row.content !== 'string' ||
      typeof row.page !== 'number' ||
      typeof row.chunkIndex !== 'number'
    )
      return null;
    return {
      documentName: row.documentName,
      content: normalizeVietnameseText(row.content),
      page: row.page,
      chunkIndex: row.chunkIndex,
      score: typeof row.score === 'number' ? row.score : undefined,
    };
  }

  private asBoolean(value: boolean | string | undefined, fallback: boolean): boolean {
    if (value === undefined) return fallback;
    return typeof value === 'boolean' ? value : value.toLowerCase() === 'true';
  }
}

/** Matches Atlas cosine vectorSearchScore's [0, 1] scale. */
export function normalizedVectorScore(left: number[], right: number[]): number {
  if (!left.length || left.length !== right.length || ![...left, ...right].every(Number.isFinite))
    return 0;
  const magnitude = Math.hypot(...left) * Math.hypot(...right);
  if (!magnitude) return 0;
  const cosine = left.reduce((sum, value, index) => sum + value * right[index], 0) / magnitude;
  return (1 + Math.max(-1, Math.min(1, cosine))) / 2;
}

export function splitPage(
  text: string,
  page: number,
  targetWords = 190,
  overlapWords = 35,
): Array<{ content: string; page: number }> {
  const words = text.replace(/\s+/g, ' ').trim().split(' ').filter(Boolean);
  if (!words.length) return [];
  const chunks: Array<{ content: string; page: number }> = [];
  const step = Math.max(1, targetWords - overlapWords);
  for (let start = 0; start < words.length; start += step) {
    const content = words.slice(start, start + targetWords).join(' ');
    if (content.length >= 40) chunks.push({ content, page });
    if (start + targetWords >= words.length) break;
  }
  return chunks;
}
