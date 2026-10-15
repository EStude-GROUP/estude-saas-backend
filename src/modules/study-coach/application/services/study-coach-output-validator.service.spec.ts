import { StudyCoachProcessingError } from '../../domain/study-coach-processing';
import { sourceChunks, validStudyCoachBundle } from '../../study-coach-test.fixture';
import { StudyCoachOutputValidator } from './study-coach-output-validator.service';

describe('StudyCoachOutputValidator', () => {
  const validator = new StudyCoachOutputValidator();

  it('accepts a valid structured content bundle', () => {
    expect(validator.validate(validStudyCoachBundle(), sourceChunks).questions).toHaveLength(1);
  });

  it('rejects malformed structured output', () => {
    expect(() => validator.validate({ prose: 'not a bundle' }, sourceChunks)).toThrow(
      StudyCoachProcessingError,
    );
  });

  it('rejects duplicate concept stable keys', () => {
    const bundle = validStudyCoachBundle();
    bundle.concepts.push({ ...bundle.concepts[0] });
    expect(() => validator.validate(bundle, sourceChunks)).toThrow('Duplicate concept stableKey');
  });

  it('rejects invalid concept references from questions', () => {
    const bundle = validStudyCoachBundle();
    bundle.questions[0].conceptStableKeys = ['missing-concept'];
    expect(() => validator.validate(bundle, sourceChunks)).toThrow(
      'Question tham chiếu concept không tồn tại',
    );
  });

  it('rejects invalid relations', () => {
    const bundle = validStudyCoachBundle();
    bundle.relations.push({
      fromConceptStableKey: 'dinh-luat-hai-newton',
      toConceptStableKey: 'missing-concept',
      type: 'RELATED_TO',
      sourceReferences: [],
    });
    expect(() => validator.validate(bundle, sourceChunks)).toThrow(
      'Concept relation tham chiếu concept không hợp lệ',
    );
  });

  it('rejects fabricated excerpt provenance', () => {
    const bundle = validStudyCoachBundle();
    bundle.flashcards[0].sourceReferences[0].excerpt =
      'Nội dung hoàn toàn khác không xuất hiện trong bất kỳ phần nào của tài liệu.';
    expect(() => validator.validate(bundle, sourceChunks)).toThrow(
      'không có trích dẫn nào neo được vào document/chunk/page',
    );
  });

  it('anchors harmless citation formatting differences to the backend source metadata', () => {
    const bundle = validStudyCoachBundle();
    bundle.flashcards[0].sourceReferences[0] = {
      pageNumber: 99,
      chunkIndex: 99,
      section: 'AI supplied heading',
      excerpt: 'Dinh luat thu hai Newton cho biet: luc bang khoi luong nhan gia toc.',
    };

    const validated = validator.validate(bundle, sourceChunks);

    expect(validated.flashcards[0].sourceReferences).toEqual([
      {
        pageNumber: 1,
        chunkIndex: 0,
        section: 'Định luật Newton',
        excerpt: 'Dinh luat thu hai Newton cho biet: luc bang khoi luong nhan gia toc.',
      },
    ]);
  });

  it('drops an invalid optional citation when a required object still has a grounded citation', () => {
    const bundle = validStudyCoachBundle();
    bundle.concepts[0].sourceReferences.push({
      pageNumber: 1,
      chunkIndex: 0,
      section: null,
      excerpt: 'Nội dung này hoàn toàn không tồn tại trong tài liệu.',
    });

    const validated = validator.validate(bundle, sourceChunks);

    expect(validated.concepts[0].sourceReferences).toHaveLength(1);
  });

  it('replaces a close AI paraphrase with the actual PDF source window', () => {
    const bundle = validStudyCoachBundle();
    const actualSource =
      'Nucleotide gồm 3 thành phần: đường deoxiribose (C5H10O4), nhóm phosphate (H3PO4) và một trong bốn loại bazơ nitơ (A, T, G, X).';
    bundle.flashcards[0].sourceReferences[0] = {
      pageNumber: 88,
      chunkIndex: 88,
      section: 'Cấu trúc ADN',
      excerpt:
        'Mỗi nucleotide gồm ba thành phần là đường deoxiribose, nhóm phosphate và một bazơ nitơ.',
    };

    const validated = validator.validate(bundle, [
      ...sourceChunks,
      {
        chunkIndex: 1,
        pageNumber: 2,
        content: actualSource,
        startCharacter: 100,
        endCharacter: 100 + actualSource.length,
      },
    ]);

    expect(validated.flashcards[0].sourceReferences).toEqual([
      {
        pageNumber: 2,
        chunkIndex: 1,
        section: null,
        excerpt: actualSource,
      },
    ]);
  });

  it('rejects more than 30 questions', () => {
    const bundle = validStudyCoachBundle();
    bundle.questions = Array.from({ length: 31 }, (_, index) => ({
      ...bundle.questions[0],
      stem: `Câu hỏi lý thuyết hợp lệ số ${index}?`,
    }));
    expect(() => validator.validate(bundle, sourceChunks)).toThrow(StudyCoachProcessingError);
  });

  it('rejects more than 30 flashcards', () => {
    const bundle = validStudyCoachBundle();
    bundle.flashcards = Array.from({ length: 31 }, (_, index) => ({
      ...bundle.flashcards[0],
      front: `Mặt trước flashcard hợp lệ số ${index + 1}`,
    }));
    expect(() => validator.validate(bundle, sourceChunks)).toThrow(StudyCoachProcessingError);
  });

  it('rejects excessive citations on a generated learning object', () => {
    const bundle = validStudyCoachBundle();
    const reference = bundle.concepts[0].sourceReferences[0];
    bundle.concepts[0].sourceReferences = [reference, reference, reference];
    expect(() => validator.validate(bundle, sourceChunks)).toThrow(StudyCoachProcessingError);
  });

  it('rejects essay and invalid correct option indexes', () => {
    const essay = validStudyCoachBundle() as unknown as {
      questions: Array<Record<string, unknown>>;
    };
    essay.questions[0].type = 'ESSAY';
    expect(() => validator.validate(essay, sourceChunks)).toThrow(StudyCoachProcessingError);

    const invalidIndex = validStudyCoachBundle();
    invalidIndex.questions[0].correctOptionIndexes = [99];
    expect(() => validator.validate(invalidIndex, sourceChunks)).toThrow(StudyCoachProcessingError);
  });

  it('validates all objective question types including fill in the blank', () => {
    const bundle = validStudyCoachBundle();
    const sourceReferences = bundle.questions[0].sourceReferences;
    bundle.questions = [
      bundle.questions[0],
      {
        ...bundle.questions[0],
        type: 'MULTIPLE_CHOICE',
        stem: 'Các đại lượng nào xuất hiện trong định luật II Newton?',
        options: ['Lực', 'Khối lượng', 'Gia tốc'],
        correctOptionIndexes: [0, 1, 2],
        sourceReferences,
      },
      {
        ...bundle.questions[0],
        type: 'TRUE_FALSE',
        stem: 'Lực bằng khối lượng nhân gia tốc là đúng hay sai?',
        options: ['Đúng', 'Sai'],
        correctOptionIndexes: [0],
        sourceReferences,
      },
      {
        ...bundle.questions[0],
        type: 'FILL_BLANK',
        stem: 'Theo định luật II Newton, lực bằng khối lượng nhân với ___.',
        options: ['gia tốc'],
        correctOptionIndexes: [0],
        sourceReferences,
      },
    ];
    expect(validator.validate(bundle, sourceChunks).questions).toHaveLength(4);
  });

  it('rejects a fill-blank question that exposes distractors or has no blank marker', () => {
    const bundle = validStudyCoachBundle();
    bundle.questions = [{
      ...bundle.questions[0],
      type: 'FILL_BLANK',
      stem: 'Theo định luật II Newton, lực bằng khối lượng nhân gia tốc.',
      options: ['gia tốc', 'vận tốc'],
      correctOptionIndexes: [0],
    }];
    expect(() => validator.validate(bundle, sourceChunks)).toThrow(StudyCoachProcessingError);
  });

  it('deduplicates identical flashcards and questions deterministically', () => {
    const bundle = validStudyCoachBundle();
    bundle.flashcards.push({ ...bundle.flashcards[0] });
    bundle.questions.push({ ...bundle.questions[0] });
    const validated = validator.validate(bundle, sourceChunks);
    expect(validated.flashcards).toHaveLength(1);
    expect(validated.questions).toHaveLength(1);
  });
});
