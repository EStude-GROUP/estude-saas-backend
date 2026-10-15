import { DocumentNormalizationService } from './document-normalization.service';

describe('DocumentNormalizationService', () => {
  const service = new DocumentNormalizationService();

  it('removes repeated page headers and footers without removing page content', () => {
    const result = service.normalize([
      { pageNumber: 1, text: 'Course header\nAlpha content\nPage footer' },
      { pageNumber: 2, text: 'Course header\nBeta content\nPage footer' },
      { pageNumber: 3, text: 'Course header\nGamma content\nPage footer' },
    ]);
    expect(result.pages.map(({ text }) => text)).toEqual([
      'Alpha content',
      'Beta content',
      'Gamma content',
    ]);
  });

  it('joins words hyphenated across extracted PDF lines', () => {
    expect(service.normalizeText('auto-\nmat hữu hạn')).toBe('automat hữu hạn');
  });
});
