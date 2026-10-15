import { StudyCoachSourceChunk } from './domain/study-coach-processing';
import { StudyCoachContentBundle } from './application/validation/study-coach-generation.schema';

export const sourceText = 'Định luật thứ hai Newton cho biết lực bằng khối lượng nhân gia tốc.';

export const sourceChunks: StudyCoachSourceChunk[] = [
  {
    chunkIndex: 0,
    pageNumber: 1,
    section: 'Định luật Newton',
    content: sourceText,
    startCharacter: 0,
    endCharacter: sourceText.length,
  },
];

export function validStudyCoachBundle(): StudyCoachContentBundle {
  const sourceReferences = [
    {
      pageNumber: 1,
      chunkIndex: 0,
      section: 'Định luật Newton',
      excerpt: sourceText,
    },
  ];
  return {
    knowledgeMap: {
      title: 'Động lực học',
      summary: 'Các khái niệm nền tảng về lực, khối lượng và gia tốc.',
    },
    topics: [
      {
        stableKey: 'dong-luc-hoc',
        parentTopicStableKey: null,
        title: 'Động lực học',
        description: 'Quan hệ giữa lực và chuyển động.',
        order: 0,
        sourceReferences,
      },
    ],
    concepts: [
      {
        stableKey: 'dinh-luat-hai-newton',
        topicStableKey: 'dong-luc-hoc',
        title: 'Định luật II Newton',
        explanation: 'Lực tổng hợp bằng khối lượng nhân với gia tốc.',
        importance: 'CORE' as const,
        sourceReferences,
      },
    ],
    relations: [],
    flashcards: [
      {
        conceptStableKey: 'dinh-luat-hai-newton',
        front: 'Định luật II Newton phát biểu thế nào?',
        back: 'Lực tổng hợp bằng khối lượng nhân với gia tốc.',
        difficulty: 'EASY' as const,
        sourceReferences,
      },
    ],
    questions: [
      {
        type: 'SINGLE_CHOICE' as const,
        stem: 'Biểu thức nào mô tả định luật II Newton?',
        options: ['F = ma', 'F = m/a', 'F = a/m', 'F = m + a'],
        correctOptionIndexes: [0],
        explanation: 'Theo định luật II Newton, lực bằng khối lượng nhân gia tốc.',
        difficulty: 'EASY' as const,
        conceptStableKeys: ['dinh-luat-hai-newton'],
        misconceptionTag: null,
        sourceReferences,
      },
    ],
  };
}
