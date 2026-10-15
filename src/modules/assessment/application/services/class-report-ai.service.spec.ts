import { GeminiQuestionService } from './gemini-question.service';
import {
  ClassReportAiInput,
  ClassReportAiService,
  ExamListAiInput,
} from './class-report-ai.service';

const input: ClassReportAiInput = {
  exam: { title: 'Kiểm tra chương 1', className: '12A1', subjectName: 'Toán', totalPoints: 10 },
  policy: { supportThresholdPercent: 60 },
  summary: {
    enrolledStudentCount: 10,
    uniqueAttemptedStudentCount: 8,
    totalAttemptCount: 9,
    notStartedCount: 2,
    inProgressStudentCount: 1,
    submittedStudentCount: 7,
    averagePercentage: 62,
    medianPercentage: 65,
    averageDurationSeconds: 900,
  },
  supportStudentCount: 3,
  scoreDistribution: [
    { range: '0-39%', count: 1 },
    { range: '40-59%', count: 2 },
    { range: '60-79%', count: 3 },
    { range: '80-100%', count: 1 },
  ],
  topics: [
    {
      name: 'Hình học',
      questionCount: 3,
      opportunityCount: 21,
      accuracy: 42,
      supportStudentCount: 3,
    },
  ],
  questions: [
    { order: 1, topicName: 'Hình học', opportunityCount: 7, accuracy: 42, unansweredCount: 1 },
  ],
};

const generatedContent = {
  headline: 'Lớp cần củng cố Hình học',
  summary: 'Kết quả cho thấy Hình học là nội dung cần ưu tiên.',
  strengths: [{ title: 'Đã có dữ liệu đại diện', evidence: '7/10 học sinh đã nộp bài.' }],
  concerns: [{ title: 'Hình học dưới ngưỡng', evidence: 'Độ chính xác đạt 42%.' }],
  recommendations: [
    { priority: 'HIGH', title: 'Ôn lại Hình học', action: 'Chữa lỗi và luyện tập theo nhóm.' },
  ],
  lessonPlan: {
    focus: 'Hình học',
    objective: 'Củng cố cách nhận diện và giải bài.',
    activities: ['Chẩn đoán nhanh', 'Chữa lỗi', 'Kiểm tra cuối giờ'],
    durationMinutes: 30,
  },
};

const listInput: ExamListAiInput = {
  class: { id: 'class-1', name: '12A1' },
  filters: { status: 'SELECTED', keyword: null },
  examCount: 2,
  analyzedExamCount: 2,
  exams: [
    {
      title: 'Bài 1',
      subjectName: 'Toán',
      status: 'ENDED',
      endedAt: '2026-01-01T00:00:00.000Z',
      enrolledStudentCount: 10,
      submittedStudentCount: 8,
      completionRate: 80,
      averagePercentage: 55,
      medianPercentage: 56,
      supportStudentCount: 4,
      topics: [{ name: 'Hình học', accuracy: 45, opportunityCount: 24 }],
    },
    {
      title: 'Bài 2',
      subjectName: 'Toán',
      status: 'ENDED',
      endedAt: '2026-02-01T00:00:00.000Z',
      enrolledStudentCount: 10,
      submittedStudentCount: 9,
      completionRate: 90,
      averagePercentage: 65,
      medianPercentage: 66,
      supportStudentCount: 3,
      topics: [{ name: 'Hình học', accuracy: 55, opportunityCount: 27 }],
    },
  ],
  topicTrends: [{ name: 'Hình học', examCount: 2, opportunityCount: 51, weightedAccuracy: 50.3 }],
};

