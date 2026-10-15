/** Repairs legacy Vietnamese glyphs emitted by some embedded PDF font maps. */
export function normalizeVietnameseText(value: string): string {
  return value.normalize('NFC').replace(/Ƣ/g, 'Ư').replace(/ƣ/g, 'ư');
}
