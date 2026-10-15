import { GetBucketPolicyCommand, GetPublicAccessBlockCommand, S3Client } from '@aws-sdk/client-s3';
import { randomBytes } from 'node:crypto';
import { S3StorageService } from '../src/modules/academic-data/infrastructure/s3-storage.service';

// Read-only infrastructure audit by default. --probe additionally creates and
// removes its own non-sensitive objects; never updates bucket policy or ACLs.
async function main() {
  const region = process.env.AWS_REGION;
  const accessKeyId = process.env.AWS_ACCESS_KEY_ID;
  const secretAccessKey = process.env.AWS_SECRET_ACCESS_KEY;
  const bucket = process.env.S3_BUCKET_NAME;
  if (!region || !accessKeyId || !secretAccessKey || !bucket)
    throw new Error('Missing S3 configuration');
  const client = new S3Client({ region, credentials: { accessKeyId, secretAccessKey } });
  const read = async (label: string, work: () => Promise<unknown>) => {
    try {
      console.log(JSON.stringify({ label, summary: await work() }));
    } catch (error) {
      console.log(
        JSON.stringify({ label, error: error instanceof Error ? error.name : 'Unknown' }),
      );
    }
  };
  try {
    await read('bucketPolicy', async () => {
      const result = await client.send(new GetBucketPolicyCommand({ Bucket: bucket }));
      const policy = JSON.parse(result.Policy ?? '{}') as {
        Statement?: Array<{
          Effect?: string;
          Principal?: string | { AWS?: string };
          Action?: string | string[];
          Resource?: string | string[];
        }>;
      };
      return (
        policy.Statement?.map((statement) => ({
          effect: statement.Effect,
          anonymousPrincipal:
            statement.Principal === '*' ||
            (typeof statement.Principal === 'object' && statement.Principal.AWS === '*'),
          actions: statement.Action,
          paths: [statement.Resource ?? '']
            .flat()
            .map((resource) => resource.split('/').slice(1).join('/')),
        })) ?? []
      );
    });
    await read(
      'publicAccessBlock',
      async () =>
        (await client.send(new GetPublicAccessBlockCommand({ Bucket: bucket })))
          .PublicAccessBlockConfiguration,
    );
    if (process.argv.includes('--probe')) {
      if (process.env.NODE_ENV === 'production') throw new Error('Probe is development-only');
      try {
        await new S3StorageService().assertPrivateSubmissionStorage(
          randomBytes(12).toString('hex'),
          randomBytes(12).toString('hex'),
        );
        console.log(JSON.stringify({ privateSubmissionStorage: true, state: 'ENABLED' }));
      } catch (error) {
        console.log(
          JSON.stringify({
            privateSubmissionStorage: false,
            state: 'BLOCKED',
            error: error instanceof Error ? error.name : 'Unknown',
          }),
        );
        process.exitCode = 2;
      }
    }
  } finally {
    client.destroy();
  }
}
main().catch((error: unknown) => {
  console.error(error instanceof Error ? error.name : 'Storage audit failed');
  process.exitCode = 1;
});
