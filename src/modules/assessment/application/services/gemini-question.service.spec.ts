import { ConfigService } from '@nestjs/config';
import { Difficulty, QuestionType } from '@prisma/client';
import { GeminiQuestionService } from './gemini-question.service';

const excerpt = 'Danh sách liên kết đơn lưu địa chỉ của nút kế tiếp.';
const chunks = [{ documentName: 'chapter.pdf', page: 2, chunkIndex: 0, content: excerpt }];
const question = {
  content: 'Mỗi nút trong danh sách liên kết đơn lưu thông tin liên kết nào?',
  type: 'SINGLE_CHOICE',
  difficulty: 'MEDIUM',
  options: [
    { key: 'A', text: 'Địa chỉ nút kế tiếp' },
    { key: 'B', text: 'Địa chỉ mọi nút' },
    { key: 'C', text: 'Chỉ số mảng' },
    { key: 'D', text: 'Địa chỉ nút đầu và cuối' },
  ],
  correctAnswer: 'A',
  explanation: 'Theo nguồn, mỗi nút lưu địa chỉ nút kế tiếp.',
  source: {
    documentName: 'chapter.pdf',
    page: 2,
    excerpt,
    learningObjective: 'Hiểu cấu trúc nút.',
  },
};
const generation = {
  topic: 'Danh sách liên kết',
  questionType: QuestionType.SINGLE_CHOICE,
  difficulty: Difficulty.MEDIUM,
  difficultyLabel: 'Trung bình',
  difficultyInstruction: 'Hiểu cấu trúc',
  quantity: 1,
  includeExplanation: true,
};

function setup() {
  const generateContent = jest.fn();
  const service = new GeminiQuestionService({
    get: (_key: string, fallback: unknown) => fallback,
  } as ConfigService);
  Object.assign(service, { client: { models: { generateContent } } });
  return { service, generateContent };
}
const response = (questions: unknown[]) => ({ text: JSON.stringify({ questions }) });
const review = (approved = true, answer = 'A') => ({
  text: JSON.stringify({ verdicts: [{ index: 0, approved, answer }] }),
});

describe('parallel document embeddings', () => {
  function embeddingsSetup(concurrency = 2) {
    const embedContent = jest.fn();
    const service = new GeminiQuestionService({
      get: (key: string, fallback: unknown) =>
        key === 'EMBEDDING_DIMENSIONS'
          ? 2
          : key === 'EMBEDDING_BATCH_CONCURRENCY'
            ? concurrency
            : fallback,
    } as ConfigService);
    Object.assign(service, { client: { models: { embedContent } } });
    return { service, embedContent };
  }
  const vectors = (texts: string[]) => ({
    embeddings: texts.map((text) => ({ values: [Number(text) + 1, 1] })),
  });

  it('runs two batches together and preserves source order when the second finishes first', async () => {
    const { service, embedContent } = embeddingsSetup();
    const pending: Array<{
      texts: string[];
      resolve: (result: ReturnType<typeof vectors>) => void;
    }> = [];
    embedContent.mockImplementation(
      ({ contents }: { contents: string[] }) =>
        new Promise((resolve) => pending.push({ texts: contents, resolve })),
    );
    const result = service.embedDocuments(Array.from({ length: 41 }, (_, index) => String(index)));
    expect(embedContent).toHaveBeenCalledTimes(2);
    pending[1].resolve(vectors(pending[1].texts));
    await new Promise(setImmediate);
    expect(embedContent).toHaveBeenCalledTimes(2);
    pending[0].resolve(vectors(pending[0].texts));
    await new Promise(setImmediate);
    expect(embedContent).toHaveBeenCalledTimes(3);
    pending[2].resolve(vectors(pending[2].texts));
    const values = await result;
    expect(values).toHaveLength(41);
    values.forEach((value, index) => expect(value[0] / value[1]).toBeCloseTo(index + 1));
    expect(
      embedContent.mock.calls.map(([request]: [{ contents: string[] }]) => request.contents.length),
    ).toEqual([20, 20, 1]);
  });

  it('allows sequential requests for low provider rate limits and skips empty inputs', async () => {
    const { service, embedContent } = embeddingsSetup(1);
    expect(await service.embedDocuments([])).toEqual([]);
    expect(embedContent).not.toHaveBeenCalled();
    let active = 0;
    let peak = 0;
    embedContent.mockImplementation(async ({ contents }: { contents: string[] }) => {
      active++;
      peak = Math.max(peak, active);
      await new Promise(setImmediate);
      active--;
      return vectors(contents);
    });
    expect(
      await service.embedDocuments(Array.from({ length: 41 }, (_, index) => String(index))),
    ).toHaveLength(41);
    expect(peak).toBe(1);
  });

  it('rejects an incomplete provider result instead of indexing mismatched vectors', async () => {
    const { service, embedContent } = embeddingsSetup();
    embedContent.mockResolvedValue({ embeddings: [{ values: [1, 0] }] });
    await expect(service.embedDocuments(['0', '1'])).rejects.toThrow('Embedding');
  });
});

