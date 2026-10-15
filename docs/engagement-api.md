# Attendance, notification and protected-exam contracts

All endpoints are under `/api/v1`, require a bearer access token, and are protected by the dynamic permission guard.

## Attendance

- `GET /attendance/classes/:classId?subjectId=<id>&date=<ISO date>` — teacher roster plus current state.
- `POST /attendance/classes/:classId` — `{ subjectId, date, records: [{ studentId, status: "PRESENT" | "ABSENT" }] }`.
- `GET /attendance/me` — the signed-in student's history.
- `GET /attendance/children/:studentId` — parent history; the server verifies the parent-child link.

Teachers are authorized against the active class/subject assignment. A student must have an active class enrollment before an attendance write is accepted.

## Notifications

- `POST /notifications/class` — teacher-only class audience (`STUDENTS` or `PARENTS`).
- `POST /notifications/system` — admin broadcast, optionally scoped with `targetRole`.
- `GET /notifications/me` — in-app inbox.
- `PATCH /notifications/:id/read` — recipient-owned read state.
- `GET /parent/overview` — linked children, attendance, upcoming exams and notification timeline.

Recipient rows are materialized at send time so read state and authorization do not depend on client filtering.

Exam notifications returned by `GET /notifications/me` include `examId` and a server-provided `actionUrl` such as `/student/exams/:id`. Other notification kinds return these optional fields as `null`. Clients should only navigate to trusted internal routes.

Permission-policy mutations automatically compare each active account's effective permissions before and after the successful write. Only accounts with a real feature-access change receive a system notification; no Admin composer action is required. Notification delivery is best-effort and cannot roll back an already committed permission change.

Teacher exam events are also automatic. Publishing an exam, changing a published exam (including its schedule or class), moving it to another class, or cancelling it creates class-scoped notifications for active students and their linked parents. Saving an unpublished draft does not notify anyone. The same internal class-notification service is reusable by a future timetable mutation API; the current timetable UI has no persisted schedule model or write endpoint.

## Protected exams

`POST` and `PATCH /exams` accept:

```json
{
  "requiresAccessCode": true,
  "accessCode": "123456"
}
```

The server persists only an Argon2id hash. Exam responses expose `requiresAccessCode` but never the hash or plaintext. `POST /exams/:examId/attempts` accepts `{ "accessCode": "123456" }` and refuses to create an attempt until verification succeeds.

## Question images

- `POST /question-bank/:id/image` — multipart `file`, PNG, maximum 5 MB.
- `GET /question-bank/:id/image` — short-lived teacher preview URL.
- `DELETE /question-bank/:id/image` — removes the representation.

Student attempt payloads contain a short-lived S3 image URL and omit the source text when image mode is enabled.

## Infrastructure still required for push

The in-app notification model and APIs are complete. Device push requires a provider adapter and token lifecycle that are intentionally not simulated in the client:

1. Register/revoke device tokens per user and installation.
2. Dispatch after notification recipient creation (queue/outbox recommended).
3. Store provider delivery status and retry transient failures.
4. Configure APNs/FCM or Expo push credentials per environment.
