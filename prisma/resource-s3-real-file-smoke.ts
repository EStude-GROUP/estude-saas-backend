import { createHash, randomUUID } from 'node:crypto';
import { readFile } from 'node:fs/promises';
import { resolve } from 'node:path';
import ExcelJS from 'exceljs';
import JSZip from 'jszip';
import { S3StorageService } from '../src/modules/academic-data/infrastructure/s3-storage.service';
import { courseResourceFileType, verifyCourseResourceBytes } from '../src/modules/academic-data/domain/course-resource-file-policy';

type Fixture = { name: string; mime: string; bytes: Buffer; origin: string };
const hash = (bytes: Buffer) => createHash('sha256').update(bytes).digest('hex');
const storage = new S3StorageService();

async function remote(url: string, name: string, mime: string): Promise<Fixture> {
  const response = await fetch(url, { signal: AbortSignal.timeout(30000) });
  if (!response.ok) throw new Error(`Fixture download ${name} failed: ${response.status}`);
  const bytes = Buffer.from(await response.arrayBuffer());
  return { name, mime, bytes, origin: url };
}

export async function mp4(): Promise<Buffer> {
  return (await remote('https://interactive-examples.mdn.mozilla.net/media/cc0-videos/flower.mp4',
    'sample.mp4', 'video/mp4')).bytes;
}

export async function mp3(): Promise<Buffer> {
  return (await remote('https://interactive-examples.mdn.mozilla.net/media/cc0-audio/t-rex-roar.mp3',
    'sample.mp3', 'audio/mpeg')).bytes;
}

export async function docx(): Promise<Buffer> {
  const zip = new JSZip();
  zip.file('[Content_Types].xml', '<?xml version="1.0" encoding="UTF-8" standalone="yes"?><Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"><Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/><Default Extension="xml" ContentType="application/xml"/><Override PartName="/word/document.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.document.main+xml"/></Types>');
  zip.file('_rels/.rels', '<?xml version="1.0" encoding="UTF-8" standalone="yes"?><Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument" Target="word/document.xml"/></Relationships>');
  zip.file('word/document.xml', '<?xml version="1.0" encoding="UTF-8" standalone="yes"?><w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main"><w:body><w:p><w:r><w:t>Estude Resource smoke test</w:t></w:r></w:p><w:sectPr/></w:body></w:document>');
  return zip.generateAsync({ type: 'nodebuffer' });
}

export async function pptx(): Promise<Buffer> {
  const zip = new JSZip();
  zip.file('[Content_Types].xml', '<?xml version="1.0" encoding="UTF-8" standalone="yes"?><Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"><Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/><Default Extension="xml" ContentType="application/xml"/><Override PartName="/ppt/presentation.xml" ContentType="application/vnd.openxmlformats-officedocument.presentationml.presentation.main+xml"/><Override PartName="/ppt/slides/slide1.xml" ContentType="application/vnd.openxmlformats-officedocument.presentationml.slide+xml"/></Types>');
  zip.file('_rels/.rels', '<?xml version="1.0" encoding="UTF-8" standalone="yes"?><Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument" Target="ppt/presentation.xml"/></Relationships>');
  zip.file('ppt/presentation.xml', '<?xml version="1.0" encoding="UTF-8" standalone="yes"?><p:presentation xmlns:a="http://schemas.openxmlformats.org/drawingml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships" xmlns:p="http://schemas.openxmlformats.org/presentationml/2006/main"><p:sldIdLst><p:sldId id="256" r:id="rId1"/></p:sldIdLst><p:sldSz cx="9144000" cy="6858000" type="screen4x3"/><p:notesSz cx="6858000" cy="9144000"/></p:presentation>');
  zip.file('ppt/_rels/presentation.xml.rels', '<?xml version="1.0" encoding="UTF-8" standalone="yes"?><Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/slide" Target="slides/slide1.xml"/></Relationships>');
  zip.file('ppt/slides/slide1.xml', '<?xml version="1.0" encoding="UTF-8" standalone="yes"?><p:sld xmlns:a="http://schemas.openxmlformats.org/drawingml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships" xmlns:p="http://schemas.openxmlformats.org/presentationml/2006/main"><p:cSld><p:spTree><p:nvGrpSpPr><p:cNvPr id="1" name=""/><p:cNvGrpSpPr/><p:nvPr/></p:nvGrpSpPr><p:grpSpPr><a:xfrm><a:off x="0" y="0"/><a:ext cx="0" cy="0"/><a:chOff x="0" y="0"/><a:chExt cx="0" cy="0"/></a:xfrm></p:grpSpPr><p:sp><p:nvSpPr><p:cNvPr id="2" name="Smoke text"/><p:cNvSpPr/><p:nvPr/></p:nvSpPr><p:spPr><a:xfrm><a:off x="914400" y="914400"/><a:ext cx="7315200" cy="914400"/></a:xfrm><a:prstGeom prst="rect"><a:avLst/></a:prstGeom></p:spPr><p:txBody><a:bodyPr/><a:lstStyle/><a:p><a:r><a:rPr lang="en-US"/><a:t>Estude Resource smoke test</a:t></a:r></a:p></p:txBody></p:sp></p:spTree></p:cSld><p:clrMapOvr><a:masterClrMapping/></p:clrMapOvr></p:sld>');
  return zip.generateAsync({ type: 'nodebuffer' });
}

