import { PrismaUsersRepository } from './prisma-users.repository';
import { PrismaService } from '../../../../database/prisma.service';

describe('Legacy parent links require explicit verification', () => {
  it('requires ACTIVE when listing children', async () => {
    const db = { user: { findMany: jest.fn().mockResolvedValue([]) } };
    const repo = new PrismaUsersRepository(db as unknown as PrismaService);
    await repo.findChildrenByParentId('parent');
    const query = (db.user.findMany.mock.calls as unknown[][])[0][0] as { where: { studentParentLinks: { some: { status: string; OR?: unknown } } } };
    expect(query.where.studentParentLinks.some.status).toBe('ACTIVE');
    expect(query.where.studentParentLinks.some.OR).toBeUndefined();
  });
  it('allows an administrator to approve a missing-status link with an approval audit', async () => {
    const db = {
      parentStudentLink: { findUnique: jest.fn().mockResolvedValue({ id: 'link', status: null, note: null }), update: jest.fn().mockResolvedValue({}) },
      parentStudentLinkAudit: { create: jest.fn().mockResolvedValue({}) }, $transaction: jest.fn(),
    };
    db.$transaction.mockImplementation((work: (tx: typeof db) => Promise<unknown>) => work(db));
    const repo = new PrismaUsersRepository(db as unknown as PrismaService);
    expect(await repo.updateParentStudentLinkStatus('parent', 'student', 'ACTIVE', 'admin')).toBe(true);
    const update = (db.parentStudentLink.update.mock.calls as unknown[][])[0][0] as { data: { status: string; approvedById: string } };
    expect(update.data).toMatchObject({ status: 'ACTIVE', approvedById: 'admin' });
    const audit = (db.parentStudentLinkAudit.create.mock.calls as unknown[][])[0][0] as { data: { action: string } };
    expect(audit.data.action).toBe('APPROVED');
  });
});
