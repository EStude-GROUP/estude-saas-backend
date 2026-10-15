import { BadRequestException } from '@nestjs/common';
import { courseResourceFileType, verifyCourseResourceBytes } from './course-resource-file-policy';

const cases: Array<[string, string, Buffer]> = [
  ['sample.pdf', 'application/pdf', Buffer.from('%PDF-1.4\n')],
  ['sample.doc', 'application/msword', Buffer.from('d0cf11e0a1b11ae1', 'hex')],
  ['sample.docx', 'application/vnd.openxmlformats-officedocument.wordprocessingml.document', Buffer.from('PK\x03\x04[Content_Types].xml word/document.xml')],
  ['sample.ppt', 'application/vnd.ms-powerpoint', Buffer.from('d0cf11e0a1b11ae1', 'hex')],
  ['sample.pptx', 'application/vnd.openxmlformats-officedocument.presentationml.presentation', Buffer.from('PK\x03\x04[Content_Types].xml ppt/presentation.xml')],
  ['sample.xls', 'application/vnd.ms-excel', Buffer.from('d0cf11e0a1b11ae1', 'hex')],
  ['sample.xlsx', 'application/vnd.openxmlformats-officedocument.spreadsheetml.sheet', Buffer.from('PK\x03\x04[Content_Types].xml xl/workbook.xml')],
  ['sample.jpg', 'image/jpeg', Buffer.from('ffd8ffe000', 'hex')],
  ['sample.png', 'image/png', Buffer.from('89504e470d0a1a0a', 'hex')],
  ['sample.webp', 'image/webp', Buffer.from('RIFFxxxxWEBP')],
  ['sample.mp4', 'video/mp4', Buffer.from('xxxxftypisom')],
  ['sample.webm', 'video/webm', Buffer.from('1a45dfa3', 'hex')],
  ['sample.mp3', 'audio/mpeg', Buffer.from('ID3\x04\x00')],
  ['sample.m4a', 'audio/mp4', Buffer.from('xxxxftypM4A ')],
  ['sample.wav', 'audio/wav', Buffer.from('RIFFxxxxWAVE')],
];

describe('Course Resource file allowlist', () => {
  it.each(cases)('%s accepts matching MIME and signature', (name, mime, bytes) => {
    expect(courseResourceFileType(name, mime, bytes.length)).toBeDefined();
    expect(() => verifyCourseResourceBytes(name, mime, bytes)).not.toThrow();
  });
  it.each(['exe', 'dll', 'bat', 'cmd', 'sh', 'js', 'html', 'svg', 'zip'])('rejects .%s', (extension) => {
    expect(() => courseResourceFileType(`evil.${extension}`, 'application/pdf', 10)).toThrow(BadRequestException);
  });
  it('rejects generic octet-stream and extension/MIME mismatches', () => {
    expect(() => courseResourceFileType('sample.pdf', 'application/octet-stream', 10)).toThrow(BadRequestException);
    expect(() => courseResourceFileType('sample.pdf', 'image/png', 10)).toThrow(BadRequestException);
  });
  it('rejects oversize and mismatched bytes', () => {
    expect(() => courseResourceFileType('sample.pdf', 'application/pdf', 50 * 1024 * 1024 + 1)).toThrow(BadRequestException);
    expect(() => verifyCourseResourceBytes('sample.pdf', 'application/pdf', Buffer.from('MZ executable'))).toThrow(BadRequestException);
    expect(() => verifyCourseResourceBytes('sample.docx', cases[2][1], Buffer.from('PK\x03\x04random.zip'))).toThrow(BadRequestException);
  });
});
