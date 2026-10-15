import { createHash } from 'node:crypto';
import { mkdir, readFile, writeFile } from 'node:fs/promises';
import { isAbsolute, relative, resolve } from 'node:path';
import {
  GetBucketAclCommand,
  GetBucketOwnershipControlsCommand,
  GetBucketPolicyCommand,
  GetObjectAclCommand,
  GetPublicAccessBlockCommand,
  ListObjectsV2Command,
  PutBucketPolicyCommand,
  S3Client,
} from '@aws-sdk/client-s3';
import { GetCallerIdentityCommand, STSClient } from '@aws-sdk/client-sts';

type Policy = { Version: string; Statement: Record<string, unknown>[]; [key: string]: unknown };
type Backup = {
  runAt: string; bucket: string; region: string; caller: { account: string; arn: string };
  command: string; policyRaw: string; policySha256: string;
  proposedPolicyRaw: string; proposedPolicySha256: string;
  publicAccessBlock: unknown; bucketAcl: unknown; ownershipControls: unknown;
  objectAcl: { key: string; acl: unknown }[];
};

const sid = 'DenyExternalResourceObjectReads20261003';
const sha = (value: string) => createHash('sha256').update(value).digest('hex');
const parse = (raw: string): Policy => {
  const policy = JSON.parse(raw) as Policy;
  if (policy.Version !== '2012-10-17' || !Array.isArray(policy.Statement) ||
    policy.Statement.some((row) => !row || typeof row !== 'object'))
    throw new Error('Unexpected bucket policy shape');
  return policy;
};

