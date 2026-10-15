import 'reflect-metadata';
import { plainToInstance } from 'class-transformer';
import { validate } from 'class-validator';
import { AttendanceVersionDto, ReopenAttendanceDto, SaveAttendanceMarksDto } from './attendance.dto';

describe('Attendance stale-client HTTP DTO boundary', () => {
  const version = { expectedUpdatedAt: '2026-10-03T09:00:00.123Z', expectedReopenedCount: 0 };
  it.each([AttendanceVersionDto, SaveAttendanceMarksDto, ReopenAttendanceDto])('%s requires a loaded client version', async (Dto) => {
    const payload = { records: [], reason: 'Correction' };
    const errors = await validate(plainToInstance(Dto, payload));
    expect(errors.map((row) => row.property)).toEqual(expect.arrayContaining(['expectedUpdatedAt', 'expectedReopenedCount']));
    expect(await validate(plainToInstance(Dto, { ...payload, ...version }))).toEqual([]);
  });
  it.each([
    { ...version, expectedUpdatedAt: 'invalid' },
    { ...version, expectedReopenedCount: -1 },
    { ...version, expectedReopenedCount: 0.5 },
    { ...version, expectedReopenedCount: '0' },
  ])('rejects malformed version metadata %j', async (payload) => {
    expect(await validate(plainToInstance(AttendanceVersionDto, payload))).not.toHaveLength(0);
  });
});