export async function xlsx(): Promise<Buffer> {
  const workbook = new ExcelJS.Workbook();
  workbook.addWorksheet('Smoke').addRow(['Estude Resource smoke test', 1]);
  return Buffer.from(await workbook.xlsx.writeBuffer());
}

export async function png(): Promise<Buffer> {
  return readFile(resolve(process.cwd(), '../estude-frontend/public/estude-logo.png'));
}

async function fixtures(): Promise<Fixture[]> {
  const [pdf, video, audio] = await Promise.all([
    remote('https://interactive-examples.mdn.mozilla.net/media/examples/In-CC0.pdf', 'sample.pdf', 'application/pdf'),
    (async () => ({ name: 'sample.mp4', mime: 'video/mp4', bytes: await mp4(), origin: 'MDN flower.mp4' }))(),
    (async () => ({ name: 'sample.mp3', mime: 'audio/mpeg', bytes: await mp3(), origin: 'MDN t-rex-roar.mp3' }))(),
  ]);
  return [pdf,
    { name: 'sample.docx', mime: 'application/vnd.openxmlformats-officedocument.wordprocessingml.document', bytes: await docx(), origin: 'generated complete OOXML package' },
    { name: 'sample.pptx', mime: 'application/vnd.openxmlformats-officedocument.presentationml.presentation', bytes: await pptx(), origin: 'generated OOXML presentation with one slide' },
    { name: 'sample.xlsx', mime: 'application/vnd.openxmlformats-officedocument.spreadsheetml.sheet', bytes: await xlsx(), origin: 'ExcelJS workbook' },
    { name: 'sample.png', mime: 'image/png', bytes: await png(), origin: 'repo logo asset' },
    video, audio];
}

