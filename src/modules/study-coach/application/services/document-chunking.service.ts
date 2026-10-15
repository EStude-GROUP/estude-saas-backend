import { Injectable } from '@nestjs/common';
import { NormalizedDocumentPage, StudyCoachSourceChunk } from '../../domain/study-coach-processing';

const TARGET_CHUNK_CHARACTERS = 5_000;
const MIN_BREAK_SEARCH_CHARACTERS = 2_500;

@Injectable()
export class DocumentChunkingService {
  chunk(pages: NormalizedDocumentPage[]): StudyCoachSourceChunk[] {
    const chunks: StudyCoachSourceChunk[] = [];
    for (const page of pages) {
      let cursor = 0;
      while (cursor < page.text.length) {
        const end = this.findBoundary(page.text, cursor);
        const raw = page.text.slice(cursor, end);
        const leading = raw.length - raw.trimStart().length;
        const content = raw.trim();
        if (content) {
          const localStart = cursor + leading;
          chunks.push({
            chunkIndex: chunks.length,
            pageNumber: page.pageNumber,
            section: this.detectHeading(content),
            content,
            startCharacter: page.startCharacter + localStart,
            endCharacter: page.startCharacter + localStart + content.length,
          });
        }
        cursor = Math.max(end, cursor + 1);
      }
    }
    return chunks;
  }

  private findBoundary(text: string, start: number): number {
    const hardEnd = Math.min(text.length, start + TARGET_CHUNK_CHARACTERS);
    if (hardEnd === text.length) return hardEnd;
    const minimum = start + MIN_BREAK_SEARCH_CHARACTERS;
    const paragraphBreak = text.lastIndexOf('\n\n', hardEnd);
    if (paragraphBreak >= minimum) return paragraphBreak + 2;
    const lineBreak = text.lastIndexOf('\n', hardEnd);
    if (lineBreak >= minimum) return lineBreak + 1;
    const sentenceBreak = Math.max(
      text.lastIndexOf('. ', hardEnd),
      text.lastIndexOf('? ', hardEnd),
      text.lastIndexOf('! ', hardEnd),
    );
    if (sentenceBreak >= minimum) return sentenceBreak + 2;
    const whitespace = text.lastIndexOf(' ', hardEnd);
    return whitespace >= minimum ? whitespace + 1 : hardEnd;
  }

  private detectHeading(content: string): string | undefined {
    const firstLine = content.split('\n', 1)[0]?.trim();
    if (!firstLine || firstLine.length > 120 || /[.!?]$/.test(firstLine)) return undefined;
    return firstLine;
  }
}
