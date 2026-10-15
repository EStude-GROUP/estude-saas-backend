import { studySupportSchema } from './study-support.validator';

const practiceQuestion = (content: string) => ({
  content,
  options: ['A', 'B', 'C', 'D'].map((key) => ({ key, text: `Phương án ${key}` })),
  correctAnswer: 'A',
  explanation: 'Giải thích dựa trên ví dụ trong tài liệu.',
});
const area = {
  areaId: 'area-1',
  diagnosis: 'Cần ôn lại các định nghĩa.',
  reviewSummary: 'Đọc lại định nghĩa và ví dụ mẫu.',
  keyPoints: ['Định nghĩa'],
  practiceQuestions: [
    practiceQuestion('Đặc điểm nào thuộc cấu trúc dữ liệu này?'),
    practiceQuestion('Trong ví dụ dưới đây, thao tác thêm nút thực hiện thế nào?'),
    practiceQuestion('Điều kiện kết thúc vòng lặp là gì?'),
  ],
};
area.practiceQuestions.push(
  practiceQuestion('Câu mở rộng thứ tư trong cùng vùng kiến thức?'),
  practiceQuestion('Câu vận dụng thứ năm trong cùng vùng kiến thức?'),
);

describe('study support validation', () => {
  it('accepts a complete structured report', () => {
    expect(
      studySupportSchema.safeParse({
        analysisSummary: 'Ôn lại phần cấu trúc dữ liệu.',
        areas: [area],
      }).success,
    ).toBe(true);
  });
  it('rejects duplicate area IDs', () => {
    expect(
      studySupportSchema.safeParse({
        analysisSummary: 'Ôn lại phần cấu trúc dữ liệu.',
        areas: [area, area],
      }).success,
    ).toBe(false);
  });
  it('rejects duplicate option keys despite valid JSON', () => {
    const invalid = {
      ...area,
      practiceQuestions: area.practiceQuestions.map((question) => ({
        ...question,
        options: question.options.map((option) => ({ ...option, key: 'A' })),
      })),
    };
    expect(
      studySupportSchema.safeParse({
        analysisSummary: 'Ôn lại phần cấu trúc dữ liệu.',
        areas: [invalid],
      }).success,
    ).toBe(false);
  });
  it('requires five distinct practice questions', () => {
    expect(
      studySupportSchema.safeParse({
        analysisSummary: 'Ôn lại phần cấu trúc dữ liệu.',
        areas: [{ ...area, practiceQuestions: Array(5).fill(area.practiceQuestions[0]) }],
      }).success,
    ).toBe(false);
  });
});
