import { ContentHashService } from './content-hash.service';
import { DocumentChunkingService } from './document-chunking.service';
import { DocumentNormalizationService } from './document-normalization.service';

describe('Study Coach document preprocessing', () => {
  const normalization = new DocumentNormalizationService();

  it('normalizes Unicode and whitespace while preserving headings and paragraphs', () => {
    const result = normalization.normalize([
      {
        pageNumber: 1,
        text: '  HEADING\r\n\r\n\r\nCafé\t là   thuật ngữ.\r\n\r\nĐoạn hai.  ',
      },
    ]);
    expect(result.text).toBe('HEADING\n\nCafé là thuật ngữ.\n\nĐoạn hai.');
    expect(result.text.normalize('NFC')).toBe(result.text);
  });

  it('creates deterministic hashes and changes them when source content changes', () => {
    const hashing = new ContentHashService();
    expect(hashing.calculate('same')).toBe(hashing.calculate('same'));
    expect(hashing.calculate('same')).not.toBe(hashing.calculate('changed'));
  });

  it('chunks deterministically at paragraph boundaries with provenance ranges', () => {
    const paragraph = 'Nội dung có ý nghĩa. '.repeat(400);
    const pages = normalization.normalize([
      { pageNumber: 2, text: `CHƯƠNG MỘT\n\n${paragraph}\n\nĐoạn kết.` },
    ]).pages;
    const service = new DocumentChunkingService();
    const first = service.chunk(pages);
    const second = service.chunk(pages);
    expect(second).toEqual(first);
    expect(first.length).toBeGreaterThan(1);
    expect(first.every((chunk) => chunk.pageNumber === 2)).toBe(true);
    expect(first[0].startCharacter).toBeLessThan(first[0].endCharacter);
  });
});
