import { Transform } from 'class-transformer';
import { IsIn, IsMongoId, IsOptional, ValidateIf } from 'class-validator';
import { insightScopes } from '../validation/learning-insight.schema';

export class LearningInsightQueryDto {
  @IsIn(insightScopes)
  scope: 'DOCUMENT' | 'STUDENT' = 'STUDENT';

  @ValidateIf(
    (dto: LearningInsightQueryDto) => dto.scope === 'DOCUMENT' || dto.documentId !== undefined,
  )
  @IsMongoId()
  documentId?: string;

  @Transform(({ value }: { value: unknown }) => (value === 'en' ? 'en' : 'vi'))
  @IsIn(['vi', 'en'])
  @IsOptional()
  language: 'vi' | 'en' = 'vi';
}
