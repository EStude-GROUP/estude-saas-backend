import {
  extractPdfTextPages,
  PdfParser,
} from '../../../academic-data/infrastructure/pdf-text-extractor';
import { DocumentExtractionService, PdfDocumentExtractor } from './document-extraction.service';

describe('Study Coach document extraction', () => {
  it('extracts page text from a valid text-layer PDF parser result', async () => {
    const parser: PdfParser = async (_buffer, options) => {
      await options.pagerender({
        getTextContent: () => Promise.resolve({ items: [{ str: 'Trang' }, { str: 'một' }] }),
      });
      return { text: 'Trang một' };
    };
    await expect(extractPdfTextPages(Buffer.from('pdf'), parser)).resolves.toEqual([
      { pageNumber: 1, text: 'Trang một' },
    ]);
  });

  it('rejects an empty/scanned PDF without pretending OCR support', async () => {
    const extractor = {
      supports: () => true,
      extract: () => Promise.resolve([{ pageNumber: 1, text: '   ' }]),
    } as PdfDocumentExtractor;
    const service = new DocumentExtractionService(extractor);
    await expect(
      service.extract(
        { mimeType: 'application/pdf', originalName: 'scan.pdf' },
        Buffer.from('pdf'),
      ),
    ).rejects.toMatchObject({ code: 'EMPTY_DOCUMENT' });
  });

  it('propagates malformed PDF parsing failures', async () => {
    const parser: PdfParser = () => Promise.reject(new Error('malformed xref'));
    await expect(extractPdfTextPages(Buffer.from('broken'), parser)).rejects.toThrow(
      'malformed xref',
    );
  });

  it('rejects unsupported file types before extraction', async () => {
    const extract = jest.fn();
    const extractor = {
      supports: () => false,
      extract,
    } as unknown as PdfDocumentExtractor;
    const service = new DocumentExtractionService(extractor);
    await expect(
      service.extract(
        {
          mimeType: 'application/vnd.openxmlformats-officedocument.wordprocessingml.document',
          originalName: 'notes.docx',
        },
        Buffer.from('docx'),
      ),
    ).rejects.toMatchObject({ code: 'UNSUPPORTED_FILE_TYPE' });
    expect(extract).not.toHaveBeenCalled();
  });
});
