import { ExecutionContext, StreamableFile } from '@nestjs/common';
import { lastValueFrom, of } from 'rxjs';
import { ResponseInterceptor } from './response.interceptor';

describe('ResponseInterceptor', () => {
  const interceptor = new ResponseInterceptor();
  const context = {} as ExecutionContext;

  it('does not wrap downloadable files in the JSON response envelope', async () => {
    const file = new StreamableFile(Buffer.from('xlsx-content'));

    const result = await lastValueFrom(interceptor.intercept(context, { handle: () => of(file) }));

    expect(result).toBe(file);
  });

  it('continues wrapping application responses', async () => {
    const result = await lastValueFrom(
      interceptor.intercept(context, {
        handle: () => of({ message: 'Thành công', data: { id: '1' } }),
      }),
    );

    expect(result).toMatchObject({
      success: true,
      message: 'Thành công',
      data: { id: '1' },
    });
  });
});
