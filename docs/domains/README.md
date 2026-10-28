# Cloudflare + Vercel school domains

New and explicitly updated schools use `admin-<slug>.<base>`,
`teacher-<slug>.<base>`, `student-<slug>.<base>`, and `parent-<slug>.<base>`.
The prefix is a single DNS label, so `*.estude.io.vn` covers these names.
Existing dot-separated mappings remain usable until explicitly updated.

## 1. Fix Cloudflare orange-cloud API routing

Both Next.js proxies now send the API destination as HTTP Host and TLS SNI.
They sign the original portal Host using HMAC-SHA256. Go verifies that signature
before CORS, CSRF, operator authentication, and tenant lookup. Arbitrary
`X-Forwarded-Host` and `X-Tenant-Slug` headers do not select a tenant.
WebSocket chat uses the same authenticated routing.

Generate a random secret, for example with `openssl rand -hex 32`. Put the SAME
value in the backend `.env` and in the server-side environment of BOTH Vercel
projects (SaaS admin + school frontend):

```dotenv
PORTAL_PROXY_SECRET=<same-random-secret-at-least-32-bytes>
```

Never use a `NEXT_PUBLIC_` name for this secret. Deploy backend support before
redeploying the frontends. The backend accepts existing direct Host routing
during rollout; production Next.js proxies require the signing key and fail
closed if it is missing. Local direct-origin proxies may run without the key.

