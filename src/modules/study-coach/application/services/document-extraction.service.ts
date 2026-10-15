import { Injectable } from '@nestjs/common';
import { extractPdfTextPages } from '../../../academic-data/infrastructure/pdf-text-extractor';
import { StudyCoachProcessingError } from '../../domain/study-coach-processing';

export interface ExtractableMaterial {
  mimeType: string;
  originalName: string;
}

export interface ExtractedDocumentPage {
  pageNumber: number;
  text: string;
}

export interface DocumentExtractor {
  supports(material: ExtractableMaterial): boolean;
  extract(buffer: Buffer): Promise<ExtractedDocumentPage[]>;
}

@Injectable()
export class PdfDocumentExtractor implements DocumentExtractor {
  supports(material: ExtractableMaterial): boolean {
    return (
      material.mimeType.toLowerCase() === 'application/pdf' ||
      material.originalName.toLowerCase().endsWith('.pdf')
    );
  }

  async extract(buffer: Buffer): Promise<ExtractedDocumentPage[]> {
    try {
      return await extractPdfTextPages(buffer);
    } catch (cause) {
      throw new StudyCoachProcessingError(
        'INVALID_DOCUMENT',
        'PDF không hợp lệ hoặc không thể trích xuất văn bản.',
        false,
        { cause },
      );
    }
  }
}

@Injectable()
export class DocumentExtractionService {
  constructor(private readonly pdfExtractor: PdfDocumentExtractor) {}

  async extract(material: ExtractableMaterial, buffer: Buffer): Promise<ExtractedDocumentPage[]> {
    if (!this.pdfExtractor.supports(material)) {
      throw new StudyCoachProcessingError(
        'UNSUPPORTED_FILE_TYPE',
        'AI Study Coach hiện chỉ hỗ trợ PDF có lớp văn bản.',
      );
    }
    const pages = await this.pdfExtractor.extract(buffer);
    if (!pages.some((page) => page.text.trim())) {
      throw new StudyCoachProcessingError(
        'EMPTY_DOCUMENT',
        'PDF không chứa văn bản có thể trích xuất; PDF scan/OCR chưa được hỗ trợ.',
      );
    }
    return pages;
  }
}
