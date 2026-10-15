import { formatStudyMaterialSection } from './study-material-section';

describe('study material section formatting', () => {
  it('preserves valid theory, diagnosis and page references', () => {
    const section = { title: 'Mục 1', page: 2, theory: 'Lý thuyết', diagnosis: 'Cần ôn lại' };
    expect(formatStudyMaterialSection(section, 'theory')).toBe('Mục 1: Lý thuyết');
    expect(formatStudyMaterialSection(section, 'diagnosis')).toBe('Mục 1: Cần ôn lại');
    expect(formatStudyMaterialSection(section, 'theory', true)).toBe('Mục 1 · trang 2: Lý thuyết');
  });

  it.each([undefined, null, {}, [], 42])('ignores invalid JSON text fields: %p', (value: unknown) => {
    expect(formatStudyMaterialSection({ title: value, theory: value }, 'theory', true))
      .toBe('Mục cần ôn: ');
    expect(formatStudyMaterialSection({ title: 'Mục 1', diagnosis: value }, 'diagnosis'))
      .toBe('Mục 1: ');
  });

  it.each([undefined, null, {}, '2', 0, -1, 1.5, Infinity, NaN])(
    'omits invalid page references: %p',
    (page: unknown) => {
      expect(formatStudyMaterialSection({ title: 'Mục 1', page }, 'theory', true))
        .toBe('Mục 1: ');
    },
  );
});
