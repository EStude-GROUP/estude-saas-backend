import { Transform } from 'class-transformer';
import { IsEmail, IsOptional, IsString, Matches, MaxLength } from 'class-validator';

function nullableTrimmedText(value: unknown): unknown {
  if (typeof value !== 'string') return value;
  const trimmed = value.trim();
  return trimmed || null;
}

export class UpdateProfileDto {
  @Transform(({ value }: { value: unknown }) => {
    const normalized = nullableTrimmedText(value);
    return typeof normalized === 'string' ? normalized.toLowerCase() : normalized;
  })
  @IsOptional()
  @IsEmail({}, { message: 'Email không hợp lệ' })
  @MaxLength(254)
  email?: string | null;

  @Transform(({ value }: { value: unknown }) => nullableTrimmedText(value))
  @IsOptional()
  @IsString()
  @MaxLength(20)
  @Matches(/^\+?[0-9 .()-]{8,20}$/, {
    message: 'Số điện thoại không hợp lệ',
  })
  phoneNumber?: string | null;
}
