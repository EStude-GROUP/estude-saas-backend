import { ApiProperty } from '@nestjs/swagger';
import { Transform } from 'class-transformer';
import { IsEmail, IsString, Matches, MaxLength } from 'class-validator';
import {
  ACCOUNT_NAME_REGEX,
  STRONG_PASSWORD_REGEX,
  STRONG_PASSWORD_MESSAGE,
} from '../../../../common/constants/security.constants';
import { Match } from '../../../../common/validators/match.validator';

export class RequestPasswordResetDto {
  @ApiProperty()
  @Transform(({ value }: { value: unknown }) =>
    typeof value === 'string' ? value.trim().toLowerCase() : value,
  )
  @IsString()
  @Matches(ACCOUNT_NAME_REGEX)
  accountName!: string;
}

export class RequestFirstLoginOtpDto {
  @ApiProperty()
  @Transform(({ value }: { value: unknown }) =>
    typeof value === 'string' ? value.trim().toLowerCase() : value,
  )
  @IsEmail({}, { message: 'Email không hợp lệ' })
  @MaxLength(254)
  email!: string;
}

export class ConfirmPasswordResetDto {
  @ApiProperty()
  @IsString()
  @Matches(/^[a-f0-9]{24}$/)
  challengeId!: string;

  @ApiProperty()
  @IsString()
  @Matches(/^\d{6}$/, { message: 'Mã xác thực phải gồm 6 chữ số' })
  code!: string;

  @ApiProperty()
  @IsString()
  @Matches(STRONG_PASSWORD_REGEX, { message: STRONG_PASSWORD_MESSAGE })
  newPassword!: string;

  @ApiProperty()
  @IsString()
  @Match('newPassword', { message: 'Mật khẩu nhập lại không khớp' })
  confirmNewPassword!: string;
}

export class CompleteFirstLoginDto extends ConfirmPasswordResetDto {
  @ApiProperty()
  @Transform(({ value }: { value: unknown }) =>
    typeof value === 'string' ? value.trim().toLowerCase() : value,
  )
  @IsEmail({}, { message: 'Email không hợp lệ' })
  @MaxLength(254)
  email!: string;
}
