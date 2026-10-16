// Allowlisted source/config only. Real .env files and credentials are excluded.
const fs = require('node:fs'), path = require('node:path'), crypto = require('node:crypto'), assert = require('node:assert/strict');
const root = path.resolve(__dirname, '../..'), dir = path.join(root, 'docs/saas-console/evidence');
const read = name => fs.readFileSync(path.join(dir, name), 'utf8');
const hash = file => crypto.createHash('sha256').update(fs.readFileSync(path.resolve(root, file))).digest('hex');
const log = read('acceptance.txt');
assert.equal(read('acceptance.exit').trim(), '0');
assert(!log.includes('\0') && !log.includes('--- FAIL:') && !/^FAIL$/m.test(log));
assert(log.includes('PASS: Chrome standalone SaaS admin login/reload'));
assert(log.includes('PASS: SaaS console host/cookie/CSRF'));
assert(log.includes('Compiled successfully'));
const cases = [...log.matchAll(/^    --- PASS: (\S+) /gm)].map(m => m[1]);
assert.equal(cases.length, 57); assert.equal(cases.filter(n => n.startsWith('TestSaaSConsole/')).length, 7);
assert.match(read('frontend-unit.txt'), /# pass 257\n# fail 0/);
assert.match(read('admin-unit.txt'), /# pass 7\n# fail 0/);
assert(!/\b(error|warning)\b/i.test(read('frontend-lint.txt')));
assert(!/\berror TS\d+/i.test(read('admin-typecheck.txt')));
assert(read('school-build.txt').includes('Compiled successfully'));
assert(!/^.*\/platform\s/m.test(read('school-build.txt')));
assert(read('container-smoke.txt').includes('PASS: standalone admin container'));
assert(read('docker-build.txt').includes('naming to docker.io/library/estude-saas-admin:local'));
const school = path.resolve(root, '../estude-frontend');
for (const old of ['app/platform','components/platform','lib/platform-api.ts']) assert(!fs.existsSync(path.join(school, old)), 'Embedded SaaS admin remains: ' + old);
assert(!fs.readFileSync(path.join(school,'app/layout.tsx'),'utf8').includes('RootProviders'));
const walk = folder => fs.readdirSync(folder,{withFileTypes:true}).flatMap(e => e.isDirectory()?walk(path.join(folder,e.name)):[path.join(folder,e.name)]);
const admin = path.resolve(root, '../estude-saas-admin');
const adminSource = ['app','components','lib','tests','scripts','.github'].flatMap(folder=>walk(path.join(admin,folder)));
for (const file of adminSource) assert(!/from\s+["'][^"']*estude-frontend/.test(fs.readFileSync(file,'utf8')), 'Cross-app source import: '+file);
const config = ['package.json','package-lock.json','next.config.mjs','tsconfig.json','tailwind.config.ts','postcss.config.mjs','eslint.config.mjs','Dockerfile','.dockerignore','.gitignore','.env.example','README.md'].map(n=>path.join(admin,n));
const backend = ['internal/modules/control/console.go','internal/modules/control/service.go','internal/modules/identity/permissions.go','internal/transport/httpapi/console.go','internal/transport/httpapi/platform.go','cmd/provisioner/main.go','migrations/control/004_saas_console.sql','compose.yml','.github/workflows/ci.yml','deploy/nginx/default.conf','scripts/setup-console-local.py','scripts/test-console.sh','scripts/console/browser.cjs','scripts/console/record-evidence.cjs','tests/integration/console_test.go','docs/saas-console/README.md','docs/MIGRATION_SCOPE.json','docs/MIGRATION_PLAN.md','scripts/plan-migration.cjs','README.md','../README.md'];
const schoolFiles = ['app/layout.tsx','middleware.ts','scripts/dev-saas-proxy.mjs','package.json','.env.example','README.md'].map(n=>'../estude-frontend/'+n);
const evidence = ['acceptance.txt','acceptance.exit','go-checks.txt','frontend-unit.txt','frontend-lint.txt','admin-unit.txt','admin-typecheck.txt','school-build.txt','docker-build.txt','container-smoke.txt','desktop.png','mobile.png'].map(n=>'docs/saas-console/evidence/'+n);
const files = [...new Set([...backend,...schoolFiles,...adminSource.map(f=>path.relative(root,f)),...config.map(f=>path.relative(root,f)),...evidence])].sort();
const result = {
 date:'2026-10-15',status:'PASS',scope:'Independent estude-saas-admin source/build/runtime; early G12.3 functional and browser acceptance, not whole G12 or production rollout',
 applications:{school:{source:'../estude-frontend',port:8091,pageRoutes:104},saasAdmin:{source:'../estude-saas-admin',port:3005,pageRoutes:3,controlAPI:'same-origin /api/platform/v1 -> Go 8092'}},
 counts:{integrationSubtests:cases.length,consoleSubtests:7,goUnitTests:9,schoolFrontendUnitTests:257,adminUnitTests:7},integrationCases:cases,
 checks:['Independent admin npm dependencies/lockfile/Next config and standalone Dockerfile','Admin lint/typecheck and HTTP proxy/tenant link tests','Next admin production build and real Chrome against isolated Go/PostgreSQL/Redis fixtures','No school FE process or test proxy needed by the admin browser fixture','School frontend build and 257 unit tests after removing embedded admin','Standalone admin container smoke: root/login redirects, UI 200, Go auth 401, tenant Host/API 404','Local operator login/me/logout verified through admin container; Go 8090/8092 remained ready'],
 sourceManifest:files.map(file=>({file,sha256:hash(file)})),
 limitations:['Full G12 learning dashboards and parent reports deferred','LMS job replay remains operator CLI; admin UI tracks provisioning requests','No payment gateway or production TLS/load/restore acceptance','Start the separate admin with npm run dev; school frontend is only needed when opening school portals']
};
fs.writeFileSync(path.join(dir,'results.json'),JSON.stringify(result,null,2)+'\n');
console.log(JSON.stringify({status:result.status,...result.counts,files:result.sourceManifest.length}));