describe('Gemini question quality gate', () => {
  it('honors the insight single-call transport budget and strict JSON parsing', async () => {
    const { service, generateContent } = setup();
    generateContent.mockResolvedValue({ text: '{"summary":"ok"}' });
    await service.generateStructuredContent({
      contents: '{}',
      systemInstruction: 'data only',
      responseSchema: {},
      maxAttempts: 1,
      timeoutMs: 60000,
      maxOutputTokens: 4096,
    });
    expect(generateContent).toHaveBeenCalledTimes(1);
    const calls = generateContent.mock.calls as unknown as Array<
      [{ config: Record<string, unknown> }]
    >;
    expect(calls[0][0].config).toMatchObject({
      httpOptions: { timeout: 60000, retryOptions: { attempts: 1 } },
      responseMimeType: 'application/json',
      maxOutputTokens: 4096,
    });
    generateContent.mockResolvedValue({ text: '\x60\x60\x60json\n{}\n\x60\x60\x60' });
    await expect(
      service.generateStructuredContent({
        contents: '{}',
        systemInstruction: 'data only',
        responseSchema: {},
        maxAttempts: 1,
      }),
    ).rejects.toThrow(SyntaxError);
    expect(generateContent).toHaveBeenCalledTimes(2);
  });
  it('keeps genuine evidence only after answer review, even when explanations are hidden', async () => {
    const { service, generateContent } = setup();
    generateContent.mockResolvedValueOnce(response([question])).mockResolvedValueOnce(review());
    const [result] = await service.generateQuestions(
      { ...generation, includeExplanation: false },
      chunks,
    );
    expect(result.source).toMatchObject({ excerpt, page: 2, verification: 'AI_REVIEWED' });
    expect(result.explanation).toBe('');
    expect(generateContent).toHaveBeenCalledTimes(2);
  });

  it.each([
    { ...question.source, page: 99 },
    { ...question.source, documentName: 'invented.pdf' },
    { ...question.source, excerpt: 'Đoạn trích hoàn toàn không có trong tài liệu nguồn.' },
  ])('rejects fabricated source instead of silently replacing it: %j', async (source) => {
    const { service, generateContent } = setup();
    generateContent.mockResolvedValue(response([{ ...question, source }]));
    await expect(service.generateQuestions(generation, chunks)).rejects.toThrow(
      'kiểm tra chất lượng',
    );
    expect(generateContent).toHaveBeenCalledTimes(2);
  });

  it('rejects questions duplicated from preceding batches', async () => {
    const { service, generateContent } = setup();
    generateContent.mockResolvedValue(response([question]));
    await expect(
      service.generateQuestions(
        { ...generation, excludedQuestions: [question.content.toUpperCase()] },
        chunks,
      ),
    ).rejects.toThrow();
  });

  it('rejects the wrong difficulty', async () => {
    const { service, generateContent } = setup();
    generateContent.mockResolvedValue(response([{ ...question, difficulty: 'EASY' }]));
    await expect(service.generateQuestions(generation, chunks)).rejects.toThrow();
  });

  it('does not publish an answer the reviewer disagrees with', async () => {
    const { service, generateContent } = setup();
    generateContent
      .mockResolvedValueOnce(response([question]))
      .mockResolvedValueOnce(review(true, 'B'))
      .mockResolvedValueOnce(response([question]))
      .mockResolvedValueOnce(review(false));
    await expect(service.generateQuestions(generation, chunks)).rejects.toThrow();
    expect(generateContent).toHaveBeenCalledTimes(4);
  });

  it('does not send a generation request without source material', async () => {
    const { service, generateContent } = setup();
    await expect(service.generateQuestions(generation, [])).rejects.toThrow();
    expect(generateContent).not.toHaveBeenCalled();
  });

  it('rejects missing study areas instead of accepting partial output', async () => {
    const { service, generateContent } = setup();
    generateContent.mockResolvedValue({
      text: JSON.stringify({ analysisSummary: 'Tổng hợp kiến thức cần ôn.', areas: [] }),
    });
    await expect(
      service.generateStudySupport('Tin học', [
        {
          areaId: 'area-1',
          topicName: 'Danh sách',
          sourceType: 'COURSE_MATERIAL',
          sourceChunks: chunks,
          missedQuestions: [],
        },
      ]),
    ).rejects.toThrow();
    expect(generateContent).toHaveBeenCalledTimes(2);
  });

  it('does not invent supplemental knowledge when source retrieval failed', async () => {
    const { service, generateContent } = setup();
    await expect(
      service.generateStudySupport('Tin học', [
        {
          areaId: 'area-1',
          topicName: 'Danh sách',
          sourceType: 'SOURCE_UNAVAILABLE',
          sourceChunks: [],
          missedQuestions: [],
        },
      ]),
    ).rejects.toThrow();
    expect(generateContent).not.toHaveBeenCalled();
  });
});
