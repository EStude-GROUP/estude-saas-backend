import { Module } from '@nestjs/common';
import { JwtModule } from '@nestjs/jwt';
import { AcademicDataModule } from '../academic-data/academic-data.module';
import { PrismaModule } from '../../database/prisma.module';
import { ClassChatService } from './application/services/class-chat.service';
import { ClassChatController } from './presentation/class-chat.controller';
import { ClassChatGateway } from './presentation/class-chat.gateway';

@Module({
  imports: [PrismaModule, JwtModule.register({}), AcademicDataModule],
  controllers: [ClassChatController],
  providers: [ClassChatService, ClassChatGateway],
})
export class ClassChatModule {}
