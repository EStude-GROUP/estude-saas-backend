import { Injectable } from '@nestjs/common';
import { ZodError } from 'zod';
import {
  StudyCoachProcessingError,
  StudyCoachSourceChunk,
} from '../../domain/study-coach-processing';
import {
  GeneratedSourceReference,
  normalizeGeneratedText,
  StudyCoachContentBundle,
  studyCoachContentBundleSchema,
} from '../validation/study-coach-generation.schema';

@Injectable()
export class StudyCoachOutputValidator {
  validate(candidate: unknown, chunks: StudyCoachSourceChunk[]): StudyCoachContentBundle {
    let bundle: StudyCoachContentBundle;
    try {
      bundle = studyCoachContentBundleSchema.parse(candidate);
    } catch (cause) {
      throw new StudyCoachProcessingError(
        'INVALID_AI_OUTPUT',
        cause instanceof ZodError
          ? `AI output không đúng schema tại ${cause.issues[0]?.path.join('.') || 'root'}.`
          : 'AI output không đúng schema.',
        false,
        { cause },
      );
    }

    this.assertUnique(
      bundle.topics.map((topic) => topic.stableKey),
      'topic stableKey',
    );
    this.assertUnique(
      bundle.concepts.map((concept) => concept.stableKey),
      'concept stableKey',
    );
    const topicKeys = new Set(bundle.topics.map((topic) => topic.stableKey));
    const conceptKeys = new Set(bundle.concepts.map((concept) => concept.stableKey));

    for (const topic of bundle.topics) {
      if (
        topic.parentTopicStableKey &&
        (!topicKeys.has(topic.parentTopicStableKey) ||
          topic.parentTopicStableKey === topic.stableKey)
      ) {
        this.invalid(`Topic ${topic.stableKey} tham chiếu parent topic không hợp lệ.`);
      }
      topic.sourceReferences = this.validateReferences(topic.sourceReferences, chunks, true);
    }
    for (const concept of bundle.concepts) {
      if (!topicKeys.has(concept.topicStableKey)) {
        this.invalid(`Concept ${concept.stableKey} tham chiếu topic không tồn tại.`);
      }
      concept.sourceReferences = this.validateReferences(concept.sourceReferences, chunks, true);
    }
    for (const relation of bundle.relations) {
      if (
        !conceptKeys.has(relation.fromConceptStableKey) ||
        !conceptKeys.has(relation.toConceptStableKey) ||
        relation.fromConceptStableKey === relation.toConceptStableKey
      ) {
        this.invalid('Concept relation tham chiếu concept không hợp lệ.');
      }
      relation.sourceReferences = this.validateReferences(relation.sourceReferences, chunks, false);
    }
    for (const flashcard of bundle.flashcards) {
      if (!conceptKeys.has(flashcard.conceptStableKey)) {
        this.invalid('Flashcard tham chiếu concept không tồn tại.');
      }
      flashcard.sourceReferences = this.validateReferences(flashcard.sourceReferences, chunks, true);
    }
    for (const question of bundle.questions) {
      if (question.conceptStableKeys.some((key) => !conceptKeys.has(key))) {
        this.invalid('Question tham chiếu concept không tồn tại.');
      }
      question.sourceReferences = this.validateReferences(question.sourceReferences, chunks, true);
    }

    return {
      ...bundle,
      relations: this.deduplicate(bundle.relations, (relation) =>
        [relation.fromConceptStableKey, relation.toConceptStableKey, relation.type].join('|'),
      ),
      flashcards: this.deduplicate(bundle.flashcards, (flashcard) =>
        [
          flashcard.conceptStableKey,
          normalizeGeneratedText(flashcard.front),
          normalizeGeneratedText(flashcard.back),
        ].join('|'),
      ),
      questions: this.deduplicate(bundle.questions, (question) =>
        [
          normalizeGeneratedText(question.stem),
          ...question.options.map(normalizeGeneratedText),
        ].join('|'),
      ),
    };
  }

  private validateReferences(
    references: GeneratedSourceReference[],
    chunks: StudyCoachSourceChunk[],
    required: boolean,
  ): GeneratedSourceReference[] {
    const anchored = references.flatMap((reference) => {
      const resolved = this.resolveReference(reference, chunks);
      return resolved ? [resolved] : [];
    });
    const unique = this.deduplicate(
      anchored,
      (reference) => `${reference.chunkIndex}|${normalizeCitationText(reference.excerpt)}`,
    );
    if (required && !unique.length) {
      throw new StudyCoachProcessingError(
        'SOURCE_REFERENCE_INVALID',
        'AI output không có trích dẫn nào neo được vào document/chunk/page thực tế.',
      );
    }
    return unique;
  }

