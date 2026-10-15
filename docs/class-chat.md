# Class chat

Chat uses the Socket.IO namespace `/class-chat` on the backend HTTP port. `CORS_ORIGINS` must include the frontend origins; `NEXT_PUBLIC_API_URL` on the web client must point to this backend. No Prisma schema change is required for these fixes.

## Access and connection

Namespace middleware verifies the access JWT, active user, refresh session and permissions before accepting a connection. The web client marks chat ready only after `class:join` succeeds and history is synchronized. Teachers may participate through an active homeroom or subject assignment; students need an active enrollment. Inactive/deleted classes are excluded. MongoDB records with a missing `deletedAt` field are treated as not deleted.

Join requires `class_chat.read`; sending requires both `class_chat.read` and `class_chat.send`. Membership is checked for reads, uploads and sends. Recipient sessions, read permission and membership are checked before delivery. Connections close when their token expires. The web client reconnects with fresh credentials on expiration or session rotation and disconnects on logout.

## Socket contract

- `class:join`: `{ classId }`, acknowledgement `{ ok: true, classId }`.
- `class:leave`: `{ classId }`, acknowledgement `{ ok: true }`.
- `class:message`: `{ classId, clientMessageId?, content?, attachments? }`, acknowledgement `{ ok: true, message }`. The saved message is also emitted as `class:message` to authorized room members.
- Failed requests acknowledge `{ ok: false, code, message }`; codes include `AUTH_REQUIRED`, `FORBIDDEN`, `INVALID_REQUEST`, `RATE_LIMITED` and `INTERNAL_ERROR`. Connection rejection uses `connect_error.data.code`. Unsolicited access/expiration errors use `chat:error`, with `classId` when applicable.

New web clients generate a random 24-character lowercase hex `clientMessageId`, used as the message's existing MongoDB `_id`. Retrying must retain the ID, content and uploaded attachment metadata. The service returns the existing message when those values and the sender/class match, including concurrent duplicate inserts. Reusing an ID for different content is rejected. Legacy clients may omit the ID, but then retries are not idempotent.

The client merges acknowledgements, history and live events by message ID. While a send result is uncertain, it preserves the draft and uploaded keys and offers retry with the same ID. It does not buffer timed-out packets across reconnection. Each socket permits 60 join/send requests per minute.

## History and attachments

`GET /api/v1/classes/:classId/chat/messages` returns messages in chronological order. Default `limit` is 40, maximum 100. Use `before` plus `beforeId` for older messages, or `after` plus `afterId` for catch-up, with an ISO timestamp and message ID. These directions are mutually exclusive. The timestamp/ID pair prevents skipping messages with equal timestamps. The web client joins first, then merges history and live events; reconnect catch-up requests every page before enabling send.

Messages allow 2,000 characters and five attachments of up to 10 MiB each. Uploads use the existing S3 signed URL endpoints. Sending checks key ownership, duplicate keys, object size and S3 Content-Type metadata; metadata is not file-content scanning. Active image formats PNG/JPEG/GIF/WebP/AVIF may be previewed; other files, including SVG, download. Deleted messages' attachments cannot obtain new URLs. Previously issued signed URLs retain their normal expiry.

## Verification

- Backend: `npm test` (includes a real local Socket.IO server with mocked database/storage dependencies), `npm run build`.
- Frontend: `npm run test:chat`, `npx tsc --noEmit --incremental false`.

Tests cover asynchronous authentication, teacher/student delivery, expired/revoked sessions, removed memberships, permission changes, malformed input, retries and duplicate inserts, attachment validation, pagination, reconnection, stale responses and session rotation. Frontend component tests isolate HTTP/Socket.IO dependencies; they do not exercise browser networking or a real S3 bucket.

Deployment still requires the configured MongoDB and S3 services, S3 CORS for browser PUT requests, and proxy support for Socket.IO. This implementation delivers through a single backend process; multiple replicas require a shared Socket.IO adapter and cross-process recipient authorization before deployment.
