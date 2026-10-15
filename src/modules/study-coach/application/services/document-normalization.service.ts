import { Injectable } from '@nestjs/common';
import { NormalizedDocumentPage } from '../../domain/study-coach-processing';
import { ExtractedDocumentPage } from './document-extraction.service';

export interface NormalizedDocument {
  text: string;
  pages: NormalizedDocumentPage[];
}

@Injectable()
export class DocumentNormalizationService {
  normalize(pages: ExtractedDocumentPage[]): NormalizedDocument {
    const normalizedPages: NormalizedDocumentPage[] = [];
    const pageTexts = pages.map((page) => this.normalizeText(page.text));
    const repeatedBoundaryLines = this.repeatedBoundaryLines(pageTexts);
    let cursor = 0;
    for (const [index, page] of pages.entries()) {
      const text = this.removeRepeatedBoundaries(pageTexts[index], repeatedBoundaryLines);
      const startCharacter = cursor;
      const endCharacter = startCharacter + text.length;
      normalizedPages.push({
        pageNumber: page.pageNumber,
        text,
        startCharacter,
        endCharacter,
      });
      cursor = endCharacter + 2;
    }
    return {
      text: normalizedPages.map((page) => page.text).join('\n\n'),
      pages: normalizedPages,
    };
  }

  normalizeText(value: string): string {
    return value
      .normalize('NFC')
      .replace(/\r\n?/g, '\n')
      .replace(/[\u00a0\t ]+/g, ' ')
      .replace(/([\p{L}])-\n([\p{Ll}])/gu, '$1$2')
      .split('\n')
      .map((line) => line.trim())
      .join('\n')
      .replace(/\n{3,}/g, '\n\n')
      .trim();
  }

  private repeatedBoundaryLines(pageTexts: string[]): Set<string> {
    if (pageTexts.length < 3) return new Set();
    const occurrences = new Map<string, number>();
    for (const text of pageTexts) {
      const lines = text.split('\n').map((line) => line.trim()).filter(Boolean);
      const boundaries = new Set([lines[0], lines.at(-1)].filter(this.isBoilerplateCandidate));
      for (const line of boundaries) {
        const key = this.boundaryKey(line);
        occurrences.set(key, (occurrences.get(key) ?? 0) + 1);
      }
    }
    const threshold = Math.max(3, Math.ceil(pageTexts.length * 0.6));
    return new Set(
      [...occurrences.entries()]
        .filter(([, count]) => count >= threshold)
        .map(([line]) => line),
    );
  }

  private removeRepeatedBoundaries(text: string, repeated: Set<string>): string {
    if (!repeated.size) return text;
    const lines = text.split('\n');
    while (lines.length && repeated.has(this.boundaryKey(lines[0]))) lines.shift();
    while (lines.length && repeated.has(this.boundaryKey(lines.at(-1) ?? ''))) lines.pop();
    return lines.join('\n').trim();
  }

  private readonly isBoilerplateCandidate = (line: string | undefined): line is string =>
    Boolean(line && line.length >= 3 && line.length <= 160);

  private boundaryKey(value: string): string {
    return value.normalize('NFKC').toLocaleLowerCase('vi').replace(/\s+/g, ' ').trim();
  }
}
