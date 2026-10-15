import { Logger } from '@nestjs/common';
import { NestFactory } from '@nestjs/core';
import { AppModule } from './app.module';
import { StudyCoachWorkerService } from './modules/study-coach/application/services/study-coach-worker.service';

async function bootstrap(): Promise<void> {
  const logger = new Logger('StudyCoachWorkerBootstrap');
  const app = await NestFactory.createApplicationContext(AppModule);
  const worker = app.get(StudyCoachWorkerService);
  let stopping = false;

  const stop = (signal: NodeJS.Signals) => {
    if (stopping) return;
    stopping = true;
    logger.log(`Received ${signal}; no new Study Coach jobs will be claimed`);
    worker.requestStop();
  };
  process.once('SIGTERM', () => stop('SIGTERM'));
  process.once('SIGINT', () => stop('SIGINT'));

  try {
    await worker.run();
  } finally {
    await app.close();
  }
}

void bootstrap().catch((cause: unknown) => {
  const logger = new Logger('StudyCoachWorkerBootstrap');
  logger.error(cause instanceof Error ? cause.message : 'Study Coach worker failed to start');
  process.exitCode = 1;
});
