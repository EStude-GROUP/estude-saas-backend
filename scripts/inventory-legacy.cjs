/* Read-only development tool; requires the existing NestJS checkout's TypeScript dependency. */
const fs = require('node:fs');
const path = require('node:path');
const ts = require('../../estude-backend/node_modules/typescript');
const root = path.resolve(__dirname, '../../estude-backend');
const walk = dir => fs.readdirSync(dir, { withFileTypes: true }).flatMap(entry => entry.isDirectory() ? walk(path.join(dir, entry.name)) : [path.join(dir, entry.name)]);
const goFolder = path.resolve(__dirname, '../internal/transport/httpapi');
const go = fs.readdirSync(goFolder).filter(file=>file.endsWith('.go')&&!file.endsWith('_test.go')).map(file=>fs.readFileSync(path.join(goFolder,file),'utf8')).join('\n');
// Parameter names are transport-local (Gin must reuse /users/:id for children).
const normalizeRoute = route => route.replace(/:[A-Za-z][A-Za-z0-9_]*/g, ':param');
const routes = new Set([...go.matchAll(/(api|protected|r)\.(GET|POST|PUT|PATCH|DELETE)\("([^"]+)"/g)].map(([, group, method, route]) => normalizeRoute(`${method} ${group === 'r' ? route : '/api/v1'+route}`)));
function value(node) {
  if (!node) return '';
  if (ts.isStringLiteralLike(node)) return node.text;
  return node.getText().replace(/^`|`$/g, '').replace(/\$\{AuthPortal\.(STUDENT|ADMIN|TEACHER|PARENT)\}/g, (_, role) => role.toLowerCase());
}
function decorators(node) { return ts.canHaveDecorators(node) ? ts.getDecorators(node) ?? [] : []; }
const endpoints = [];
for (const filename of walk(path.join(root, 'src')).filter(file => file.endsWith('.controller.ts'))) {
  const ast = ts.createSourceFile(filename, fs.readFileSync(filename, 'utf8'), ts.ScriptTarget.Latest, true);
  for (const controller of ast.statements.filter(ts.isClassDeclaration)) {
    const declaration = decorators(controller).map(d => d.expression).find(d => ts.isCallExpression(d) && d.expression.getText() === 'Controller');
    if (!declaration) continue;
    const prefix = value(declaration.arguments[0]);
    for (const member of controller.members.filter(ts.isMethodDeclaration)) {
      for (const decorator of decorators(member)) {
        const call = decorator.expression;
        if (!ts.isCallExpression(call) || !['Get', 'Post', 'Put', 'Patch', 'Delete'].includes(call.expression.getText())) continue;
        const method = call.expression.getText().toUpperCase();
        const route = '/api/v1/' + [prefix, value(call.arguments[0])].filter(Boolean).join('/');
        const present = routes.has(normalizeRoute(`${method} ${route}`));
        endpoints.push({ controller: controller.name.text, handler: member.name.getText(), method, route, source: path.relative(root, filename), status: present ? 'FOUNDATION_SUBSET_REQUIRES_PARITY' : 'NOT_PORTED' });
      }
    }
  }
}
const schema = fs.readFileSync(path.join(root, 'prisma/schema.prisma'), 'utf8');
const models = [...schema.matchAll(/^model (\w+) \{/gm)].map(([, name]) => name);
const inventory = { source: 'NestJS source snapshot; no database access', models, endpoints };
fs.writeFileSync(path.resolve(__dirname, '../docs/legacy-inventory.json'), JSON.stringify(inventory, null, 2) + '\n');
const counts = new Map();
for (const endpoint of endpoints) { const c = counts.get(endpoint.controller) ?? { total: 0, foundation: 0 }; c.total++; c.foundation += endpoint.status.startsWith('FOUNDATION') ? 1 : 0; counts.set(endpoint.controller, c); }
const lines = [
  '# Legacy API inventory', '',
  `Generated from source: **${models.length} Prisma models, ${endpoints.length} HTTP endpoints**.`, '',
  'A matching Go route is a foundation subset, not a completed business migration. DTOs, side effects, errors and browser workflows still need contract acceptance. WebSocket events are additional to this HTTP inventory.', '',
  '| Controller | HTTP endpoints | Route exists in Go foundation |', '|---|---:|---:|',
  ...[...counts].map(([name, count]) => `| ${name} | ${count.total} | ${count.foundation} |`), '',
  'Full method/path/status/source data and all model names: [legacy-inventory.json](legacy-inventory.json).', '',
];
fs.writeFileSync(path.resolve(__dirname, '../docs/LEGACY_INVENTORY.md'), lines.join('\n'));
console.log(JSON.stringify({ models: models.length, endpoints: endpoints.length, matchingFoundationRoutes: endpoints.filter(e => e.status.startsWith('FOUNDATION')).length }));
