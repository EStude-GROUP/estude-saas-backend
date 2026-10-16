// Validate design coverage and reproducibility, not runtime business parity.
const fs=require('node:fs'),path=require('node:path'),crypto=require('node:crypto'),assert=require('node:assert/strict');
const root=path.resolve(__dirname,'../..'),out=path.join(root,'docs/g00'),be=path.resolve(root,'../estude-backend'),fe=path.resolve(root,'../estude-frontend');
const read=n=>JSON.parse(fs.readFileSync(path.join(out,n))),hash=p=>crypto.createHash('sha256').update(fs.readFileSync(p)).digest('hex');
const inventory=JSON.parse(fs.readFileSync(path.join(root,'docs/legacy-inventory.json'))),scope=JSON.parse(fs.readFileSync(path.join(root,'docs/MIGRATION_SCOPE.json')));
const api=read('api-contract-matrix.json'),o=read('openapi.target.json'),data=read('data-model.json'),source=read('source-inventory.json'),snap=read('source-snapshot.json'),graph=read('call-graph.json'),fixture=read('fixtures.json'),accept=read('acceptance-catalog.json');
const checks=[];function check(name,fn){fn();checks.push({name,status:'PASS'});}
check('339 operations match source inventory, ledger and unique OpenAPI operationId',()=>{
 assert.equal(api.length,339);assert.deepEqual(new Set(api.map(x=>x.key)),new Set(inventory.endpoints.map(x=>x.method+' '+x.route)));
 assert.deepEqual(new Set(api.map(x=>x.key)),new Set(scope.legacyEndpoints.map(x=>x.key)));
 const ops=Object.values(o.paths).flatMap(p=>Object.values(p));assert.equal(ops.length,339);assert.equal(new Set(ops.map(x=>x.operationId)).size,339);
 for(const op of api){assert(op.phaseId);assert(op.response);assert(op.authentication);assert(op.source.file);}
});
check('92 models and every scalar field match Prisma metadata; all tables have one module owner',()=>{
 const d=require(path.join(be,'node_modules/@prisma/client')).Prisma.dmmf.datamodel;
 assert.equal(data.models.length,92);assert.deepEqual(new Set(data.models.map(m=>m.model)),new Set(inventory.models));assert.equal(new Set(data.models.map(m=>m.table)).size,92);
 for(const m of d.models){const target=data.models.find(x=>x.model===m.name);assert(target.module);assert(target.phaseId);assert.deepEqual(new Set(target.fields.map(f=>f.sourceField)),new Set(m.fields.filter(f=>f.kind!=='object').map(f=>f.name)));
  for(const field of target.fields){assert(field.sqlType);assert.equal(typeof field.nullable,'boolean');if(!field.primaryKey&&(field.sqlType==='uuid'||field.sourceField==='conceptIds'))assert(field.reference,'Unclassified reference '+m.name+'.'+field.sourceField);if(field.reference?.kind==='FK')assert(data.models.some(x=>x.model===field.reference.model));}
 }
 assert.equal(data.models.reduce((n,m)=>n+m.fields.length,0),1167);
 assert.equal(data.sourceIndexManifests.length,99);assert.equal(data.models.find(m=>m.model==='Lesson').fields.find(f=>f.sourceField==='topicId').reference.model,'ClassTopic');
});
check('DTO arrays, nullable/reference shapes and opaque/UUID parameters',()=>{
 function visit(v,location='root'){if(!v||typeof v!=='object')return;if(!location.endsWith('.properties')){if(v.items)assert.equal(v.type,'array','items on non-array schema '+location);if(v.$ref)assert.equal(Object.keys(v).length,1,'OpenAPI reference has ignored siblings');}for(const [k,x] of Object.entries(v))visit(x,location+'.'+k)}visit(o);
 for(const op of api)for(const p of op.parameters){if(p.name==='phase')assert.notEqual(p.schema.format,'uuid');if(p.in==='path'&&/^id$|Id$/.test(p.name))assert.equal(p.schema.format,'uuid');}
 assert.equal(o.components.schemas.SavePermissionGroupDto.properties.permissions.type,'array');
});
check('call graph links and source files exist, source owned and unchanged',()=>{
 const nodeKeys=new Set(graph.map(n=>n.key));for(const n of graph){assert(fs.existsSync(path.join(be,n.file)));for(const child of n.calls)assert(nodeKeys.has(child));}
 for(const op of api)assert(nodeKeys.has(op.callGraphRoot));
 for(const item of source.sourceManifest){assert(item.targetModules?.length);assert(item.phaseIds?.length);assert.equal(hash(path.join(be,item.file)),item.sha256);}
 for(const item of snap.manifest)assert.equal(hash(path.join(item.repo==='legacyBackend'?be:item.repo==='frontend'?fe:root,item.file)),item.sha256,'Source drift '+item.file);
});
check('104 pages and six non-HTTP workflows have a phase and source',()=>{
 assert.equal(scope.frontendPages.length,104);for(const p of scope.frontendPages){assert(p.phaseId);assert(fs.existsSync(path.join(fe,p.source)));}
 assert.equal(scope.backgroundJobs.length,6);for(const job of scope.backgroundJobs){assert(job.phaseId);assert(fs.existsSync(path.join(be,job.source)));assert(accept.nonHttpSuiteAssignments.some(x=>x.workflow===job.key));}
 assert.equal(source.realtime.filter(x=>x.direction==='client-to-server').length,3);assert(source.hooks.length>=23);assert(source.domainFiles.length>=31);
});
check('70 scenario blueprints, two independent tenants, and suite assignment without false execution claims',()=>{
 assert.equal(accept.scenarios.length,70);assert.equal(new Set(accept.scenarios.map(s=>s.id)).size,70);assert.equal(accept.operationSuiteAssignments.length,339);
 for(const s of accept.scenarios){assert(s.given&&s.action&&s.assertions.length);assert.equal(s.status,'SPECIFIED_NOT_EXECUTED');assert.deepEqual(s.executionEvidence,[]);}
 for(const op of accept.operationSuiteAssignments){assert(op.scenarioIds.length);for(const id of op.scenarioIds)assert(accept.scenarios.some(s=>s.id===id&&s.phaseId===op.phaseId));}
 assert.equal(fixture.tenants.length,2);assert.notEqual(fixture.tenants[0].schema,fixture.tenants[1].schema);assert.equal(fixture.grades.zero,0);assert.equal(fixture.grades.ungraded,null);
 for(const key of ['tenant-isolation','locked-term-all-writers','enrollment-history','attempt-save-submit-race','zero-null','outbox-replay','parent-link-lifecycle','faulty-question','makeup-family','ai-cancel'])assert(accept.scenarios.some(s=>s.key===key));
});
check('feature gates and schema design normalization retained',()=>{
 assert.equal(api.filter(x=>x.featureState==='DISABLED').length,1);assert.equal(api.filter(x=>x.featureState==='PAUSED_WITH_READINESS_GATES').length,15);assert.equal(api.filter(x=>x.featureState==='FEATURE_FLAG_STUDY_COACH_INSIGHTS_ENABLED').length,3);
 assert(data.normalizations.PermissionConfiguration);assert(data.additionalTables.includes('class_enrollment_intervals'));
 assert(data.indexes.some(x=>x.model==='StudyAnalysis'&&x.unique&&x.where==='attempt_id IS NOT NULL'));
 assert.equal(o.components.schemas.ApiError.properties.code.enum.includes('DEPENDENCY_UNAVAILABLE'),true);
 const secretNames=new Set(['passwordHash','refreshTokenHash','codeHash','accessCodeHash']);for(const schema of Object.values(o.components.schemas))for(const name of Object.keys(schema.properties??{}))assert(!secretNames.has(name),'Sensitive field in API schema '+name);
});
check('baseline commands passed and evidence log hashes/summary are intact',()=>{
 const result=read('evidence/baseline-results.json');assert.equal(result.status,'PASS');assert.equal(result.results.length,10);assert.equal(result.sourceSnapshotSHA256,hash(path.join(out,'source-snapshot.json')),'Baseline source snapshot changed: rerun appropriate checks and record new evidence');assert.equal(result.schemaTargetSHA256,hash(path.join(out,'schema.target.sql')),'DDL changed: rerun isolated SQL validation and record new evidence');
 for(const entry of result.results){assert.equal(entry.exitCode,0);assert.equal(hash(path.join(root,entry.log)),entry.sha256);}
 assert.match(fs.readFileSync(path.join(out,'evidence/backend-unit.txt'),'utf8'),/Tests:\s+1127 passed/);
 assert.match(fs.readFileSync(path.join(out,'evidence/frontend-unit.txt'),'utf8'),/# pass 250/);
 assert.match(fs.readFileSync(path.join(out,'evidence/schema-validation.txt'),'utf8'),/G00 target DDL and SQL assertions PASS/);
});
check('normative documents exist',()=>{for(const n of ['API_CONTRACT.md','DATA_MODEL.md','MODULE_BOUNDARIES.md','NON_HTTP.md','ACCEPTANCE.md','BASELINE.md','README.md'])assert(fs.statSync(path.join(out,n)).size>100);});
check('accepted planning items have existing evidence files',()=>{
 for(const rows of [scope.phases,scope.planningWorkItems,scope.newSaaSItems])for(const row of rows.filter(x=>x.status==='ACCEPTED')){
  assert(row.evidence.length);for(const file of row.evidence)assert(fs.existsSync(path.join(root,file)),'Missing acceptance evidence '+file);
 }
});
async function main(){const parser=require('./tooling/node_modules/@apidevtools/swagger-parser');await parser.validate(path.join(out,'openapi.target.json'),{resolve:{external:false}});checks.push({name:'OpenAPI 3.0.3 validation and all local references resolved (swagger-parser 10.1.1)',status:'PASS'});
 const result={date:'2026-10-15',status:'PASS',scope:'G00 design artifacts; not target business acceptance',checks,counts:{operations:api.length,models:data.models.length,fields:data.models.reduce((n,m)=>n+m.fields.length,0),pages:scope.frontendPages.length,workflows:scope.backgroundJobs.length,scenarios:accept.scenarios.length}};
 fs.writeFileSync(path.join(out,'evidence/spec-validation.json'),JSON.stringify(result,null,2)+'\n');console.log(JSON.stringify(result,null,2));
}main().catch(e=>{console.error(e);process.exitCode=1});
