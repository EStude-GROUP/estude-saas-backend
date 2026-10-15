import {
  ArgumentsHost,
  Catch,
  ExceptionFilter,
  HttpException,
  HttpStatus,
  Logger,
} from '@nestjs/common';
import { Request, Response } from 'express';

interface ExceptionBody {
  message?: string | string[];
  error?: string;
}

@Catch()
export class HttpExceptionFilter implements ExceptionFilter {
  private readonly logger = new Logger(HttpExceptionFilter.name);

  catch(exception: unknown, host: ArgumentsHost): void {
    const context = host.switchToHttp();
    const response = context.getResponse<Response>();
    const request = context.getRequest<Request>();
    const statusCode: number =
      exception instanceof HttpException ? exception.getStatus() : HttpStatus.INTERNAL_SERVER_ERROR;
    const body = this.extractBody(exception);
    const messages = Array.isArray(body.message) ? body.message : undefined;
    const message = messages
      ? 'Dữ liệu không hợp lệ'
      : (body.message ??
        (statusCode === Number(HttpStatus.INTERNAL_SERVER_ERROR)
          ? 'Đã xảy ra lỗi hệ thống'
          : 'Yêu cầu không hợp lệ'));

    if (statusCode >= 500) {
      const stack = exception instanceof Error ? exception.stack : undefined;
      this.logger.error(`${request.method} ${request.originalUrl}`, stack);
    }

    response.status(statusCode).json({
      success: false,
      statusCode,
      message,
      errors: messages ?? [],
      path: request.originalUrl,
      timestamp: new Date().toISOString(),
    });
  }

  private extractBody(exception: unknown): ExceptionBody {
    if (!(exception instanceof HttpException)) {
      return {};
    }
    const response = exception.getResponse();
    return typeof response === 'string' ? { message: response } : response;
  }
}