  private resolveReference(
    reference: GeneratedSourceReference,
    chunks: StudyCoachSourceChunk[],
  ): GeneratedSourceReference | null {
    const candidates = chunks
      .map((chunk) => {
        const match = groundedExcerpt(chunk.content, reference.excerpt);
        const locationBonus =
          chunk.chunkIndex === reference.chunkIndex && chunk.pageNumber === reference.pageNumber
            ? 0.02
            : chunk.pageNumber === reference.pageNumber
              ? 0.01
              : 0;
        return match ? { chunk, excerpt: match.excerpt, score: match.score + locationBonus } : null;
      })
      .filter((candidate): candidate is NonNullable<typeof candidate> => candidate !== null)
      .sort((left, right) => right.score - left.score || left.chunk.chunkIndex - right.chunk.chunkIndex);
    const resolved = candidates[0];
    if (!resolved) return null;
    return {
      pageNumber: resolved.chunk.pageNumber,
      chunkIndex: resolved.chunk.chunkIndex,
      section: resolved.chunk.section ?? null,
      excerpt: resolved.excerpt,
    };
  }

  private assertUnique(values: string[], label: string): void {
    if (new Set(values).size !== values.length) this.invalid(`Duplicate ${label}.`);
  }

  private deduplicate<T>(values: T[], keyOf: (value: T) => string): T[] {
    const seen = new Set<string>();
    return values.filter((value) => {
      const key = keyOf(value);
      if (seen.has(key)) return false;
      seen.add(key);
      return true;
    });
  }

  private invalid(message: string): never {
    throw new StudyCoachProcessingError('INVALID_AI_OUTPUT', message);
  }
}

interface GroundedExcerpt {
  excerpt: string;
  score: number;
}

function groundedExcerpt(content: string, excerpt: string): GroundedExcerpt | null {
  const normalizedContent = normalizeCitationText(content);
  const fragments = excerpt
    .split(/(?:\.{3}|…)/u)
    .map(normalizeCitationText)
    .filter((fragment) => fragment.length >= 8);
  if (fragments.length > 1) {
    if (fragments.every((fragment) => normalizedContent.includes(fragment))) {
      return { excerpt: excerpt.trim(), score: 1 };
    }
  }
  const normalizedExcerpt = normalizeCitationText(excerpt);
  if (normalizedExcerpt.length >= 8 && normalizedContent.includes(normalizedExcerpt)) {
    return { excerpt: excerpt.trim(), score: 1 };
  }

  const excerptTokens = uniqueTokens(normalizedExcerpt);
  if (excerptTokens.length < 3) return null;
  let best: GroundedExcerpt | null = null;
  for (const window of sourceWindows(content)) {
    const windowTokens = new Set(uniqueTokens(normalizeCitationText(window)));
    const matched = excerptTokens.filter((token) => windowTokens.has(token)).length;
    const coverage = matched / excerptTokens.length;
    if (matched < Math.min(4, excerptTokens.length) || coverage < 0.72) continue;
    const precision = matched / Math.max(matched, windowTokens.size);
    const score = coverage * 0.85 + precision * 0.15;
    if (!best || score > best.score) best = { excerpt: window, score };
  }
  return best;
}

function normalizeCitationText(value: string): string {
  return value
    .normalize('NFKD')
    .replace(/\p{M}/gu, '')
    .replace(/đ/giu, 'd')
    .toLocaleLowerCase('vi')
    .replace(/[^\p{L}\p{N}]+/gu, ' ')
    .replace(/\s+/g, ' ')
    .trim();
}

function uniqueTokens(value: string): string[] {
  return [...new Set(value.split(' ').filter((token) => token.length > 1))];
}

function sourceWindows(content: string): string[] {
  const units = content
    .split(/\n+|(?<=[.!?])\s+/u)
    .flatMap(splitLongSourceUnit)
    .map((unit) => unit.trim())
    .filter((unit) => unit.length >= 8);
  const windows: string[] = [];
  for (let start = 0; start < units.length; start += 1) {
    let window = '';
    for (let offset = 0; offset < 3 && start + offset < units.length; offset += 1) {
      const next = window ? `${window} ${units[start + offset]}` : units[start + offset];
      if (next.length > 1_200) break;
      window = next;
      windows.push(window);
    }
  }
  return windows;
}

function splitLongSourceUnit(value: string): string[] {
  if (value.length <= 1_200) return [value];
  const parts: string[] = [];
  for (let start = 0; start < value.length; start += 1_000) {
    parts.push(value.slice(start, start + 1_200));
  }
  return parts;
}
