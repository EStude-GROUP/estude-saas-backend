import { BadRequestException, NotFoundException } from '@nestjs/common';
import { ConfigService } from '@nestjs/config';
import { PrismaService } from '../../../../database/prisma.service';
import { S3StorageService } from '../../../academic-data/infrastructure/s3-storage.service';
import { extractPdfTextPages } from '../../../academic-data/infrastructure/pdf-text-extractor';
import { GeminiQuestionService } from './gemini-question.service';
import { normalizedVectorScore, splitPage, MaterialRagService } from './material-rag.service';

jest.mock('../../../academic-data/infrastructure/pdf-text-extractor', () => ({
  extractPdfTextPages: jest.fn(),
}));
const text = 'Nội dung trang có đủ chữ để lập một đoạn tham chiếu dùng tạo câu hỏi.';
function setup() {
  const findFirst = jest.fn().mockResolvedValue({
    id: 'material-1',
    teacherId: 'teacher-1',
    s3Key: 'source.pdf',
    originalName: 'source.pdf',
  });
  const count = jest.fn().mockResolvedValue(0);
  const createMany = jest
    .fn<Promise<{ count: number }>, [{ data: Array<{ page: number; content: string }> }]>()
    .mockResolvedValue({ count: 2 });
  const deleteMany = jest.fn().mockResolvedValue({ count: 0 });
  const getObjectBuffer = jest.fn().mockResolvedValue(Buffer.from('PDF'));
  const embedDocuments = jest.fn().mockResolvedValue([
    [1, 0],
    [0, 1],
  ]);
  const embedQuery = jest.fn().mockResolvedValue([1, 0]);
  const service = new MaterialRagService(
    {
      learningMaterial: { findFirst },
      learningMaterialChunk: {
        count,
        createMany,
        deleteMany,
        aggregateRaw: jest.fn().mockResolvedValue([]),
        findMany: jest.fn().mockResolvedValue([]),
      },
    } as unknown as PrismaService,
    { getObjectBuffer } as unknown as S3StorageService,
    { embedDocuments, embedQuery } as unknown as GeminiQuestionService,
    { get: jest.fn().mockReturnValue(true) } as unknown as ConfigService,
  );
  return {
    service,
    findFirst,
    count,
    createMany,
    deleteMany,
    getObjectBuffer,
    embedDocuments,
    embedQuery,
  };
}
describe('PDF indexing without OCR', () => {
  beforeEach(() => {
    jest.mocked(extractPdfTextPages).mockReset();
  });
  it('skips empty/cover pages and preserves original page numbers without recognizing images', async () => {
    const { service, createMany, embedDocuments } = setup();
    jest.mocked(extractPdfTextPages).mockResolvedValue([
      { pageNumber: 1, text: '' },
      { pageNumber: 2, text },
      { pageNumber: 3, text: 'Bìa' },
      { pageNumber: 4, text: text + ' Trang cuối.' },
    ]);
    await service.retrieveContext('teacher-1', 'material-1', 'chủ đề');
    const chunks = createMany.mock.calls[0][0].data;
    expect(chunks.map((chunk) => chunk.page)).toEqual([2, 4]);
    expect(embedDocuments).toHaveBeenCalledWith(chunks.map((chunk) => chunk.content));
  });
  it('rejects a PDF without usable text before embedding or writing chunks', async () => {
    const { service, embedDocuments, embedQuery, createMany, deleteMany } = setup();
    jest.mocked(extractPdfTextPages).mockResolvedValue([{ pageNumber: 1, text: '' }]);
    await expect(
      service.retrieveContext('teacher-1', 'material-1', 'chủ đề'),
    ).rejects.toBeInstanceOf(BadRequestException);
    expect(embedDocuments).not.toHaveBeenCalled();
    expect(embedQuery).not.toHaveBeenCalled();
    expect(createMany).not.toHaveBeenCalled();
    expect(deleteMany).not.toHaveBeenCalled();
  });
  it('reuses stored chunks without downloading or embedding the PDF again', async () => {
    const { service, count, getObjectBuffer, embedDocuments } = setup();
    count.mockResolvedValue(17);
    await service.retrieveContext('teacher-1', 'material-1', 'chủ đề');
    expect(getObjectBuffer).not.toHaveBeenCalled();
    expect(extractPdfTextPages).not.toHaveBeenCalled();
    expect(embedDocuments).not.toHaveBeenCalled();
  });
  it('shares an in-flight index between simultaneous requests for the same document', async () => {
    const { service, embedDocuments, getObjectBuffer } = setup();
    jest.mocked(extractPdfTextPages).mockResolvedValue([{ pageNumber: 1, text }]);
    let release!: (vectors: number[][]) => void;
    embedDocuments.mockReturnValue(
      new Promise((resolve) => {
        release = resolve;
      }),
    );
    const first = service.retrieveContext('teacher-1', 'material-1', 'topic');
    const second = service.retrieveContext('teacher-1', 'material-1', 'topic');
    await new Promise(setImmediate);
    release([[1, 0]]);
    await Promise.all([first, second]);
    expect(embedDocuments).toHaveBeenCalledTimes(1);
    expect(getObjectBuffer).toHaveBeenCalledTimes(1);
  });
  it('checks document ownership before using the cache or contacting storage/AI', async () => {
    const { service, findFirst, count, getObjectBuffer, embedDocuments } = setup();
    findFirst.mockResolvedValue(null);
    await expect(
      service.retrieveContext('other-teacher', 'material-1', 'topic'),
    ).rejects.toBeInstanceOf(NotFoundException);
    expect(count).not.toHaveBeenCalled();
    expect(getObjectBuffer).not.toHaveBeenCalled();
    expect(embedDocuments).not.toHaveBeenCalled();
  });
});

describe('normalizedVectorScore', () => {
  it('uses the same cosine score scale as Atlas, including unnormalized vectors', () => {
    expect(normalizedVectorScore([2, 0], [5, 0])).toBe(1);
    expect(normalizedVectorScore([1, 0], [0, 1])).toBe(0.5);
    expect(normalizedVectorScore([1, 0], [-1, 0])).toBe(0);
  });
  it('does not match invalid embeddings', () => {
    expect(normalizedVectorScore([0, 0], [1, 0])).toBe(0);
    expect(normalizedVectorScore([1], [1, 0])).toBe(0);
    expect(normalizedVectorScore([NaN], [1])).toBe(0);
  });
});

describe('splitPage', () => {
  it('chia văn bản dài thành chunk có overlap và giữ số trang', () => {
    const text = Array.from({ length: 430 }, (_, index) => `từ-${index}`).join(' ');
    const chunks = splitPage(text, 7, 190, 35);

    expect(chunks).toHaveLength(3);
    expect(chunks.every((chunk) => chunk.page === 7)).toBe(true);
    expect(chunks[1].content).toContain('từ-155');
  });
});
