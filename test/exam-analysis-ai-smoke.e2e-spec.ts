import { ConfigService } from '@nestjs/config';
import { GeminiQuestionService } from '../src/modules/assessment/application/services/gemini-question.service';
import { ClassReportAiService } from '../src/modules/assessment/application/services/class-report-ai.service';

const live = process.env.EXAM_ANALYSIS_AI_SMOKE === 'true' ? describe : describe.skip;

live('Knowledge diagnosis with the configured AI provider (synthetic data only)', () => {
  it('names concrete historical knowledge and cites only supported question numbers', async () => {
    const service = new ClassReportAiService(new GeminiQuestionService(new ConfigService()));
    const result = await service.analyze({
      exam: { title: 'Bài kiểm tra minh họa', className: 'Lớp thử nghiệm', subjectName: 'Lịch sử', totalPoints: 10 },
      policy: { supportThresholdPercent: 60 },
      summary: { enrolledStudentCount: 8, uniqueAttemptedStudentCount: 2, totalAttemptCount: 2, notStartedCount: 6, inProgressStudentCount: 0, submittedStudentCount: 2, averagePercentage: 25, medianPercentage: 25, averageDurationSeconds: 120 },
      supportStudentCount: 2,
      scoreDistribution: [{ range: '0-39%', count: 2 }], topics: [],
      questions: [
        { order: 1, topicName: 'Chưa gắn chủ đề', content: 'Theo thỏa thuận tại Hội nghị Ianta (2/1945), khu vực nào ở châu Âu thuộc phạm vi ảnh hưởng của Liên Xô?', explanation: 'Đông Âu thuộc phạm vi ảnh hưởng của Liên Xô, Tây Âu thuộc phạm vi ảnh hưởng của Mỹ và Anh.', correctAnswers: [{ label: 'A', text: 'Đông Âu' }], options: [{ label: 'A', text: 'Đông Âu', selectedCount: 0 }, { label: 'B', text: 'Tây Âu', selectedCount: 2 }], opportunityCount: 2, accuracy: 0, incorrectCount: 2, unansweredCount: 0 },
        { order: 2, topicName: 'Chưa gắn chủ đề', content: 'Ba cường quốc tham gia Hội nghị Ianta là những nước nào?', explanation: 'Liên Xô, Mỹ và Anh.', correctAnswers: [{ label: 'A', text: 'Liên Xô, Mỹ, Anh' }], opportunityCount: 2, accuracy: 50, incorrectCount: 1, unansweredCount: 0 },
      ],
    });
    expect(result.source).toBe('AI');
    expect(result.knowledgeGaps?.length).toBeGreaterThan(0);
    expect(result.knowledgeGaps?.every((gap) => gap.questionNumbers.every((number) => [1, 2].includes(number)))).toBe(true);
    expect(result.knowledgeGaps?.some((gap) => /Ianta|Đông Âu|phạm vi ảnh hưởng/i.test(gap.knowledge))).toBe(true);
    expect(result.knowledgeGaps?.every((gap) => gap.knowledge !== 'Kiến thức tổng hợp')).toBe(true);
  }, 75_000);
});
