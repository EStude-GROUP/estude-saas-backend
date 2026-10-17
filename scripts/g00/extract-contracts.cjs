const fs=require('node:fs'),path=require('node:path'),crypto=require('node:crypto'),Module=require('node:module');
const root=path.resolve(__dirname,'../..'),be=path.resolve(root,'../estude-backend'),fe=path.resolve(root,'../estude-frontend'),out=path.join(root,'docs/g00');
const ts=require(path.join(be,'node_modules/typescript'));
const read=p=>fs.readFileSync(p,'utf8'),hash=p=>crypto.createHash('sha256').update(fs.readFileSync(p)).digest('hex');
const walk=d=>fs.readdirSync(d,{withFileTypes:true}).flatMap(e=>e.isDirectory()?walk(path.join(d,e.name)):[path.join(d,e.name)]);
const rel=p=>path.relative(be,p),write=(n,v)=>fs.writeFileSync(path.join(out,n),JSON.stringify(v,null,2)+'\n');
const config=ts.readConfigFile(path.join(be,'tsconfig.json'),ts.sys.readFile),parsed=ts.parseJsonConfigFileContent(config.config,ts.sys,be);
const program=ts.createProgram(parsed.fileNames,{...parsed.options,noEmit:true,incremental:false}),checker=program.getTypeChecker();
const scope=JSON.parse(read(path.join(root,'docs/MIGRATION_SCOPE.json'))),inventory=JSON.parse(read(path.join(root,'docs/legacy-inventory.json')));
const sources=program.getSourceFiles().filter(s=>s.fileName.startsWith(path.join(be,'src')+path.sep)&&!s.fileName.endsWith('.spec.ts'));
function decorators(n){return (ts.canHaveDecorators(n)?ts.getDecorators(n):[])?.map(d=>d.expression).filter(ts.isCallExpression)??[]}
function dec(n,name){return decorators(n).find(d=>d.expression.getText()===name)}
function literal(n){if(!n)return undefined;if(ts.isStringLiteralLike(n)||ts.isNumericLiteral(n))return ts.isNumericLiteral(n)?Number(n.text):n.text;if(n.kind===ts.SyntaxKind.TrueKeyword)return true;if(n.kind===ts.SyntaxKind.FalseKeyword)return false;if(n.kind===ts.SyntaxKind.NullKeyword)return null;if(ts.isArrayLiteralExpression(n))return n.elements.map(literal);if(ts.isPropertyAccessExpression(n)||ts.isElementAccessExpression(n)){const v=checker.getConstantValue(n);if(v!==undefined)return v}return n.getText()}
const catalogFile=path.join(be,'src/modules/permissions/permission-catalog.ts'),loaded=new Module(catalogFile);loaded.filename=catalogFile;loaded.paths=Module._nodeModulePaths(path.dirname(catalogFile));loaded.require=()=>({UserRole:{ADMIN:'ADMIN',TEACHER:'TEACHER',STUDENT:'STUDENT',PARENT:'PARENT'}});loaded._compile(ts.transpileModule(read(catalogFile),{compilerOptions:{module:ts.ModuleKind.CommonJS,target:ts.ScriptTarget.ES2022}}).outputText,catalogFile);
const permissions=loaded.exports.ENDPOINT_PERMISSIONS;
const schemas={},typeRefs=new Map(),usedNames=new Map();
const safeName=s=>s.replace(/[^a-zA-Z0-9_]/g,'_').slice(0,95);
function schema(type,hint='Value',depth=0){
 if(!type)return {'x-open-json':true};
 if(type.flags&(ts.TypeFlags.Any|ts.TypeFlags.Unknown))return {'x-open-json':true};
 if(type.flags&ts.TypeFlags.Null)return {type:'object',nullable:true,enum:[null]};
 if(type.flags&(ts.TypeFlags.Void|ts.TypeFlags.Never|ts.TypeFlags.Undefined))return {type:'object',additionalProperties:false};
 if(type.isStringLiteral())return {type:'string',enum:[type.value]};if(type.isNumberLiteral())return {type:'number',enum:[type.value]};
 if(type.flags&ts.TypeFlags.BooleanLiteral)return {type:'boolean',enum:[type.intrinsicName==='true']};
 if(type.isUnion()){
  const nullable=type.types.some(t=>t.flags&ts.TypeFlags.Null),types=type.types.filter(t=>!(t.flags&(ts.TypeFlags.Null|ts.TypeFlags.Undefined)));
  if(types.length===1){const s=schema(types[0],hint,depth+1);return nullable?{...s,nullable:true}:s}
  if(types.every(t=>t.isStringLiteral()))return {type:'string',enum:[...new Set(types.map(t=>t.value))],...(nullable?{nullable:true}:{})};
  if(types.every(t=>t.flags&ts.TypeFlags.BooleanLiteral))return {type:'boolean',...(nullable?{nullable:true}:{})};
  return {anyOf:types.map((t,i)=>schema(t,hint+'Variant'+i,depth+1)),...(nullable?{nullable:true}:{})};
 }
 if(type.flags&ts.TypeFlags.StringLike)return {type:'string'};if(type.flags&ts.TypeFlags.NumberLike)return {type:'number'};if(type.flags&ts.TypeFlags.BooleanLike)return {type:'boolean'};
 const symbol=type.getSymbol(),name=symbol?.getName();
 if(name==='Date')return {type:'string',format:'date-time'};
 if(name==='Buffer'||name==='StreamableFile')return {type:'string',format:'binary'};
 if(checker.isArrayType(type)||checker.isTupleType(type)){const args=checker.getTypeArguments(type);return {type:'array',items:schema(args[0],hint+'Item',depth+1)}}
 if(['JsonValue','InputJsonValue','JsonObject','InputJsonObject'].includes(type.aliasSymbol?.getName()))return {type:'object',additionalProperties:true,'x-json-contract':'versioned snapshot or free JSON; semantic validation applies'};
 if(typeRefs.has(type))return {$ref:'#/components/schemas/'+typeRefs.get(type)};
 const base=safeName(name&&!name.startsWith('__')?name:hint),index=usedNames.get(base)??0;usedNames.set(base,index+1);const key=base+(index?'_'+index:'');typeRefs.set(type,key);schemas[key]={type:'object'};
 const props={},required=[];
 for(const p of checker.getPropertiesOfType(type)){
  if(p.getName().startsWith('__')||p.flags&(ts.SymbolFlags.Method|ts.SymbolFlags.Function))continue;
  const declaration=p.valueDeclaration??p.declarations?.[0];if(!declaration)continue;
  if(declaration.modifiers?.some(m=>[ts.SyntaxKind.PrivateKeyword,ts.SyntaxKind.ProtectedKeyword,ts.SyntaxKind.StaticKeyword].includes(m.kind)))continue;
  const pt=checker.getTypeOfSymbolAtLocation(p,declaration);let s=schema(pt,key+'_'+p.getName(),depth+1);const ds=decorators(declaration);const optional=Boolean(p.flags&ts.SymbolFlags.Optional)||ds.some(d=>d.expression.getText()==='IsOptional');
  const constraints=ds.map(d=>({name:d.expression.getText(),arguments:d.arguments.map(literal)}));
  for(const d of ds){
   const n=d.expression.getText(),v=literal(d.arguments[0]);
   const each=d.arguments.some(a=>/each\s*:\s*true/.test(a.getText()));
   const item=each&&s.type==='array';let target=item?{...s.items}:{...s};
   if(n==='IsMongoId')target={...target,format:'uuid','x-legacy-format':'mongodb-objectid'};
   if(n==='IsInt')target={...target,type:'integer'};if(n==='IsString')target={...target,type:'string'};if(n==='IsBoolean')target={...target,type:'boolean'};
   if(n==='IsEmail')target={...target,format:'email'};if(n==='IsDateString')target={...target,format:'date-time'};
   if(n==='IsOptional')target={...target,nullable:true};
   const keys={Min:'minimum',Max:'maximum',MinLength:'minLength',MaxLength:'maxLength',ArrayMinSize:'minItems',ArrayMaxSize:'maxItems'};
   if(keys[n]&&typeof v==='number')target={...target,[keys[n]]:v};
   if(n==='IsIn'&&Array.isArray(v))target={...target,enum:v};if(n==='ArrayUnique')target={...target,uniqueItems:true};
   s=item?{...s,items:target}:target;
  }
  if(constraints.length)s['x-validation-decorators']=constraints;
  if(/^id$|Id$/.test(p.getName())&&!['clientEventId','questionId','optionId'].includes(p.getName())&&s.type==='string'&&!s.enum)s={...s,format:'uuid'};
  props[p.getName()]=s;if(!optional)required.push(p.getName());
 }
 const stringIndex=checker.getIndexTypeOfType(type,ts.IndexKind.String);
 schemas[key]={type:'object',properties:props,...(required.length?{required}:{}),additionalProperties:stringIndex?schema(stringIndex,key+'Entry',depth+1):false};
 return {$ref:'#/components/schemas/'+key};
}
function unwrap(type){return checker.getPromisedTypeOfPromise(type)??type}
function source(n){const s=n.getSourceFile();return {file:rel(s.fileName),line:s.getLineAndCharacterOfPosition(n.getStart()).line+1}}
const graph=new Map();
function graphNode(node){const loc=source(node),key=loc.file+':'+loc.line;if(graph.has(key))return key;const item={key,...loc,name:node.name?.getText()??'callback',calls:[],throws:[],databaseOperations:[],semanticChecks:[]};graph.set(key,item);
 function visit(n){
  if(ts.isNewExpression(n)&&/Exception$/.test(n.expression.getText()))item.throws.push({exception:n.expression.getText(),message:n.arguments?.[0]?.getText()??'',...source(n)});
  if(ts.isCallExpression(n)){
   const expr=n.expression.getText();if(/\.(findMany|findFirst|findUnique|create|createMany|update|updateMany|delete|deleteMany|upsert|count|aggregate|aggregateRaw|\$transaction|\$runCommandRaw)$/.test(expr))item.databaseOperations.push({operation:expr,...source(n)});
   if(/(?:require|assert|validate|ensure|check|withinAcademic|effectiveExam|currentExamLearning)/i.test(expr))item.semanticChecks.push({call:expr,...source(n)});
   const declaration=checker.getResolvedSignature(n)?.declaration;
   if(declaration?.body&&declaration!==node&&declaration.getSourceFile().fileName.startsWith(path.join(be,'src')+path.sep))item.calls.push(graphNode(declaration));
  }ts.forEachChild(n,visit)
 }if(node.body)visit(node.body);item.calls=[...new Set(item.calls)];return key}
