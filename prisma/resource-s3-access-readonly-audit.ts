import { createHash } from 'node:crypto';
import {
  GetBucketAclCommand,
  GetBucketOwnershipControlsCommand,
  GetBucketPolicyCommand,
  GetBucketPolicyStatusCommand,
  GetObjectAclCommand,
  GetPublicAccessBlockCommand,
  ListObjectsV2Command,
  S3Client,
} from '@aws-sdk/client-s3';
import { GetCallerIdentityCommand, STSClient } from '@aws-sdk/client-sts';

const bucket = process.env.S3_BUCKET_NAME?.trim();
const region = process.env.AWS_REGION?.trim();
const accessKeyId = process.env.AWS_ACCESS_KEY_ID?.trim();
const secretAccessKey = process.env.AWS_SECRET_ACCESS_KEY?.trim();
if (!bucket || !region || !accessKeyId || !secretAccessKey)
  throw new Error('S3 audit configuration is incomplete');

const credentials = { accessKeyId, secretAccessKey };
const s3 = new S3Client({ region, credentials });
const sts = new STSClient({ region, credentials });
const everyone = (grants: { Grantee?: { URI?: string }; Permission?: string }[] | undefined) =>
  grants?.filter((grant) => grant.Grantee?.URI?.includes('/AllUsers') || grant.Grantee?.URI?.includes('/AuthenticatedUsers'))
    .map((grant) => ({ audience: grant.Grantee?.URI?.split('/').at(-1), permission: grant.Permission })) ?? [];
const errorName = (error: unknown) => error instanceof Error ? error.name : 'UnknownError';
const read = async <T>(operation: () => Promise<T>) => {
  try { return { value: await operation(), error: null }; }
  catch (error) { return { value: null, error: errorName(error) }; }
};

async function main() {
  const [identity, policyResult, blockResult, aclResult, ownerResult, statusResult] = await Promise.all([
    read(() => sts.send(new GetCallerIdentityCommand({}))),
    read(() => s3.send(new GetBucketPolicyCommand({ Bucket: bucket }))),
    read(() => s3.send(new GetPublicAccessBlockCommand({ Bucket: bucket }))),
    read(() => s3.send(new GetBucketAclCommand({ Bucket: bucket }))),
    read(() => s3.send(new GetBucketOwnershipControlsCommand({ Bucket: bucket }))),
    read(() => s3.send(new GetBucketPolicyStatusCommand({ Bucket: bucket }))),
  ]);
  const policy = policyResult.value?.Policy ? JSON.parse(policyResult.value.Policy) as {
    Statement?: Record<string, unknown>[];
  } : null;
  const statements = (policy?.Statement ?? []).map((statement, index) => ({
    index,
    sid: statement.Sid ?? null,
    effect: statement.Effect ?? null,
    principal: statement.Principal ?? null,
    action: statement.Action ?? null,
    resource: statement.Resource ?? null,
    notResource: statement.NotResource ?? null,
    condition: statement.Condition ?? null,
  }));
  const prefixes = ['teacher-materials/', 'class-materials/'];
  const topLevel = await s3.send(new ListObjectsV2Command({ Bucket: bucket, Delimiter: '/' }));
  const objectAcl: Record<string, { checked: number; publicRead: number; publicOther: number; errors: Record<string, number> }> = {};
  for (const prefix of prefixes) {
    const stats = { checked: 0, publicRead: 0, publicOther: 0, errors: {} as Record<string, number> };
    let continuationToken: string | undefined;
    do {
      const page = await s3.send(new ListObjectsV2Command({ Bucket: bucket, Prefix: prefix, ContinuationToken: continuationToken }));
      for (const object of page.Contents ?? []) {
        if (!object.Key) continue;
        const result = await read(() => s3.send(new GetObjectAclCommand({ Bucket: bucket, Key: object.Key })));
        if (!result.value) { stats.errors[result.error ?? 'UnknownError'] = (stats.errors[result.error ?? 'UnknownError'] ?? 0) + 1; continue; }
        stats.checked++;
        const grants = everyone(result.value.Grants);
        if (grants.some((grant) => grant.permission === 'READ' || grant.permission === 'FULL_CONTROL')) stats.publicRead++;
        if (grants.some((grant) => grant.permission !== 'READ')) stats.publicOther++;
      }
      continuationToken = page.IsTruncated ? page.NextContinuationToken : undefined;
      if (page.IsTruncated && !continuationToken) throw new Error('S3 listing truncated without continuation token');
    } while (continuationToken);
    objectAcl[prefix] = stats;
  }
  process.stdout.write(JSON.stringify({
    mode: 'READ_ONLY', runAt: new Date().toISOString(), bucket, region,
    caller: identity.value ? { account: identity.value.Account, arn: identity.value.Arn } : { error: identity.error },
    policy: { error: policyResult.error, sha256: policyResult.value?.Policy ? createHash('sha256').update(policyResult.value.Policy).digest('hex') : null, statements },
    publicAccessBlock: blockResult.value?.PublicAccessBlockConfiguration ?? { error: blockResult.error },
    bucketAcl: aclResult.value ? { publicGrants: everyone(aclResult.value.Grants) } : { error: aclResult.error },
    ownershipControls: ownerResult.value?.OwnershipControls?.Rules ?? { error: ownerResult.error },
    policyStatus: statusResult.value?.PolicyStatus ?? { error: statusResult.error },
    topLevelPrefixes: (topLevel.CommonPrefixes ?? []).map((row) => row.Prefix),
    objectAcl,
  }, null, 2) + '\n');
}

main().catch((error: unknown) => {
  process.stderr.write(`${error instanceof Error ? error.name + ': ' + error.message : 'S3 access audit failed'}\n`);
  process.exitCode = 1;
});
