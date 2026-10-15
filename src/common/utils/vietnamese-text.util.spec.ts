import { normalizeVietnameseText } from './vietnamese-text.util';

describe('normalizeVietnameseText', () => {
  it('repairs legacy PDF glyphs used for Vietnamese ư and Ư', () => {
    expect(normalizeVietnameseText('Vùng ảnh hƣởng · HƢỞNG')).toBe('Vùng ảnh hưởng · HƯỞNG');
  });
});
