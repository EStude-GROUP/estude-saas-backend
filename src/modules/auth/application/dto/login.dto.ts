import { Transform } from 'class-transformer';
import { IsString, Matches, MaxLength, MinLength } from 'class-validator';
import { ApiProperty } from '@nestjs/swagger';
import {
  ACCOUNT_NAME_MESSAGE,
  ACCOUNT_NAME_REGEX,
} from '../../../../common/constants/security.constants';

export class LoginDto {
  @ApiProperty()
  @Transform(({ value }: { value: unknown }) =>
    typeof value === 'string' ? value.trim().toLowerCase() : value,
  )
  @IsString()
  @Matches(ACCOUNT_NAME_REGEX, { message: ACCOUNT_NAME_MESSAGE })
  accountName!: string;

  @ApiProperty()
  @IsString()
  @MinLength(1)
  @MaxLength(128)
  password!: string;
}
