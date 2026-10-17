const S3rver=require('./tooling/node_modules/s3rver');const fs=require('node:fs');
const [directory,addressFile]=process.argv.slice(2);if(!directory||!addressFile)throw Error('temporary directory and address file required');
fs.mkdirSync(directory,{recursive:true});
const server=new S3rver({port:0,address:'127.0.0.1',silent:true,directory,resetOnClose:true,allowMismatchedSignatures:false,configureBuckets:[{name:'g01-fixture',configs:[Buffer.from('<CORSConfiguration><CORSRule><AllowedOrigin>*</AllowedOrigin><AllowedMethod>PUT</AllowedMethod><AllowedMethod>GET</AllowedMethod><AllowedMethod>HEAD</AllowedMethod><AllowedHeader>*</AllowedHeader><ExposeHeader>ETag</ExposeHeader></CORSRule></CORSConfiguration>')]}]});
// S3rver validates supplied signatures but permits unsigned requests by default.
// Explicit private-bucket boundary: actual signed requests still use S3rver auth.
server.middleware.unshift(async(ctx,next)=>{if(ctx.method!=="OPTIONS"&&!ctx.get("Authorization")&&!ctx.query['X-Amz-Signature']&&!ctx.query.Signature){ctx.status=403;ctx.body='AccessDenied';return}await next()});
server.run().then(({address,port})=>fs.writeFileSync(addressFile,'http://'+address+':'+port)).catch(e=>{console.error(e.message);process.exit(1)});
for(const signal of ['SIGTERM','SIGINT'])process.on(signal,async()=>{await server.close();process.exit(0)});