const paths={},matrix=[],httpNodes=[];
for(const sf of sources.filter(s=>s.fileName.endsWith('.controller.ts'))){for(const controller of sf.statements.filter(ts.isClassDeclaration)){
 if(!dec(controller,'Controller'))continue;
 for(const method of controller.members.filter(ts.isMethodDeclaration)){
  const route=inventory.endpoints.find(e=>e.controller===controller.name.text&&e.handler===method.name.getText());if(!route)continue;
  const operationId=route.controller+'_'+route.handler,routePath=route.route.replace(/:([A-Za-z0-9_]+)/g,'{$1}'),publicRoute=Boolean(dec(method,'Public')||dec(controller,'Public'));
  const key=route.method+' '+route.route,phase=scope.legacyEndpoints.find(e=>e.key===key).phaseId;
  const params=[],bodyParts=[],contextParameters=[];
  for(const p of method.parameters){for(const d of decorators(p)){
   const kind=d.expression.getText(),name=literal(d.arguments[0]),type=checker.getTypeAtLocation(p),s=schema(type,operationId+'_'+p.name.getText());
   if(kind==='Body'){if(name)bodyParts.push({name,schema:s,required:!p.questionToken});else bodyParts.push({schema:s,required:!p.questionToken})}
   else if(['Param','Query'].includes(kind)){
    if(name)params.push({in:kind==='Param'?'path':'query',name:String(name),required:kind==='Param'||(!p.questionToken&&!p.initializer),schema:kind==='Param'&&/^id$|Id$/.test(String(name))?{type:'string',format:'uuid'}:name==='portal'?{type:'string',enum:['admin','teacher','student','parent']}:s,'x-source-pipes':d.arguments.slice(1).map(a=>a.getText())});
    else {const data=s.$ref?schemas[s.$ref.split('/').pop()]:s;for(const [n,property]of Object.entries(data.properties??{}))params.push({in:'query',name:n,required:data.required?.includes(n)??false,schema:property})}
   }else if(kind==='UploadedFile')bodyParts.push({name:'file',schema:{type:'string',format:'binary'},required:true});
   else if(kind==='CurrentUser')contextParameters.push({name:p.name.getText(),claim:name??'principal',type:checker.typeToString(type)});
  }}
  for(const match of routePath.matchAll(/\{(\w+)\}/g))if(!params.some(p=>p.in==='path'&&p.name===match[1]))params.push({in:'path',name:match[1],required:true,schema:match[1]==='portal'?{type:'string',enum:['admin','teacher','student','parent']}:{type:'string',format:'uuid'}});
  const declared=unwrap(checker.getReturnTypeOfSignature(checker.getSignatureFromDeclaration(method))),returns=[],allReturns=[];
  function responses(n){if(ts.isReturnStatement(n)&&n.expression){allReturns.push(n.expression);if(ts.isObjectLiteralExpression(n.expression)){const data=n.expression.properties.find(p=>ts.isPropertyAssignment(p)&&p.name.getText()==='data');if(data)returns.push(checker.getTypeAtLocation(data.initializer));}}ts.forEachChild(n,responses)}if(method.body)responses(method.body);
  const declaredName=checker.typeToString(declared);const binary=/StreamableFile|Buffer/.test(declaredName)||allReturns.some(n=>/StreamableFile|response\.send|res\.send/.test(n.getText()));
  let responseSchema;if(binary)responseSchema={type:'string',format:'binary'};else if(returns.length)responseSchema=returns.length===1?schema(returns[0],operationId+'Data'):{anyOf:returns.map((t,i)=>schema(t,operationId+'Data'+i))};else {const data=checker.getPropertyOfType(declared,'data');responseSchema=data?schema(checker.getTypeOfSymbolAtLocation(data,method),operationId+'Data'):schema(declared,operationId+'Data')}
  const declaredCode=literal(dec(method,'HttpCode')?.arguments[0]);const code=typeof declaredCode==='number'?declaredCode:route.method==='POST'?201:200;
  const requiredPermissions=route.controller==='AuthController'?[]:permissions[route.controller]?.[route.handler];if(!publicRoute&&requiredPermissions===undefined)throw Error('Missing permission declaration '+key);
  const nodeKey=graphNode(method);httpNodes.push(nodeKey);
  const disabled=route.controller==='AuthController'&&route.handler==='register',feature=disabled?'DISABLED':route.controller==='CourseController'?'PAUSED_WITH_READINESS_GATES':/Insight/.test(route.handler)&&route.controller==='StudyCoachController'?'FEATURE_FLAG_STUDY_COACH_INSIGHTS_ENABLED':'ACTIVE_SOURCE';
  const responsesObject={};if(!disabled)responsesObject[String(code)]={description:'Success; business rules and scope remain authoritative',content:{[binary?'application/octet-stream':'application/json']:{schema:binary?responseSchema:{type:'object',required:['success','message','data','timestamp'],properties:{success:{type:'boolean',enum:[true]},message:{type:'string'},data:responseSchema,timestamp:{type:'string',format:'date-time'}},additionalProperties:false}}}};
  for(const status of ['400','401','403','404','409','413','429','500','503'])responsesObject[status]={description:({'400':'Validation failure','401':'Invalid or revoked authentication','403':'Permission, setup or business-state denial','404':'Unavailable resource/tenant','409':'Revision or invariant conflict','413':'File/body size limit','429':'Rate limit','500':'Internal failure','503':'Unavailable dependency'})[status],content:{'application/json':{schema:{$ref:'#/components/schemas/ApiError'}}}};
  const operation={operationId,tags:[route.controller.replace('Controller','')],summary:literal(dec(method,'ApiOperation')?.arguments[0])??route.handler,security:publicRoute?[]:[{tenantBearer:[]}],parameters:params,responses:responsesObject,'x-phase':phase,'x-source':source(method),'x-permissions-any':requiredPermissions??[],'x-source-state':feature,'x-principal-bindings':contextParameters,'x-call-graph-root':nodeKey};
  if(typeof operation.summary!=='string'||operation.summary.startsWith('{'))operation.summary=route.handler;
  if(bodyParts.length){const consumes=literal(dec(method,'ApiConsumes')?.arguments[0])??(bodyParts.some(b=>b.name==='file')?'multipart/form-data':'application/json');let requestSchema;if(bodyParts.length===1&&!bodyParts[0].name)requestSchema=bodyParts[0].schema;else{const props={},required=[];for(const part of bodyParts){if(part.name){props[part.name]=part.schema;if(part.required)required.push(part.name)}else{const obj=part.schema.$ref?schemas[part.schema.$ref.split('/').pop()]:part.schema;Object.assign(props,obj.properties);required.push(...obj.required??[])}}requestSchema={type:'object',properties:props,required:[...new Set(required)],additionalProperties:false}}operation.requestBody={required:bodyParts.some(p=>p.required),content:{[consumes]:{schema:requestSchema}}}}
  paths[routePath]??={};if(paths[routePath][route.method.toLowerCase()])throw Error('Duplicate operation '+key);paths[routePath][route.method.toLowerCase()]=operation;
  matrix.push({key,operationId,phaseId:phase,source:source(method),featureState:feature,authentication:publicRoute?'PUBLIC_TENANT_SCOPED':'TENANT_ACCESS_TOKEN_AND_ACTIVE_SESSION',permissionsAny:requiredPermissions??[],parameters:params,requestBody:operation.requestBody??null,successStatus:disabled?null:code,response:responseSchema,binary,callGraphRoot:nodeKey});
 }
}}
schemas.ApiError={type:'object',required:['success','statusCode','message','errors','path','timestamp','requestId','code'],properties:{success:{type:'boolean',enum:[false]},statusCode:{type:'integer'},message:{type:'string'},errors:{type:'array',items:{type:'string'}},path:{type:'string'},timestamp:{type:'string',format:'date-time'},requestId:{type:'string',format:'uuid'},code:{type:'string',enum:['VALIDATION_FAILED','AUTH_REQUIRED','FORBIDDEN','RESOURCE_UNAVAILABLE','REVISION_CONFLICT','PAYLOAD_TOO_LARGE','RATE_LIMITED','INTERNAL_ERROR','DEPENDENCY_UNAVAILABLE']}},additionalProperties:false};
const hooks=[],realtime=[],domainFiles=[],sourceManifest=[];
for(const sf of sources){sourceManifest.push({file:rel(sf.fileName),sha256:hash(sf.fileName)});if(/\/(domain|validators)\//.test(sf.fileName))domainFiles.push({file:rel(sf.fileName),sha256:hash(sf.fileName),exports:sf.statements.filter(n=>n.modifiers?.some(m=>m.kind===ts.SyntaxKind.ExportKeyword)).map(n=>n.name?.getText()).filter(Boolean)});
 function visit(n){if(ts.isCallExpression(n)&&['setInterval','setTimeout','Cron'].includes(n.expression.getText()))hooks.push({kind:n.expression.getText(),expression:n.getText().slice(0,1200),...source(n)});if(ts.isMethodDeclaration(n)&&['onModuleInit','onModuleDestroy','onApplicationShutdown'].includes(n.name.getText()))hooks.push({kind:n.name.getText(),root:graphNode(n),...source(n)});if(ts.isMethodDeclaration(n)&&dec(n,'SubscribeMessage'))realtime.push({direction:'client-to-server',event:literal(dec(n,'SubscribeMessage').arguments[0]),root:graphNode(n),...source(n)});if(ts.isCallExpression(n)&&/\.emit$/.test(n.expression.getText())&&n.arguments[0]&&ts.isStringLiteralLike(n.arguments[0]))realtime.push({direction:'server-to-client',event:literal(n.arguments[0]),...source(n)});ts.forEachChild(n,visit)}visit(sf);
}
const callers=[];
for(const file of ['lib','context'].flatMap(d=>fs.existsSync(path.join(fe,d))?walk(path.join(fe,d)):[]).filter(f=>/\.(ts|tsx)$/.test(f))){const sf=ts.createSourceFile(file,read(file),ts.ScriptTarget.Latest,true);function visit(n){if(ts.isCallExpression(n)&&/^(authenticatedRequest|authenticatedBlobRequest|authenticatedUploadRequest|request|requestBlob)$/.test(n.expression.getText())&&n.arguments[0]){let expression=n.arguments[0].getText();let route=ts.isStringLiteralLike(n.arguments[0])?n.arguments[0].text:expression.startsWith('`')?expression.slice(1,-1).replace(/\$\{[^}]+\}/g,':value'):null;if(expression.startsWith('portalAuthPath('))route='/auth/:portal/'+literal(n.arguments[0].arguments[0]);if(route?.startsWith('/')){let method='GET';const options=n.arguments[1];if(options&&ts.isObjectLiteralExpression(options)){const p=options.properties.find(p=>ts.isPropertyAssignment(p)&&p.name.getText()==='method');if(p)method=literal(p.initializer)}callers.push({file:path.relative(fe,file),line:sf.getLineAndCharacterOfPosition(n.getStart()).line+1,method,route:'/api/v1'+route.split('?')[0],expression})}}ts.forEachChild(n,visit)}visit(sf)}
for(const entry of matrix){const pattern=new RegExp('^'+entry.key.split(' ').slice(1).join(' ').split('/').map(s=>s.startsWith(':')?'[^/]+':s.replace(/[.*+?^${}()|[\]\\]/g,'\\$&')).join('/')+'$');entry.frontendCallers=callers.filter(c=>entry.key.startsWith(c.method+' ')&&pattern.test(c.route));}
// OpenAPI 3.0 Reference Objects cannot have schema siblings. Null on a union
// requires an explicit branch because nullable only applies to a declared type.
function normalize(value){
 if(Array.isArray(value))return value.map(normalize);
 if(!value||typeof value!=='object')return value;
 let o=Object.fromEntries(Object.entries(value).map(([k,v])=>[k,normalize(v)]));
 if(o.$ref&&Object.keys(o).length>1){const {$ref,...rest}=o;o={allOf:[{$ref}],...rest};}
 if(o.nullable&&!o.type){delete o.nullable;o={anyOf:[o,{type:'object',nullable:true,enum:[null]}]};}
 return o;
}
for(const k of Object.keys(schemas))schemas[k]=normalize(schemas[k]);
for(const k of Object.keys(paths))paths[k]=normalize(paths[k]);
for(let i=0;i<matrix.length;i++)matrix[i]=normalize(matrix[i]);
write('api-contract-matrix.json',matrix);write('call-graph.json',[...graph.values()]);write('source-inventory.json',{sourceManifest,domainFiles,hooks,realtime,frontendCallers:callers,featurePolicies:[{scope:'AuthController.register',state:'DISABLED',reason:'School issues student accounts'},{scope:'CourseController',state:'PAUSED_WITH_READINESS_GATES',reason:'Preserve pause; no activation/cutover'},{scope:'StudyCoachController insights',state:'FEATURE_FLAG',flag:'STUDY_COACH_INSIGHTS_ENABLED',default:false}]});
write('openapi.target.json',{openapi:'3.0.3',info:{title:'EStude Go SaaS target contract',version:'g00-2026-10-15',description:'Design contract derived from DTOs and inferred service data types, not proof of Go implementation. IDs become UUID. Global and semantic policies are normative in API_CONTRACT.md. Free JSON is intentional for snapshots, settings, analytics and provider output.'},servers:[{url:'https://{portal}.{tenant}.estude.io.vn',variables:{portal:{default:'student',enum:['admin','teacher','student','parent']},tenant:{default:'demo-school'}}}],paths,components:{securitySchemes:{tenantBearer:{type:'http',scheme:'bearer',bearerFormat:'JWT (tenant + session bound)'}},schemas}});
if(matrix.length!==inventory.endpoints.length)throw Error('Missing controller contracts');
fs.writeFileSync(path.join(out,'API_MATRIX.md'),['# Contract từng API','',`Có ${matrix.length} operation; request DTO và response data được trích bằng TypeScript checker. OpenAPI là contract đích, không phải endpoint Go đã chạy.`,'','| Operation | Phase | Source state | Auth / quyền ANY | Request | Response |','|---|---|---|---|---|---|',...matrix.map(e=>`| ${e.key} | ${e.phaseId} | ${e.featureState} | ${e.authentication==='PUBLIC_TENANT_SCOPED'?'public':e.permissionsAny.join(', ')||'authenticated self-service'} | ${e.requestBody?Object.keys(e.requestBody.content).join(', '):'—'} | ${e.successStatus??'disabled / 403'} ${e.binary?'binary':'JSON'} |`),''].join('\n'));
console.log(JSON.stringify({operations:matrix.length,schemas:Object.keys(schemas).length,callGraphNodes:graph.size,domainFiles:domainFiles.length,hooks:hooks.length,realtime:realtime.length,frontendCalls:callers.length}));
