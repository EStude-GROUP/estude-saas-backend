import { GetBucketPolicyCommand, PutBucketPolicyCommand, S3Client } from '@aws-sdk/client-s3';
import { GetCallerIdentityCommand, STSClient } from '@aws-sdk/client-sts';
import { readFile, writeFile } from 'node:fs/promises';
import { isAbsolute, relative, resolve } from 'node:path';

type Policy = {
  Version: string;
  Statement: Array<Record<string, unknown>>;
  [key: string]: unknown;
};

const sid = 'DenyExternalAssignmentObjectReads20260929';

function parsePolicy(raw: string): Policy {
  const parsed = JSON.parse(raw) as Policy;
  if (parsed.Version !== '2012-10-17' || !Array.isArray(parsed.Statement))
    throw new Error('Unexpected bucket policy shape');
  return parsed;
}

async function main() {
  const args = process.argv.slice(2);
  const value = (name: string) => {
    const index = args.indexOf(name);
    return index < 0 ? undefined : args[index + 1];
  };
  const apply = args.includes('--apply');
  const rollback = args.includes('--rollback');
  const bucket = process.env.S3_BUCKET_NAME?.trim();
  const region = process.env.AWS_REGION?.trim();
  const accessKeyId = process.env.AWS_ACCESS_KEY_ID?.trim();
  const secretAccessKey = process.env.AWS_SECRET_ACCESS_KEY?.trim();
  if (!bucket || !region || !accessKeyId || !secretAccessKey)
    throw new Error('Missing S3 configuration');
  if (apply === rollback || value('--bucket') !== bucket || !value('--backup'))
    throw new Error('Choose --apply or --rollback with matching --bucket and --backup');
  const backup = resolve(value('--backup')!);
  const workspace = resolve(process.cwd(), '..');
  const relativeBackup = relative(workspace, backup);
  if (!relativeBackup || relativeBackup.startsWith('..') || isAbsolute(relativeBackup))
    throw new Error('Backup must be a specific file inside the workspace');
  const credentials = { accessKeyId, secretAccessKey };
  const s3 = new S3Client({ region, credentials });
  const sts = new STSClient({ region, credentials });
  try {
    const identity = await sts.send(new GetCallerIdentityCommand({}));
    if (!identity.Account || !identity.Arn) throw new Error('STS did not return identity');
    const currentRaw = (await s3.send(new GetBucketPolicyCommand({ Bucket: bucket }))).Policy;
    if (!currentRaw) throw new Error('Bucket policy is missing');
    const current = parsePolicy(currentRaw);
    const expectedStatement = {
      Sid: sid,
      Effect: 'Deny',
      Principal: '*',
      Action: 's3:GetObject',
      Resource: [
        `arn:aws:s3:::${bucket}/assignment-uploads/*`,
        `arn:aws:s3:::${bucket}/assignment-files/*`,
      ],
      Condition: { StringNotEquals: { 'aws:PrincipalAccount': identity.Account } },
    };
    if (rollback) {
      const savedRaw = await readFile(backup, 'utf8');
      const saved = parsePolicy(savedRaw);
      const statement = current.Statement.find((row) => row.Sid === sid);
      if (
        JSON.stringify(statement) !== JSON.stringify(expectedStatement) ||
        JSON.stringify(current.Statement.filter((row) => row.Sid !== sid)) !==
          JSON.stringify(saved.Statement) ||
        current.Version !== saved.Version
      )
        throw new Error('Policy changed outside this operation; refusing automatic rollback');
      await s3.send(new PutBucketPolicyCommand({ Bucket: bucket, Policy: savedRaw }));
      const restoredRaw = (await s3.send(new GetBucketPolicyCommand({ Bucket: bucket }))).Policy;
      if (!restoredRaw || JSON.stringify(parsePolicy(restoredRaw)) !== JSON.stringify(saved))
        throw new Error('Rollback verification failed');
      console.log(
        JSON.stringify({ state: 'RESTORED', preservedStatementCount: saved.Statement.length }),
      );
      return;
    }
    if (current.Statement.some((row) => row.Sid === sid)) {
      if (
        JSON.stringify(current.Statement.find((row) => row.Sid === sid)) !==
        JSON.stringify(expectedStatement)
      )
        throw new Error('Existing assignment policy rule differs; refusing to overwrite');
      console.log(
        JSON.stringify({ state: 'ALREADY_SECURED', statementCount: current.Statement.length }),
      );
      return;
    }
    if (process.env.NODE_ENV === 'production')
      throw new Error('Production policy changes require a separate release process');
    await writeFile(backup, currentRaw, { flag: 'wx' });
    const reread = (await s3.send(new GetBucketPolicyCommand({ Bucket: bucket }))).Policy;
    if (!reread || JSON.stringify(parsePolicy(reread)) !== JSON.stringify(current))
      throw new Error('Bucket policy changed while preparing; backup retained, no write performed');
    const updated: Policy = { ...current, Statement: [...current.Statement, expectedStatement] };
    await s3.send(new PutBucketPolicyCommand({ Bucket: bucket, Policy: JSON.stringify(updated) }));
    const verifiedRaw = (await s3.send(new GetBucketPolicyCommand({ Bucket: bucket }))).Policy;
    if (!verifiedRaw || JSON.stringify(parsePolicy(verifiedRaw)) !== JSON.stringify(updated))
      throw new Error('Bucket policy write verification failed; inspect backup and current policy');
    console.log(
      JSON.stringify({
        state: 'SECURED',
        existingStatementsPreserved: current.Statement.length,
        newRule: sid,
        scopedPrefixes: ['assignment-uploads/', 'assignment-files/'],
        backup,
      }),
    );
  } finally {
    s3.destroy();
    sts.destroy();
  }
}

main().catch((error: unknown) => {
  console.error(error instanceof Error ? error.message : 'Assignment storage policy update failed');
  process.exitCode = 1;
});
