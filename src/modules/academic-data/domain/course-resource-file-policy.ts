import { BadRequestException } from '@nestjs/common';

export const COURSE_RESOURCE_MAX_BYTES = 50 * 1024 * 1024;

const types: Record<string, { mime: string; kind: 'PDF' | 'DOCUMENT' | 'IMAGE' | 'VIDEO' | 'AUDIO'; signature: string }> = {
  pdf: { mime: 'application/pdf', kind: 'PDF', signature: 'pdf' },
  doc: { mime: 'application/msword', kind: 'DOCUMENT', signature: 'ole' },
  docx: { mime: 'application/vnd.openxmlformats-officedocument.wordprocessingml.document', kind: 'DOCUMENT', signature: 'word' },
  ppt: { mime: 'application/vnd.ms-powerpoint', kind: 'DOCUMENT', signature: 'ole' },
  pptx: { mime: 'application/vnd.openxmlformats-officedocument.presentationml.presentation', kind: 'DOCUMENT', signature: 'ppt' },
  xls: { mime: 'application/vnd.ms-excel', kind: 'DOCUMENT', signature: 'ole' },
  xlsx: { mime: 'application/vnd.openxmlformats-officedocument.spreadsheetml.sheet', kind: 'DOCUMENT', signature: 'xl' },
  jpg: { mime: 'image/jpeg', kind: 'IMAGE', signature: 'jpeg' },
  jpeg: { mime: 'image/jpeg', kind: 'IMAGE', signature: 'jpeg' },
  png: { mime: 'image/png', kind: 'IMAGE', signature: 'png' },
  webp: { mime: 'image/webp', kind: 'IMAGE', signature: 'webp' },
  mp4: { mime: 'video/mp4', kind: 'VIDEO', signature: 'mp4' },
  webm: { mime: 'video/webm', kind: 'VIDEO', signature: 'webm' },
  mp3: { mime: 'audio/mpeg', kind: 'AUDIO', signature: 'mp3' },
  m4a: { mime: 'audio/mp4', kind: 'AUDIO', signature: 'm4a' },
  wav: { mime: 'audio/wav', kind: 'AUDIO', signature: 'wav' },
};

export type CourseResourceFileType = typeof types[string];

export function courseResourceFileType(fileName: string, contentType: string, size: number): CourseResourceFileType {
  if (!Number.isInteger(size) || size < 1 || size > COURSE_RESOURCE_MAX_BYTES)
    throw new BadRequestException('File phải có dung lượng 1 byte đến 50 MiB');
  const extension = /^([^/\\]+)\.([a-z0-9]+)$/i.exec(fileName.trim())?.[2]?.toLowerCase();
  const match = extension ? types[extension] : undefined;
  if (!match || contentType.toLowerCase().trim() !== match.mime)
    throw new BadRequestException('Tên file, đuôi file và MIME không khớp loại tài nguyên được hỗ trợ');
  return match;
}

export function verifyCourseResourceBytes(fileName: string, contentType: string, bytes: Buffer): void {
  const expected = courseResourceFileType(fileName, contentType, bytes.length);
  const hex = bytes.subarray(0, 16).toString('hex');
  const ascii = bytes.subarray(0, 16).toString('latin1');
  const zip = hex.startsWith('504b0304');
  const marker = expected.signature === 'word' ? 'word/' : expected.signature === 'ppt' ? 'ppt/' : 'xl/';
  const valid = expected.signature === 'pdf' ? bytes.subarray(0, 5).toString('ascii') === '%PDF-' :
    expected.signature === 'ole' ? hex.startsWith('d0cf11e0a1b11ae1') :
    ['word', 'ppt', 'xl'].includes(expected.signature) ? zip && bytes.includes(Buffer.from('[Content_Types].xml')) && bytes.includes(Buffer.from(marker)) :
    expected.signature === 'jpeg' ? hex.startsWith('ffd8ff') :
    expected.signature === 'png' ? hex.startsWith('89504e470d0a1a0a') :
    expected.signature === 'webp' ? ascii.startsWith('RIFF') && ascii.slice(8, 12) === 'WEBP' :
    expected.signature === 'mp4' ? ascii.slice(4, 8) === 'ftyp' :
    expected.signature === 'webm' ? hex.startsWith('1a45dfa3') :
    expected.signature === 'mp3' ? ascii.startsWith('ID3') || (bytes[0] === 0xff && (bytes[1] & 0xe0) === 0xe0) :
    expected.signature === 'm4a' ? ascii.slice(4, 8) === 'ftyp' :
    expected.signature === 'wav' ? ascii.startsWith('RIFF') && ascii.slice(8, 12) === 'WAVE' : false;
  if (!valid) throw new BadRequestException('Nội dung file không khớp loại đã khai báo');
}
