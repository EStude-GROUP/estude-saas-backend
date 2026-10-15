import { Module } from '@nestjs/common';
import { JwtModule } from '@nestjs/jwt';
import { PassportModule } from '@nestjs/passport';
import { GmailOtpMailer } from './infrastructure/services/gmail-otp-mailer';
import { AccountRecoveryService } from './application/services/account-recovery.service';
import { AuthService } from './application/services/auth.service';
import { SessionCleanupService } from './application/services/session-cleanup.service';
import { AuthRepository } from './domain/repositories/auth.repository';
import { PasswordHasher } from './domain/services/password-hasher';
import { TokenService } from './domain/services/token.service';
import { PrismaAuthRepository } from './infrastructure/repositories/prisma-auth.repository';
import { Argon2PasswordHasher } from './infrastructure/services/argon2-password-hasher';
import { JwtTokenService } from './infrastructure/services/jwt-token.service';
import { JwtAccessStrategy } from './infrastructure/strategies/jwt-access.strategy';
import { AuthController } from './presentation/auth.controller';
import { AcademicDataModule } from '../academic-data/academic-data.module';

@Module({
  imports: [PassportModule, JwtModule.register({}), AcademicDataModule],
  controllers: [AuthController],
  providers: [
    AuthService,
    AccountRecoveryService,
    GmailOtpMailer,
    SessionCleanupService,
    JwtAccessStrategy,
    { provide: AuthRepository, useClass: PrismaAuthRepository },
    { provide: PasswordHasher, useClass: Argon2PasswordHasher },
    { provide: TokenService, useClass: JwtTokenService },
  ],
  exports: [AuthService, PasswordHasher],
})
export class AuthModule {}
