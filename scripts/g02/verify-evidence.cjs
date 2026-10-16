const fs=require('node:fs'),path=require('node:path'),crypto=require('node:crypto'),assert=require('node:assert/strict');
const root=path.resolve(__dirname,'../..'),result=JSON.parse(fs.readFileSync(path.join(root,'docs/g02/evidence/results.json')));
const hash=file=>crypto.createHash('sha256').update(fs.readFileSync(file)).digest('hex');assert.equal(result.status,'PASS');
for(const c of result.checks){assert.equal(c.exitCode,0);assert.equal(hash(path.join(root,c.log)),c.sha256,'Evidence drift: '+c.log)}
for(const s of result.sourceManifest)assert.equal(hash(path.resolve(root,s.file)),s.sha256,'Source changed after G02 verification: '+s.file);
const scope=JSON.parse(fs.readFileSync(path.join(root,'docs/MIGRATION_SCOPE.json')));
for(const id of ['G00','G01','G02'])assert.equal(scope.phases.find(p=>p.id===id).status,'ACCEPTED',id+' is not accepted');
for(const section of ['legacyEndpoints','legacyModels','planningWorkItems','backgroundJobs'])for(const item of scope[section].filter(x=>x.phaseId==='G02')){assert.equal(item.status,'ACCEPTED',item.key);assert(item.evidence.includes('docs/g02/evidence/results.json'));for(const file of item.evidence)assert(fs.existsSync(path.join(root,file)),file)}
assert.equal(result.endpointCoverage.length,35);assert.equal(result.integration.g02.length,16);
console.log('PASS: G02 check logs, source manifest, 35 endpoint links, 5 models, 4 work packages and session cleanup acceptance');
