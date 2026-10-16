const fs=require('node:fs'),path=require('node:path'),crypto=require('node:crypto'),assert=require('node:assert/strict');
const root=path.resolve(__dirname,'../..'),result=JSON.parse(fs.readFileSync(path.join(root,'docs/g08/evidence/results.json'))),hash=file=>crypto.createHash('sha256').update(fs.readFileSync(file)).digest('hex');
assert.equal(result.phase,'G08');assert.equal(result.status,'PASS');
for(const c of result.checks){assert.equal(c.exitCode,0);assert.equal(Number(fs.readFileSync(path.join(root,c.log.replace(/\.txt$/,'.exit')),'utf8').trim()),0);assert.equal(hash(path.join(root,c.log)),c.sha256,'Evidence drift: '+c.log)}
for(const s of result.sourceManifest)assert.equal(hash(path.resolve(root,s.file)),s.sha256,'Source changed after G08 verification: '+s.file);
const scope=JSON.parse(fs.readFileSync(path.join(root,'docs/MIGRATION_SCOPE.json')));for(const id of ['G00','G01','G02','G03','G04','G05','G06','G07','G08'])assert.equal(scope.phases.find(p=>p.id===id).status,'ACCEPTED',id);
for(const [section,n]of Object.entries({legacyEndpoints:17,legacyModels:5,frontendPages:1,planningWorkItems:4,backgroundJobs:0})){const items=scope[section].filter(x=>x.phaseId==='G08');assert.equal(items.length,n);for(const item of items){assert.equal(item.status,'ACCEPTED',item.key);assert(item.evidence.includes('docs/g08/evidence/results.json'));for(const file of item.evidence)assert(fs.existsSync(path.join(root,file)),file)}}
assert.equal(result.endpointCoverage.length,17);assert.equal(result.integration.g08.length,25);assert.equal(result.counts.integrationSubtests,152);assert.equal(result.gateCoverage.length,7);
assert.equal(scope.phases.find(p=>p.id==='G09').status,'PLANNED');assert.equal(scope.legacyEndpoints.filter(e=>e.status==='ACCEPTED').length,211);
console.log('PASS: G08 source/log hashes; 17 APIs, 5 models, 1 page, 4 work packages, SC-039–045; 211 total accepted legacy endpoints');
