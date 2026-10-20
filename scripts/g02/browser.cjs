// Isolated UI acceptance. Launched only by the opt-in Go integration fixture.
const assert=require('node:assert/strict'),http=require('node:http'),net=require('node:net'),path=require('node:path'),fs=require('node:fs'),{spawn}=require('node:child_process');
const {chromium}=require('./tooling/node_modules/playwright-core');
const root=path.resolve(__dirname,'../..'),frontend=process.env.ESTUDE_BROWSER_FRONTEND||path.resolve(root,'../estude-frontend');
const api=process.env.ESTUDE_BROWSER_API,mail=process.env.ESTUDE_BROWSER_MAIL,slug=process.env.ESTUDE_BROWSER_SLUG;
assert(process.env.ESTUDE_INTEGRATION_ISOLATED==='1'&&api?.startsWith('http://127.0.0.1:')&&mail?.startsWith('http://127.0.0.1:')&&slug?.startsWith('g02-'));
const listen=server=>new Promise(resolve=>server.listen(0,'127.0.0.1',()=>resolve(server.address().port)));
const delay=ms=>new Promise(resolve=>setTimeout(resolve,ms));
(async()=>{
 const temporary=net.createServer();const nextPort=await listen(temporary);await new Promise(resolve=>temporary.close(resolve));
 const configFiles=["tsconfig.json","next-env.d.ts"].map(file=>({file:path.join(frontend,file),data:fs.readFileSync(path.join(frontend,file))}));
 const production=process.env.ESTUDE_BROWSER_PRODUCTION==='1';
 const log=fs.openSync('/tmp/estude-g02-next-browser.txt','w');
 const next=spawn(process.execPath,[path.join(frontend,'node_modules/next/dist/bin/next'),production?'start':'dev','--hostname','localhost','--port',String(nextPort)],{cwd:frontend,env:{...process.env,NEXT_PUBLIC_API_URL:'/api/v1',NEXT_PUBLIC_AUTH_PORTAL:'',ESTUDE_APP_ROLE:'',NEXT_DIST_DIR:production?'.next':'.next-g02-test',NEXT_TELEMETRY_DISABLED:'1'},stdio:['ignore',log,log]});
 let fixturePhase=0;
 const proxy=http.createServer((req,res)=>{
  if(process.env.ESTUDE_BROWSER_DEBUG)console.log("PROXY",req.method,req.url,req.headers.host);const target=new URL(req.url,req.url.startsWith('/api/v1/')?api:`http://localhost:${nextPort}`);
  const upstream=http.request(target,{method:req.method,headers:{...req.headers,host:req.headers.host,"x-forwarded-host":req.headers.host,"x-forwarded-proto":"http","x-forwarded-for":`192.0.2.${({admin:1,teacher:2,student:3,parent:4}[req.headers.host.split(".")[0]]??5)+fixturePhase*10}`}},reply=>{const headers={...reply.headers};if(process.env.ESTUDE_BROWSER_DEBUG)console.log("REPLY",reply.statusCode,headers.location,headers["x-middleware-rewrite"]);if(headers.location){const location=new URL(headers.location,`http://${req.headers.host}`);if(location.port===String(nextPort)){location.host=req.headers.host;headers.location=location.href}}res.writeHead(reply.statusCode,headers);reply.pipe(res)});
  upstream.on('error',()=>{res.writeHead(502);res.end()});req.pipe(upstream);
 });
 const websocketProxy=require(path.join(frontend,'node_modules/http-proxy')).createProxyServer({changeOrigin:false,ws:true});
 websocketProxy.on('error',(_error,_request,socket)=>socket?.destroy());
 proxy.on('upgrade',(req,socket,head)=>{
  if(req.url?.split('?',1)[0]!=='/api/v1/class-chat/ws'){socket.destroy();return}
  delete req.headers['x-tenant-slug'];req.headers['x-forwarded-host']=req.headers.host;req.headers['x-forwarded-proto']='http';req.headers['x-forwarded-for']='192.0.2.99';
  websocketProxy.ws(req,socket,head,{target:api});
 });
 let browser;
 try{
  const port=await listen(proxy);
  let ready=false;for(let i=0;i<120;i++){try{const r=await fetch(`http://localhost:${nextPort}/login`);if(r.ok){ready=true;break}}catch{}await delay(500)}assert(ready,'Next dev failed to start');
  browser=await chromium.launch({channel:'chrome',headless:true,args:['--no-proxy-server']});
  const context=await browser.newContext();context.setDefaultTimeout(60000);context.setDefaultNavigationTimeout(60000);
  if(process.env.ESTUDE_BROWSER_DEBUG)context.on('page',page=>{page.on('pageerror',error=>console.log('PAGE ERROR',error.message));page.on('requestfailed',request=>console.log('REQUEST FAILED',request.url(),request.failure()?.errorText))});
  const base=portal=>`http://${portal}.${slug}.localhost:${port}`;
  const login=async(portal,account,password='IntegrationPass123!')=>{const page=await context.newPage();await page.goto(base(portal)+'/login',{waitUntil:'domcontentloaded'});assert.equal(new URL(page.url()).host,new URL(base(portal)).host,'proxy lost tenant host');await page.getByLabel('Tên tài khoản',{exact:true}).fill(account);await page.getByLabel('Mật khẩu',{exact:true}).fill(password);const response=page.waitForResponse(r=>r.url().endsWith(`/auth/${portal}/login`)&&r.request().method()==='POST');await page.getByRole('button',{name:'Đăng nhập',exact:true}).click();assert.equal((await response).status(),200);return page};
  const admin=await login('admin','admin');await admin.waitForURL('**/admin/dashboard');await admin.goto(base('admin')+'/admin/accounts');await admin.getByText('browser.teacher',{exact:true}).first().waitFor();
  await admin.goto(base('admin')+'/admin/settings/permissions');await admin.getByRole('heading',{name:'Phân quyền động',exact:true}).first().waitFor();
  await admin.goto(base('admin')+'/admin/settings/default-passwords');await admin.getByText('Mật khẩu mặc định',{exact:true}).first().waitFor();
  const defaults=admin.getByLabel('Mật khẩu mới',{exact:true});await defaults.nth(2).waitFor();for(let i=0;i<3;i++)await defaults.nth(i).fill('111111');const saved=admin.waitForResponse(r=>r.url().endsWith('/users/default-password-settings')&&r.request().method()==='PATCH');await admin.getByRole('button',{name:'Lưu cấu hình',exact:true}).click();assert.equal((await saved).status(),200);assert.equal(await admin.getByText('Đã cấu hình',{exact:true}).count(),3);
  for(const role of ['teacher','student','parent']){
   const p=await login(role,`browser.${role}`,'111111');await p.getByRole('heading',{name:'Thiết lập tài khoản lần đầu'}).waitFor();await p.reload();await p.getByRole('heading',{name:'Thiết lập tài khoản lần đầu'}).waitFor();await p.goto(base(role)+`/${role}/dashboard`);await p.getByRole('heading',{name:'Thiết lập tài khoản lần đầu'}).waitFor();
   const recipient=`browser.${role}@example.test`;await p.getByLabel('Email khôi phục',{exact:true}).fill(recipient);const sent=p.waitForResponse(r=>r.url().endsWith(`/auth/${role}/first-login/request-otp`));await p.getByRole('button',{name:'Gửi mã xác thực',exact:true}).click();assert.equal((await sent).status(),200);
   const otp=await(await fetch(mail+'?recipient='+encodeURIComponent(recipient))).json();assert.match(otp.code,/^\d{6}$/);await p.getByLabel('Mã xác thực',{exact:true}).fill(otp.code);await p.getByLabel('Mật khẩu mới',{exact:true}).fill('111111');await p.getByLabel('Nhập lại mật khẩu mới',{exact:true}).fill('111111');await p.locator('button[type=submit]').click();await p.getByText(/Mật khẩu cần 8–128/).waitFor();
   const chosen=role==='student'?'BrowserStudent123!':'IntegrationPass123!';await p.getByLabel('Mật khẩu mới',{exact:true}).fill(chosen);await p.getByLabel('Nhập lại mật khẩu mới',{exact:true}).fill(chosen);const completed=p.waitForResponse(r=>r.url().endsWith(`/auth/${role}/first-login/complete`));await p.locator('button[type=submit]').click();assert.equal((await completed).status(),200);await p.waitForURL(url=>url.pathname.endsWith('/login')&&url.searchParams.get('setup')==='complete');await p.close();
   const ready=await login(role,`browser.${role}`,chosen);await ready.waitForURL(`**/${role}/dashboard`);await ready.goto(base(role)+`/${role}/settings/sessions`);await ready.getByText('Thiết bị này',{exact:true}).first().waitFor();await ready.close();
  }
  if(!process.env.ESTUDE_G11_ONLY&&!process.env.ESTUDE_G12_ONLY&&process.env.ESTUDE_G03_BROWSER==='1')await require('../g03/browser.cjs')({admin,context,base,login});
  if(!process.env.ESTUDE_G11_ONLY&&!process.env.ESTUDE_G12_ONLY&&process.env.ESTUDE_G04_BROWSER==='1')await require('../g04/browser.cjs')({admin,context,base});
  if(!process.env.ESTUDE_G11_ONLY&&!process.env.ESTUDE_G12_ONLY&&process.env.ESTUDE_G05_BROWSER==='1')await require('../g05/browser.cjs')({context,base});
  if(!process.env.ESTUDE_G11_ONLY&&!process.env.ESTUDE_G12_ONLY&&process.env.ESTUDE_G06_BROWSER==='1'){fixturePhase=6;await require('../g06/browser.cjs')({context,base});fixturePhase=0;}
  if(!process.env.ESTUDE_G11_ONLY&&!process.env.ESTUDE_G12_ONLY&&process.env.ESTUDE_G07_BROWSER==='1'){fixturePhase=7;await require('../g07/browser.cjs')({context,base});fixturePhase=0;}
  if(!process.env.ESTUDE_G11_ONLY&&!process.env.ESTUDE_G12_ONLY&&process.env.ESTUDE_G08_BROWSER==='1'){fixturePhase=8;await require('../g08/browser.cjs')({admin,context,base});fixturePhase=0;}
  if(!process.env.ESTUDE_G11_ONLY&&!process.env.ESTUDE_G12_ONLY&&process.env.ESTUDE_G10_BROWSER==='1'){fixturePhase=10;await require('../g10/browser.cjs')({admin,context,base});fixturePhase=0;}
  if(!process.env.ESTUDE_G12_ONLY&&process.env.ESTUDE_G11_BROWSER==='1'){fixturePhase=11;await require('../g11/browser.cjs')({context,base});fixturePhase=0;}
  if(!process.env.ESTUDE_G11_ONLY&&!process.env.ESTUDE_G12_ONLY&&process.env.ESTUDE_G09_BROWSER==='1'){fixturePhase=9;await require('../g09/browser.cjs')({admin,context,base});fixturePhase=0;}
  if(process.env.ESTUDE_G12_BROWSER==='1'){fixturePhase=12;await require('../g12/browser.cjs')({admin,context,base,browser,setPhase:n=>{fixturePhase=n}});fixturePhase=0;}
  const first=await context.newPage(),second=await context.newPage();await Promise.all([first.goto(base('admin')+'/admin/settings/sessions'),second.goto(base('admin')+'/admin/settings/sessions')]);await Promise.all([first.getByText('Thiết bị này',{exact:true}).first().waitFor(),second.getByText('Thiết bị này',{exact:true}).first().waitFor()]);
  await Promise.all([first.reload(),second.reload()]);await Promise.all([first.getByText('Thiết bị này',{exact:true}).first().waitFor(),second.getByText('Thiết bị này',{exact:true}).first().waitFor()]);
  assert.equal(await first.evaluate(()=>Object.keys(localStorage).some(k=>/token/i.test(k))),false);
  const anonymous=await browser.newContext();const recovery=await anonymous.newPage();await recovery.goto(base('parent')+'/parent/forgot-password');await recovery.getByLabel('Tên tài khoản',{exact:true}).fill('browser.parent');const requested=recovery.waitForResponse(r=>r.url().endsWith('/password-reset/request'));await recovery.getByRole('button',{name:'Gửi mã xác thực',exact:true}).click();assert.equal((await requested).status(),200);const resetCode=await(await fetch(mail+'?recipient=browser.parent%40example.test')).json();await recovery.getByLabel('Mã xác thực',{exact:true}).fill(resetCode.code);await recovery.getByLabel('Mật khẩu mới',{exact:true}).fill('BrowserParent123!');await recovery.getByLabel('Nhập lại mật khẩu mới',{exact:true}).fill('BrowserParent123!');await recovery.getByRole('button',{name:'Đặt lại mật khẩu',exact:true}).click();await recovery.getByText(/Đã đặt lại mật khẩu/).waitFor();await anonymous.close();
  const scope=JSON.parse(fs.readFileSync(path.join(root,'docs/MIGRATION_SCOPE.json')));const routes=scope.frontendPages.filter(p=>p.phaseId==='G02').map(p=>p.key);assert.equal(routes.length,27);const publicContext=await browser.newContext();
  fixturePhase=2;for(const route of routes){const prefix=route.split('/')[1];const portal=['admin','teacher','student','parent'].includes(prefix)?prefix:route==='/register'||route.startsWith('/first-login')?'student':'admin';const publicRoute=route.endsWith('/login')||route.endsWith('/forgot-password')||route==='/login'||route==='/register';const page=await(publicRoute?publicContext:context).newPage();const response=await page.goto(base(portal)+route,{waitUntil:'domcontentloaded'});assert.equal(response.status(),200,'route '+route);await page.locator('body').waitFor();await page.close()}
  await publicContext.close();console.log('PASS: 27 G02 route/identity smoke checks; dashboard and academic data remain under their owning phases');
  console.log('PASS: real Chrome + Next UI, simple default settings, mandatory OTP/strong password setup for all three roles, four portal logins, sessions and concurrent two-tab restore');
  await context.close();
 }finally{await browser?.close();websocketProxy.close();await new Promise(resolve=>proxy.close(resolve));next.kill('SIGTERM');await Promise.race([new Promise(resolve=>next.once('exit',resolve)),delay(5000)]);if(next.exitCode===null)next.kill('SIGKILL');fs.closeSync(log);for(const item of configFiles)fs.writeFileSync(item.file,item.data)}
})().catch(error=>{console.error(error.stack);process.exitCode=1});
