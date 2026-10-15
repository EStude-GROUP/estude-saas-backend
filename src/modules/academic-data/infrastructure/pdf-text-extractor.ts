import pdfParse from 'pdf-parse';
import { normalizeVietnameseText } from '../../../common/utils/vietnamese-text.util';

interface PdfPageData {
  getTextContent(options: { normalizeWhitespace: boolean }): Promise<{
    items: Array<{ str?: string }>;
  }>;
}

export type PdfParser = (
  buffer: Buffer,
  options: { pagerender(pageData: PdfPageData): Promise<string> },
) => Promise<{ text?: string }>;

export interface ExtractedPdfPage {
  pageNumber: number;
  text: string;
}

export async function extractPdfTextPages(
  buffer: Buffer,
  parser: PdfParser = pdfParse,
): Promise<ExtractedPdfPage[]> {
  const pages: string[] = [];
  const result = await parser(buffer, {
    pagerender: async (pageData) => {
      const content = await pageData.getTextContent({ normalizeWhitespace: true });
      const text = content.items
        .map((item) => normalizeVietnameseText(item.str ?? ''))
        .join(' ')
        .replace(/[\t ]+/g, ' ')
        .trim();
      pages.push(text);
      return text;
    },
  });
  if (!pages.length && result.text?.trim()) pages.push(normalizeVietnameseText(result.text.trim()));
  return pages.map((text, index) => ({ pageNumber: index + 1, text }));
}