For local `.env` examples for all three projects, restart commands, portal URLs,
and signature troubleshooting, see the [frontend local setup](../../../estude-saas-frontend/README.md#cấu-hình-portal_proxy_secret-khi-chạy-local).

Vercel SaaS admin keeps:

```dotenv
CONTROL_API_URL=https://saas-api.estude.io.vn
PLATFORM_HOST=saas-admin.estude.io.vn
```

Vercel school frontend keeps:

```dotenv
GO_API_URL=https://saas-api.estude.io.vn
NEXT_PUBLIC_API_URL=/api/v1
```

Cloudflare `saas-api` remains an A record to the EC2 origin. It can be Proxied
after deploying the signed proxy on both frontends. Use SSL/TLS **Full (strict)**
with a valid origin certificate. Bypass caching and browser challenges on API
and payOS webhook paths as appropriate. Do not rewrite the API Host back to a
frontend hostname in Cloudflare rules.

## 2. Enable automatic provider calls

Backend `.env` (Compose passes provider credentials ONLY to provisioner):

```dotenv
DOMAIN_AUTO_ENABLED=true
DOMAIN_ZONE_NAME=estude.io.vn
CLOUDFLARE_API_TOKEN=<zone-scoped-DNS-edit-token>
CLOUDFLARE_ZONE_ID=<zone-id>
CLOUDFLARE_DNS_PROXIED=true
VERCEL_ACCESS_TOKEN=<token-with-access-to-school-project>
VERCEL_PROJECT_ID=<school-frontend-project-id>
VERCEL_TEAM_ID=<team-id-if-project-belongs-to-a-team>
# Optional: exact project CNAME from Vercel Settings > Domains.
# If empty, query /v6/domains/{hostname}/config for recommendedCNAME.
VERCEL_CNAME_TARGET=
```

Keep the registrar nameservers on Cloudflare. This implementation registers
each concrete hostname in Vercel and creates its proxied CNAME in Cloudflare;
it does not require a wildcard domain or moving nameservers to Vercel.
The selected Vercel project must have a successful production deployment of
the SCHOOL frontend including `/.well-known/estude-domain`.

Set the default base domain under SaaS admin > Tên miền to `estude.io.vn`.
With automation enabled, school bases must match `DOMAIN_ZONE_NAME` (`localhost`
is exempt for local development). A base such as `saas.estude.io.vn` adds an
extra level and is deliberately rejected by the default orange-cloud setup.

Cloudflare must have an active edge certificate for the zone and SSL/TLS Full
(strict). Keep `/.well-known/acme-challenge/*` accessible for origin certificate
issuance/renewal. Never cache `/.well-known/vercel/*` or the readiness endpoint
`/.well-known/estude-domain`. Avoid Cache Everything for authenticated pages and
API responses. Cloudflare's supported Verified Proxy headers must reach Vercel.

## 3. Migration and deployment

Migration `015_domain_automation.sql` creates the durable queue, triggers on
hostname inserts/deletes, a narrow operator-authorized retry function, and the
updated profile function. Existing DNS resources are not changed by migration.
Run this migration before restarting API/control/provisioner and deploying the
new admin/frontend. All running binaries must embed the same migrations.

Migration `016_domain_cleanup.sql` adds automatic cleanup. It recovers removed
addresses from profile history, including schools converted before the cleanup
feature was deployed. It only queues work; migration itself makes no provider
calls. Stop the old provisioner, run control migrations with the updated image,
then restart all backend services with that image and deploy the admin frontend.
The updated provisioner will start deleting eligible historical resources once
the replacement school's four current portals are READY.

Local, with existing configured services (back up PostgreSQL first):

```bash
docker compose --env-file .env --env-file .env.platform-local --profile app --profile control build
docker compose --env-file .env --env-file .env.platform-local --profile app --profile control run --rm --no-deps provisioner /app/estude migrate-control
docker compose --env-file .env --env-file .env.platform-local --profile app --profile control up -d
```

Production uses the deployment Compose file and the existing backup/migration
workflow; update backend environment and Vercel project environments before
redeploying their respective services. The API origin Nginx forwards the signed
`X-Estude-*` headers unchanged and keeps `proxy_set_header Host $host`.

## 4. Behavior and recovery

- A confirmed PayOS purchase queues hostname work when the school is created
  after the buyer completes school/admin details. Unpaid orders never create
  schools or call the domain providers. Renewals/upgrades keep current domains.
- Creating a school in SaaS admin queues the same work. Saving a changed school
  profile replaces mappings and queues the new hostnames in the same transaction.
- Existing multi-level schools can use **Chuyển địa chỉ sang một cấp và thiết
  lập DNS** in school details. The action previews all four new addresses and
  uses `DOMAIN_ZONE_NAME`, even if the school's base or the saved default still
  contains `saas.`. For example, `admin.school.saas.estude.io.vn` becomes
  `admin-school.estude.io.vn` when the zone is `estude.io.vn`. Deploy the updated
  control API before the admin frontend. Set the default base to `estude.io.vn`
  separately for new schools; converting a school does not change that default.
- **Đồng bộ lại DNS và Vercel** queues current mappings again without modifying
  the school. Operator authentication and an audit record are required.
- Jobs lease rows with `SKIP LOCKED`, do network calls outside school/payment
  transactions, retry with backoff up to 15 minutes between attempts, and use
  revisions to prevent stale workers from changing current queue state.
  Provisioning, cleanup and mapping changes share a hostname advisory lock;
  provider work holds it in its own transaction so rollback/crash releases it.
- The worker adds/reuses the project hostname, fetches the correct CNAME,
  creates/reconciles DNS, handles Vercel TXT ownership challenges inside the
  configured zone, and probes real HTTPS on the frontend readiness endpoint.
- READY means provider reconciliation and the HTTPS probe succeeded. A successful
  provider POST alone is insufficient. Buyers keep seeing a waiting state until
  the admin portal is ready; no premature login URL is returned.
- Provider errors are bounded codes; response bodies/tokens are never persisted.
  The admin sees status per portal and can retry after fixing token permissions,
  zone, project or certificate configuration.
- Existing unrelated DNS records are never overwritten. Matching CNAME records
  can be reused; conflicting unmanaged records produce `DNS_CONFLICT`. Only a
  record tagged with this tenant's management comment can be changed to a new
  target/proxy mode.
- After all four current portal mappings become READY, the provisioner deletes
  the old CNAME records from the configured Cloudflare zone and removes the
  exact old hostnames from the configured Vercel project. Deep legacy hostnames
  can be cleaned even though they are rejected for new Universal SSL setup.
  An active hostname in any school is excluded. Reusing an address queues fresh
  provisioning and cannot race with an in-flight delete.
- Cleanup accepts CNAMEs with this tenant's management comment. For historical
  records without comments, it additionally accepts an exact CNAME match to the
  configured project's recommended target. Other owners' comments, different
  targets, non-CNAME records or a Vercel project mismatch block deletion and are
  shown in **Dọn địa chỉ cũ**. Shared `_vercel` TXT challenges are retained.
- Removed work moves through REMOVED → CLEANING → CLEANED. Provider failures
  become CLEANUP_ERROR and retry with backoff; already-absent resources succeed,
  so a crash or partial deletion can be retried. Completed queue rows remain as
  receipts and disappear from the admin's pending cleanup list. **Đồng bộ lại DNS
  và Vercel** also retries failed cleanup after current portals become ready.
- Local `*.localhost` jobs do not call providers. Billing login URLs include the
  local frontend proxy port (`TENANT_PORTAL_PORT`, default 8091).

Automatic setup does not make an unprotected EC2 origin private. Restrict origin
ingress and alternate deployment URLs separately if all traffic must pass through
Cloudflare. Verify PayOS webhook delivery and login after changing WAF rules.

## Verification

```bash
go test ./internal/platform/domainprovision ./internal/platform/security ./internal/platform/tenancy ./internal/transport/httpapi
ESTUDE_TEST_RUN='Test(DomainAutomation|BillingPayOS|SaaSConsole)' bash scripts/test-g01.sh
```

Provider tests use fake transports; integration tests use an isolated PostgreSQL
database and restricted runtime roles. They do not mutate production DNS or
Vercel projects. For a real smoke test, create a dedicated test school from the
admin, wait for all portal statuses to become READY, open HTTPS, and verify login.

Official APIs: [Cloudflare DNS records](https://developers.cloudflare.com/api/resources/dns/subresources/records/methods/create/),
[Vercel project domains](https://vercel.com/docs/rest-api/projects/add-a-domain-to-a-project),
[Vercel recommended DNS configuration](https://vercel.com/docs/rest-api/domains/get-a-domain-s-configuration),
[Cloudflare record deletion](https://developers.cloudflare.com/api/resources/dns/subresources/records/methods/delete/),
[Vercel project domain removal](https://vercel.com/docs/domains/working-with-domains/remove-a-domain),
[Cloudflare and Vercel proxy requirements](https://vercel.com/docs/security/reverse-proxy).