async function main() {
  const mode = process.argv[2];
  if (!['plan', 'apply', 'rollback'].includes(mode)) throw new Error('Use plan, apply or rollback');
  const bucket = process.env.S3_BUCKET_NAME?.trim();
  const region = process.env.AWS_REGION?.trim();
  const accessKeyId = process.env.AWS_ACCESS_KEY_ID?.trim();
  const secretAccessKey = process.env.AWS_SECRET_ACCESS_KEY?.trim();
  if (!bucket || !region || !accessKeyId || !secretAccessKey) throw new Error('Missing S3 configuration');
  const workspace = resolve(process.cwd(), '..');
  const backupDir = resolve(workspace, 'backups');
  const backupPath = mode === 'plan' ? resolve(backupDir, `resource-s3-policy-${new Date().toISOString().replace(/[:.]/g, '-')}.json`) : resolve(process.argv[3] ?? '');
  const withinWorkspace = relative(workspace, backupPath);
  if (!withinWorkspace || withinWorkspace.startsWith('..') || isAbsolute(withinWorkspace) || !backupPath.endsWith('.json'))
    throw new Error('Backup must be a specific JSON file inside the workspace');

  const credentials = { accessKeyId, secretAccessKey };
  const s3 = new S3Client({ region, credentials });
  const sts = new STSClient({ region, credentials });
  try {
    const caller = await sts.send(new GetCallerIdentityCommand({}));
    if (!caller.Account || !caller.Arn) throw new Error('Caller identity unavailable');
    const raw = (await s3.send(new GetBucketPolicyCommand({ Bucket: bucket }))).Policy;
    if (!raw) throw new Error('Bucket policy missing');
    const current = parse(raw);
    const expected = {
      Sid: sid,
      Effect: 'Deny',
      Principal: '*',
      Action: 's3:GetObject',
      Resource: [`arn:aws:s3:::${bucket}/teacher-materials/*`, `arn:aws:s3:::${bucket}/class-materials/*`],
      Condition: { StringNotEquals: { 'aws:PrincipalAccount': caller.Account } },
    };

    if (mode === 'plan') {
      if (current.Statement.some((row) => row.Sid === sid)) throw new Error('Resource statement already exists; refuse duplicate plan');
      if (!current.Statement.some((row) => row.Effect === 'Allow' && row.Principal === '*' && row.Action === 's3:GetObject' && row.Resource === `arn:aws:s3:::${bucket}/*`))
        throw new Error('Expected wildcard public Allow not found; source must be re-audited');
      const [pab, bucketAcl, ownership] = await Promise.all([
        s3.send(new GetPublicAccessBlockCommand({ Bucket: bucket })),
        s3.send(new GetBucketAclCommand({ Bucket: bucket })),
        s3.send(new GetBucketOwnershipControlsCommand({ Bucket: bucket })),
      ]);
      if (ownership.OwnershipControls?.Rules?.[0]?.ObjectOwnership !== 'BucketOwnerEnforced')
        throw new Error('ACL evaluation changed; stop for re-audit');
      const objectAcl: Backup['objectAcl'] = [];
      for (const prefix of ['teacher-materials/', 'class-materials/']) {
        let token: string | undefined;
        do {
          const page = await s3.send(new ListObjectsV2Command({ Bucket: bucket, Prefix: prefix, ContinuationToken: token }));
          for (const row of page.Contents ?? []) {
            if (!row.Key) continue;
            objectAcl.push({ key: row.Key, acl: await s3.send(new GetObjectAclCommand({ Bucket: bucket, Key: row.Key })) });
          }
          token = page.IsTruncated ? page.NextContinuationToken : undefined;
          if (page.IsTruncated && !token) throw new Error('Truncated object listing without token');
        } while (token);
      }
      const proposed = JSON.stringify({ ...current, Statement: [...current.Statement, expected] });
      parse(proposed);
      const backup: Backup = {
        runAt: new Date().toISOString(), bucket, region,
        caller: { account: caller.Account, arn: caller.Arn },
        command: 'node --env-file=.env node_modules/ts-node/dist/bin.js --project tsconfig.seed.json prisma/resource-s3-policy-change.ts plan',
        policyRaw: raw, policySha256: sha(raw), proposedPolicyRaw: proposed, proposedPolicySha256: sha(proposed),
        publicAccessBlock: pab.PublicAccessBlockConfiguration,
        bucketAcl: { Owner: bucketAcl.Owner, Grants: bucketAcl.Grants }, ownershipControls: ownership.OwnershipControls,
        objectAcl,
      };
      await mkdir(backupDir, { recursive: true });
      await writeFile(backupPath, JSON.stringify(backup, null, 2), { flag: 'wx' });
      process.stdout.write(JSON.stringify({ state: 'PLAN_BACKED_UP', backupPath, bucket, region, caller: backup.caller,
        beforeSha256: backup.policySha256, afterSha256: backup.proposedPolicySha256,
        unchangedStatements: current.Statement.map((row) => row.Sid), addedStatement: expected,
        objectAclBackups: objectAcl.length, pabUnchanged: true, aclUnchanged: true }) + '\n');
      return;
    }

    const backup = JSON.parse(await readFile(backupPath, 'utf8')) as Backup;
    if (backup.bucket !== bucket || backup.region !== region || backup.caller.account !== caller.Account ||
      sha(backup.policyRaw) !== backup.policySha256 || sha(backup.proposedPolicyRaw) !== backup.proposedPolicySha256)
      throw new Error('Backup identity or hash validation failed');
    const before = parse(backup.policyRaw);
    const after = parse(backup.proposedPolicyRaw);
    if (JSON.stringify(after.Statement) !== JSON.stringify([...before.Statement, expected]) ||
      JSON.stringify({ ...after, Statement: [] }) !== JSON.stringify({ ...before, Statement: [] }))
      throw new Error('Proposed policy is not exactly the scoped single-statement addition');
    const expectedCurrent = mode === 'apply' ? backup.policyRaw : backup.proposedPolicyRaw;
    if (sha(raw) !== sha(expectedCurrent)) throw new Error('Live policy changed since backup; refusing policy write');
    const [pab, bucketAcl, ownership] = await Promise.all([
      s3.send(new GetPublicAccessBlockCommand({ Bucket: bucket })),
      s3.send(new GetBucketAclCommand({ Bucket: bucket })),
      s3.send(new GetBucketOwnershipControlsCommand({ Bucket: bucket })),
    ]);
    if (JSON.stringify(pab.PublicAccessBlockConfiguration) !== JSON.stringify(backup.publicAccessBlock) ||
      JSON.stringify({ Owner: bucketAcl.Owner, Grants: bucketAcl.Grants }) !== JSON.stringify(backup.bucketAcl) ||
      JSON.stringify(ownership.OwnershipControls) !== JSON.stringify(backup.ownershipControls))
      throw new Error('S3 access controls changed since backup; refusing policy write');
    const target = mode === 'apply' ? backup.proposedPolicyRaw : backup.policyRaw;
    await s3.send(new PutBucketPolicyCommand({ Bucket: bucket, Policy: target }));
    const verified = (await s3.send(new GetBucketPolicyCommand({ Bucket: bucket }))).Policy;
    if (!verified || JSON.stringify(parse(verified)) !== JSON.stringify(parse(target)))
      throw new Error('Policy write verification failed; inspect live policy before any retry');
    process.stdout.write(JSON.stringify({ state: mode === 'apply' ? 'APPLIED' : 'ROLLED_BACK', bucket,
      backupPath, liveSha256: sha(verified), changedStatement: sid, unchangedStatementCount: before.Statement.length }) + '\n');
  } finally {
    s3.destroy(); sts.destroy();
  }
}

main().catch((error: unknown) => {
  process.stderr.write(`${error instanceof Error ? error.message : 'Policy operation failed'}\n`);
  process.exitCode = 1;
});
