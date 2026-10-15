import { createHash } from 'node:crypto';

export interface ContentVisibility {
  status?: string | null;
  deletedAt?: Date | null;
  availableFrom?: Date | null;
  availableUntil?: Date | null;
}

// Only ClassTopic predates lifecycle. Lessons/resources always have explicit status.
export function topicStatus(topic: ContentVisibility): 'DRAFT' | 'PUBLISHED' | 'ARCHIVED' {
  return (topic.status ?? 'PUBLISHED') as 'DRAFT' | 'PUBLISHED' | 'ARCHIVED';
}

export function isContentVisible(
  item: ContentVisibility,
  now = new Date(),
  legacyTopic = false,
): boolean {
  return (
    !item.deletedAt &&
    (legacyTopic ? topicStatus(item) : item.status) === 'PUBLISHED' &&
    (!item.availableFrom || item.availableFrom <= now) &&
    (!item.availableUntil || now < item.availableUntil)
  );
}

export function legacyLessonId(topicId: string): string {
  return createHash('sha256').update(`estude:legacy-lesson:${topicId}`).digest('hex').slice(0, 24);
}

export function legacyResourceId(topicId: string, materialId: string): string {
  return createHash('sha256')
    .update(`estude:legacy-resource:${topicId}:${materialId}`)
    .digest('hex')
    .slice(0, 24);
}

export function resourceType(
  mimeType: string,
): 'FILE' | 'PDF' | 'DOCUMENT' | 'IMAGE' | 'VIDEO' | 'AUDIO' {
  if (mimeType === 'application/pdf') return 'PDF';
  if (mimeType.startsWith('image/')) return 'IMAGE';
  if (mimeType.startsWith('video/')) return 'VIDEO';
  if (mimeType.startsWith('audio/')) return 'AUDIO';
  if (/word|excel|spreadsheet|powerpoint|presentation|text\//.test(mimeType)) return 'DOCUMENT';
  return 'FILE';
}
