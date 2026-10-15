import { ServiceUnavailableException } from '@nestjs/common';
import { S3StorageService } from './s3-storage.service';

describe('Submission storage fail-closed privacy', () => {
  afterEach(() => jest.restoreAllMocks());
  it.each([403, 404])('accepts only denied anonymous access (%s)', async (status) => {
    const storage = new S3StorageService();
    jest
      .spyOn(storage, 'createDownloadUrl')
      .mockResolvedValue('https://storage.invalid/file?signature=secret');
    const request = jest.spyOn(global, 'fetch').mockResolvedValue(new Response(null, { status }));
    await storage.assertObjectPrivate('file');
    const requested = request.mock.calls[0][0];
    if (!(requested instanceof URL)) throw new Error('Expected an unsigned URL');
    expect(requested.href).toBe('https://storage.invalid/file');
  });
  it.each([200, 302, 500])('rejects public or unverifiable storage (%s)', async (status) => {
    const storage = new S3StorageService();
    jest
      .spyOn(storage, 'createDownloadUrl')
      .mockResolvedValue('https://storage.invalid/file?signature=secret');
    jest.spyOn(global, 'fetch').mockResolvedValue(new Response(null, { status }));
    await expect(storage.assertObjectPrivate('file')).rejects.toBeInstanceOf(
      ServiceUnavailableException,
    );
  });
  it('network failure also denies issuing access', async () => {
    const storage = new S3StorageService();
    jest.spyOn(storage, 'createDownloadUrl').mockRejectedValue(new Error('network'));
    await expect(storage.assertObjectPrivate('file')).rejects.toBeInstanceOf(
      ServiceUnavailableException,
    );
  });
  it('removes only the generated probe when anonymous access is discovered', async () => {
    const storage = new S3StorageService();
    const put = jest.spyOn(storage, 'putObject').mockResolvedValue();
    const remove = jest.spyOn(storage, 'deleteObject').mockResolvedValue();
    jest.spyOn(storage, 'assertObjectPrivate').mockRejectedValue(new ServiceUnavailableException());
    await expect(
      storage.assertPrivateSubmissionStorage('assignment', 'student'),
    ).rejects.toBeInstanceOf(ServiceUnavailableException);
    const key = put.mock.calls[0][0];
    expect(key).toMatch(/^assignment-uploads\/assignment\/student\/\.privacy-check-/);
    expect(remove).toHaveBeenCalledWith(key);
    expect(remove).toHaveBeenCalledTimes(1);
  });
  it('probes teacher-materials privately and removes only its own probe', async () => {
    const storage = new S3StorageService();
    const put = jest.spyOn(storage, 'putObject').mockResolvedValue();
    const remove = jest.spyOn(storage, 'deleteObject').mockResolvedValue();
    jest.spyOn(storage, 'assertObjectPrivate').mockRejectedValue(new ServiceUnavailableException());
    await expect(storage.assertPrivateCourseMaterialStorage('teacher')).rejects.toBeInstanceOf(ServiceUnavailableException);
    const key = put.mock.calls[0][0];
    expect(key).toMatch(/^teacher-materials\/teacher\/\.privacy-check-/);
    expect(remove).toHaveBeenCalledTimes(1);
    expect(remove).toHaveBeenCalledWith(key);
  });
});
