import {
  CallHandler,
  ExecutionContext,
  Injectable,
  NestInterceptor,
  StreamableFile,
} from '@nestjs/common';
import { Observable, map } from 'rxjs';
import { ApplicationResponse, SuccessResponse } from '../interfaces/api-response.interface';

@Injectable()
export class ResponseInterceptor<T> implements NestInterceptor<
  ApplicationResponse<T> | StreamableFile,
  SuccessResponse<T> | StreamableFile
> {
  intercept(
    _context: ExecutionContext,
    next: CallHandler<ApplicationResponse<T> | StreamableFile>,
  ): Observable<SuccessResponse<T> | StreamableFile> {
    return next.handle().pipe(
      map((response) =>
        response instanceof StreamableFile
          ? response
          : {
              success: true as const,
              message: response.message,
              data: response.data,
              timestamp: new Date().toISOString(),
            },
      ),
    );
  }
}