describe('ClassReportAiService', () => {
  it('does not call AI or create guidance when the subject has no attached ready material', async () => {
    const generateStructuredContent = jest.fn();
    const service = new ClassReportAiService({
      generateStructuredContent,
    } as unknown as GeminiQuestionService);

    const result = await service.analyze({
      ...input,
      materialContext: { available: false, readyMaterialCount: 0 },
      riskSummary: {
        basis: 'EXAM_RESULTS_ONLY',
        atRiskStudentCount: 3,
        evaluatedStudentCount: 7,
        atRiskPercentage: 42.9,
      },
    });

    expect(generateStructuredContent).not.toHaveBeenCalled();
    expect(result).toMatchObject({
      source: 'ASSESSMENT_ONLY',
      analysisScope: 'ASSESSMENT_ONLY',
      recommendations: [],
      lessonPlan: { activities: [], durationMinutes: 0 },
      riskSummary: { atRiskPercentage: 42.9 },
    });
  });

  it('grounds knowledge gaps in question content and rejects nonexistent or already-mastered question references', async () => {
    const questionInput = {
      ...input,
      questions: [
        {
          ...input.questions[0],
          content: 'Điều kiện xác định của căn thức?',
          explanation: 'Biểu thức dưới căn không âm.',
        },
        { ...input.questions[0], order: 2, accuracy: 100, content: 'Câu đã làm đúng' },
      ],
    };
    const gap = {
      knowledge: 'Điều kiện xác định căn thức',
      questionNumbers: [1],
      evidence: 'Câu 1 đạt 42%.',
      remediation: 'Luyện bất phương trình biểu thức dưới căn không âm.',
    };
    const generateStructuredContent = jest
      .fn()
      .mockResolvedValue({
        data: {
          ...generatedContent,
          knowledgeGaps: [gap, { ...gap, questionNumbers: [99] }, { ...gap, questionNumbers: [2] }],
        },
        model: 'test',
      });
    const service = new ClassReportAiService({
      generateStructuredContent,
    } as unknown as GeminiQuestionService);
    const result = await service.analyze(questionInput);
    expect(result.knowledgeGaps).toEqual([gap]);
    const calls = generateStructuredContent.mock.calls as unknown as Array<[{ contents: string }]>;
    const submitted = JSON.parse(calls[0][0].contents) as ClassReportAiInput;
    expect(submitted.questions[0].content).toContain('căn thức');
  });
  it('generates a structured Vietnamese analysis from anonymous aggregate data', async () => {
    const generateStructuredContent = jest.fn().mockResolvedValue({
      data: generatedContent,
      provider: 'gemini',
      model: 'gemini-test',
      usage: null,
      latencyMs: 10,
    });
    const service = new ClassReportAiService({
      generateStructuredContent,
    } as unknown as GeminiQuestionService);

    const result = await service.analyze(input);

    expect(result).toMatchObject({
      source: 'AI',
      model: 'gemini-test',
      headline: generatedContent.headline,
    });
    expect(generateStructuredContent).toHaveBeenCalledTimes(1);
    const calls = generateStructuredContent.mock.calls as unknown as Array<
      [{ contents: string; systemInstruction: string }]
    >;
    const request = calls[0][0];
    expect(JSON.parse(request.contents)).toEqual(input);
    expect(request.contents).not.toMatch(/studentId|fullName|accountName|email/i);
    expect(request.systemInstruction).toMatch(/không suy đoán danh tính/i);
  });

  it('returns a clearly labeled deterministic fallback when Gemini is unavailable', async () => {
    const generateStructuredContent = jest
      .fn()
      .mockRejectedValue(new Error('provider unavailable'));
    const service = new ClassReportAiService({
      generateStructuredContent,
    } as unknown as GeminiQuestionService);

    const result = await service.analyze(input);

    expect(result.source).toBe('FALLBACK');
    expect(result.model).toBeNull();
    expect(result.headline).toContain('Hình học');
    expect(result.recommendations.length).toBeGreaterThan(0);
  });

  it('analyzes an anonymous filtered exam list and returns a trend', async () => {
    const generateStructuredContent = jest.fn().mockResolvedValue({
      data: {
        ...generatedContent,
        trend: { direction: 'IMPROVING', evidence: 'Điểm trung bình tăng 10 điểm phần trăm.' },
      },
      provider: 'gemini',
      model: 'gemini-test',
      usage: null,
      latencyMs: 10,
    });
    const service = new ClassReportAiService({
      generateStructuredContent,
    } as unknown as GeminiQuestionService);

    const result = await service.analyzeExamList(listInput);

    expect(result).toMatchObject({ source: 'AI', model: 'gemini-test' });
    expect(result.trend.direction).toBe('IMPROVING');
    const calls = generateStructuredContent.mock.calls as unknown as Array<[{ contents: string }]>;
    expect(JSON.parse(calls[0][0].contents)).toEqual(listInput);
    expect(calls[0][0].contents).not.toMatch(/studentId|fullName|accountName|email/i);
  });

  it('rewrites statistical jargon as natural teacher-facing Vietnamese', async () => {
    const generateStructuredContent = jest.fn().mockResolvedValue({
      data: {
        ...generatedContent,
        summary: 'Kết quả tăng nhưng cỡ mẫu N=1/8 nên dữ liệu còn hạn chế.',
        strengths: [
          {
            title: 'Có tiến bộ',
            evidence: '7/10 học sinh cải thiện, với cỡ mẫu N1/8 ở bài gần nhất.',
          },
        ],
        trend: {
          direction: 'IMPROVING',
          evidence: 'Độ chính xác gộp tăng trên 8 cơ hội trả lời.',
        },
      },
      model: 'gemini-test',
    });
    const service = new ClassReportAiService({
      generateStructuredContent,
    } as unknown as GeminiQuestionService);

    const result = await service.analyzeExamList(listInput);
    const displayedContent = JSON.stringify(result);

    expect(result.summary).toContain('1 trong 8 học sinh');
    expect(result.strengths[0].evidence).toContain('7 trong 10 học sinh');
    expect(result.trend.evidence).toContain('tỷ lệ trả lời đúng');
    expect(displayedContent).not.toMatch(
      /cỡ mẫu|N\s*=?\s*\d+\s*\/\s*\d+|\d+\s*\/\s*\d+\s*học sinh|độ chính xác gộp|cơ hội trả lời/i,
    );
    const calls = generateStructuredContent.mock.calls as unknown as Array<
      [{ systemInstruction: string }]
    >;
    expect(calls[0][0].systemInstruction).toContain('mới có 1 trong 8 học sinh hoàn thành');
  });

  it('builds a deterministic trend fallback for an exam list', async () => {
    const generateStructuredContent = jest
      .fn()
      .mockRejectedValue(new Error('provider unavailable'));
    const service = new ClassReportAiService({
      generateStructuredContent,
    } as unknown as GeminiQuestionService);

    const result = await service.analyzeExamList(listInput);

    expect(result.source).toBe('FALLBACK');
    expect(result.trend.direction).toBe('IMPROVING');
    expect(result.summary).toContain('2 trong 2');
  });
});
