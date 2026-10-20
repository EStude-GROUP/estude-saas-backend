const assert=require('node:assert/strict');
// Runs inside the existing isolated G02 Chrome fixture; no external account,
// browser profile, or fabricated API response is used.
module.exports=async({admin,context,base})=>{
 const routes=[
 ['/admin/academic-data','/academic-years','Browser 2026–2027'],
 ['/admin/classes','/classes','BROWSER-10A1'],
 ['/admin/course-offerings','/course-offerings/readiness','Thêm môn cho lớp'],
 ['/admin/parent-student-links','/users/parent-student-links','browser.parent'],
 ['/admin/settings/parent-links','/users/parent-link-settings','Bắt buộc duyệt liên kết'],
 ['/admin/subject-assignments','/subject-teacher-assignments','BROWSER-MATH'],
 ['/admin/subjects','/subjects','BROWSER-MATH'],
 ];
 for(const [route,api,text]of routes){const loaded=admin.waitForResponse(r=>r.url().includes('/api/v1'+api)&&r.request().method()==='GET');assert.equal((await admin.goto(base('admin')+route)).status(),200);assert.equal((await loaded).status(),200,route+' real Go data');await admin.getByText(text,{exact:false}).first().waitFor()}
 await admin.getByRole('button',{name:'Thêm môn học',exact:true}).click();
 await admin.getByLabel('Mã môn học',{exact:true}).fill('CHROME-G03');await admin.getByLabel('Tên môn học (quốc tế)',{exact:true}).fill('Chrome Subject');await admin.getByLabel('Tên môn học tiếng Việt',{exact:true}).fill('Môn Chrome G03');
 const created=admin.waitForResponse(r=>r.url().endsWith('/subjects')&&r.request().method()==='POST');await admin.locator('#subject-form').getByRole('button',{name:'Thêm môn học',exact:true}).click();assert.equal((await created).status(),201);await admin.getByText('CHROME-G03',{exact:true}).waitFor();
 await admin.goto(base('admin')+'/admin/parent-student-links');await admin.getByRole('button',{name:'Duyệt',exact:true}).waitFor();const approved=admin.waitForResponse(r=>r.url().endsWith('/approve')&&r.request().method()==='PATCH');await admin.getByRole('button',{name:'Duyệt',exact:true}).click();assert.equal((await approved).status(),200);await admin.getByRole('button',{name:'Duyệt',exact:true}).waitFor({state:'detached'});
 // G02 has already logged this context into the teacher portal. Opening /login
 // again races its valid-session redirect, so exercise the restored session.
 const teacher=await context.newPage();
 for(const [route,api,text]of [['/teacher/classes','/teacher/assigned-classes','Lớp Browser 10A1'],['/teacher/courses','/teacher/assigned-classes','Toán học Browser'],['/teacher/students','/teacher/students','browser.student']]){const loaded=teacher.waitForResponse(r=>r.url().includes('/api/v1'+api)&&r.request().method()==='GET');assert.equal((await teacher.goto(base('teacher')+route)).status(),200);assert.equal((await loaded).status(),200);await teacher.getByText(text,{exact:true}).first().waitFor()}
 await teacher.close();console.log('PASS: 10 G03 Next routes with real Go academic data; Chrome subject creation and parent approval; teacher class/subject/student scope');
};