async function main() {
  const mode = process.argv[2];
  if (mode !== 'check-fixtures' && mode !== 'storage-smoke') throw new Error('Use check-fixtures or storage-smoke');
  const samples = await fixtures();
  for (const sample of samples) {
    courseResourceFileType(sample.name, sample.mime, sample.bytes.length);
    verifyCourseResourceBytes(sample.name, sample.mime, sample.bytes);
    if (sample.name.endsWith('x') && ['docx', 'pptx', 'xlsx'].includes(sample.name.split('.').at(-1)!)) {
      const archive = await JSZip.loadAsync(sample.bytes, { checkCRC32: true });
      if (!archive.file('[Content_Types].xml')) throw new Error(`Invalid OOXML fixture: ${sample.name}`);
    }
  }
  const pdf = samples.find((sample) => sample.name === 'sample.pdf')!;
  const png = samples.find((sample) => sample.name === 'sample.png')!;
  const negativeCases = [
    () => courseResourceFileType('sample.exe', 'application/pdf', pdf.bytes.length),
    () => courseResourceFileType('sample.pdf', 'application/octet-stream', pdf.bytes.length),
    () => courseResourceFileType('sample.pdf', 'image/png', pdf.bytes.length),
    () => courseResourceFileType('sample.pdf', 'application/pdf', 50 * 1024 * 1024 + 1),
    () => verifyCourseResourceBytes('sample.pdf', 'application/pdf', png.bytes),
  ];
  for (const check of negativeCases) {
    let rejected = false;
    try { check(); } catch { rejected = true; }
    if (!rejected) throw new Error('Unsafe fixture was accepted by backend file policy');
  }
  if (mode === 'check-fixtures') {
    process.stdout.write(JSON.stringify({ mode, negativePolicyRejected: negativeCases.length,
      files: samples.map((sample) => ({ name: sample.name, size: sample.bytes.length, sha256: hash(sample.bytes), origin: sample.origin })) }) + '\n');
    return;
  }
  const runId = randomUUID();
  const prefix = `teacher-materials/resource-smoke/${runId}/`;
  const owned = new Set<string>();
  let unsafeCleanupKey = false;
  const results: Record<string, unknown>[] = [];
  try {
    await storage.assertPrivateCourseMaterialStorage(`resource-smoke/${runId}`);
    for (const sample of samples) {
      const key = `${prefix}${sample.name}`;
      if (!key.startsWith(prefix) || owned.has(key)) throw new Error('Fixture key safety check failed');
      owned.add(key);
      const uploadUrl = await storage.createUploadUrl(key, sample.mime);
      const upload = await fetch(uploadUrl, { method: 'PUT', headers: { 'Content-Type': sample.mime },
        body: Uint8Array.from(sample.bytes).buffer, signal: AbortSignal.timeout(60000) });
      await upload.body?.cancel();
      if (!upload.ok) throw new Error(`${sample.name} signed PUT failed: ${upload.status}`);
      const metadata = await storage.getObjectMetadata(key);
      if (metadata.size !== sample.bytes.length || metadata.contentType !== sample.mime) throw new Error(`${sample.name} HEAD mismatch`);
      await storage.assertObjectPrivate(key);
      const verified = await storage.getObjectBuffer(key);
      verifyCourseResourceBytes(sample.name, sample.mime, verified);
      if (hash(verified) !== hash(sample.bytes)) throw new Error(`${sample.name} backend GET hash mismatch`);
      const signedUrl = await storage.createPreviewUrl(key, sample.name, sample.mime);
      const signed = await fetch(signedUrl, { signal: AbortSignal.timeout(60000) });
      if (!signed.ok) throw new Error(`${sample.name} signed GET failed: ${signed.status}`);
      const downloaded = Buffer.from(await signed.arrayBuffer());
      if (hash(downloaded) !== hash(sample.bytes)) throw new Error(`${sample.name} signed GET hash mismatch`);
      const anonymousUrl = new URL(signedUrl); anonymousUrl.search = '';
      const anonymous = await fetch(anonymousUrl, { headers: { Range: 'bytes=0-0' }, signal: AbortSignal.timeout(10000) });
      await anonymous.body?.cancel();
      if (anonymous.status !== 403) throw new Error(`${sample.name} anonymous GET unexpectedly returned ${anonymous.status}`);
      results.push({ name: sample.name, size: sample.bytes.length, sha256: hash(sample.bytes), signedPut: upload.status,
        head: 'MATCH', byteVerification: 'PASS', signedGet: signed.status, anonymousGet: anonymous.status });
    }
  } finally {
    for (const key of owned) {
      if (!key.startsWith(prefix)) { unsafeCleanupKey = true; continue; }
      await storage.deleteObject(key);
    }
  }
  if (unsafeCleanupKey) throw new Error('Refused cleanup outside fixture prefix');
  const cleanup = [];
  for (const key of owned) {
    try { await storage.getObjectMetadata(key); cleanup.push('STILL_PRESENT'); }
    catch (error) { cleanup.push(error instanceof Error && error.name === 'NotFound' ? 'MISSING' : 'UNKNOWN'); }
  }
  process.stdout.write(JSON.stringify({ mode, runId, results, cleanup, negativePolicyRejected: negativeCases.length, databaseWrites: 0 }) + '\n');
  if (cleanup.some((state) => state !== 'MISSING')) throw new Error('Fixture cleanup not fully verified');
}

if (require.main === module) {
  main().catch((error: unknown) => {
    process.stderr.write(`${error instanceof Error ? error.message : 'Resource S3 smoke failed'}\n`);
    process.exitCode = 1;
  });
}
