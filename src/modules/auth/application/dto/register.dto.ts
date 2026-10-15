import { Transform } from 'class-transformer';
import { IsNotEmpty, IsString, Matches, MaxLength, MinLength } from 'class-validator';
import { ApiProperty } from '@nestjs/swagger';
import {
  ACCOUNT_NAME_MESSAGE,
  ACCOUNT_NAME_REGEX,
  STRONG_PASSWORD_MESSAGE,
  STRONG_PASSWORD_REGEX,
} from '../../../../common/constants/security.constants';
import { Match } from '../../../../common/validators/match.validator';

export class RegisterDto {
  @ApiProperty({ minLength: 2, maxLength: 150 })
  @Transform(({ value }: { value: unknown }) => (typeof value === 'string' ? value.trim() : value))
  @IsString()
  @IsNotEmpty()
  @MinLength(2)
  @MaxLength(150)
  fullName!: string;

  @ApiProperty()
  @Transform(({ value }: { value: unknown }) =>
    typeof value === 'string' ? value.trim().toLowerCase() : value,
  )
  @IsString()
  @Matches(ACCOUNT_NAME_REGEX, { message: ACCOUNT_NAME_MESSAGE })
  accountName!: string;

  @ApiProperty({ minLength: 8, maxLength: 128 })
  @IsString()
  @Matches(STRONG_PASSWORD_REGEX, { message: STRONG_PASSWORD_MESSAGE })
  password!: string;

  @ApiProperty()
  @IsString()
  @Match('password', { message: 'Mật khẩu xác nhận không trùng khớp' })
  confirmPassword!: string;
}
