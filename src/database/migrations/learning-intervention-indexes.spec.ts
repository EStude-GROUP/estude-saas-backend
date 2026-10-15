import { PrismaClient } from '@prisma/client';
import { LEARNING_INTERVENTION_INDEXES, prepareLearningInterventionIndexes } from './learning-intervention-indexes';

describe('learning intervention index preparation', () => {
  it('is read-only by default and reports every missing index', async () => {
    const run = jest.fn<Promise<unknown>, [unknown]>().mockResolvedValue({ cursor: { firstBatch: [] } });
    const prisma = { $runCommandRaw: run } as unknown as PrismaClient;
    const result = await prepareLearningInterventionIndexes(prisma);
    expect(result).toHaveLength(LEARNING_INTERVENTION_INDEXES.length);
    expect(result.every((item) => item.status === 'MISSING')).toBe(true);
    expect(run).toHaveBeenCalledTimes(LEARNING_INTERVENTION_INDEXES.length);
    expect(run.mock.calls.map(([command]) => command)).toEqual(
      LEARNING_INTERVENTION_INDEXES.map(({ collection }) => ({ listIndexes: collection })),
    );
  });
});
