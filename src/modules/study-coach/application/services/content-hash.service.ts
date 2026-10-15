import { Injectable } from '@nestjs/common';
import { createHash } from 'node:crypto';

@Injectable()
export class ContentHashService {
  calculate(normalizedText: string): string {
    return createHash('sha256').update(normalizedText, 'utf8').digest('hex');
  }
}
