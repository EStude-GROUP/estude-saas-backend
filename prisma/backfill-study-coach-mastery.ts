import { NestFactory } from '@nestjs/core';
import { AppModule } from '../src/app.module';
import { ConceptMasteryService } from '../src/modules/study-coach/application/services/concept-mastery.service';

async function main(): Promise<void> {
  const application = await NestFactory.createApplicationContext(AppModule, { logger: false });
  try {
    const service = application.get(ConceptMasteryService);
    const report = await service.backfill(process.argv.includes('--apply'));
    console.log(JSON.stringify(report, null, 2));
  } finally {
    await application.close();
  }
}

main().catch((error: unknown) => {
  console.error(error instanceof Error ? error.message : 'Study Coach mastery backfill failed');
  process.exitCode = 1;
});
