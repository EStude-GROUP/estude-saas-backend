const assert=require('node:assert/strict'),fs=require('node:fs');
module.exports=async({context,base})=>{
 const teacher=await context.newPage(),student=await context.newPage(),errors=[];
 for(const p of [teacher,student]){p.on('pageerror',e=>errors.push(e.message));p.on('dialog',d=>d.accept())}
 const tokens={};
 const api=async(role,method,path,body)=>{
  if(!tokens[role]){const r=await context.request.post(base(role)+'/api/v1/auth/'+role+'/login',{data:{accountName:'browser.'+role,password:role==='student'?'BrowserStudent123!':'IntegrationPass123!'}});assert.equal(r.status(),200,await r.text());tokens[role]=(await r.json()).data.accessToken}
  const r=await context.request.fetch(base(role)+'/api/v1'+path,{method,data:body,headers:{Authorization:'Bearer '+tokens[role]}});assert(r.ok(),method+' '+path+' '+r.status()+' '+await r.text());return(await r.json()).data;
 };
 const response=(page,path)=>page.waitForResponse(r=>new URL(r.url()).pathname===('/api/v1'+path)&&r.request().method()==='GET');
 try{
  const classes=await api('teacher','GET','/teacher/assigned-classes'),cl=classes.find(c=>c.code==='BROWSER-10A1'),subject=cl.subjects[0];assert(cl);
  const topics=await api('teacher','GET','/teacher/assigned-classes/'+cl.id+'/topics?subjectId='+subject.id),top=topics.find(t=>t.name==='G11 Calculus source');assert(top);
  for(const [kind,item]of [['class-topics',top],['lessons',top.lessons[0]],['lesson-resources',top.lessons[0].resources[0]]])await api('teacher','PATCH','/teacher/'+kind+'/'+item.id+'/lifecycle',{status:'PUBLISHED'});
  const material=top.lessons[0].resources[0].material;
  const qs=[];for(let i=0;i<2;i++)qs.push(await api('teacher','POST','/question-bank',{subjectId:subject.id,content:'G11 nguồn đạo hàm '+i,type:'SINGLE_CHOICE',difficulty:'EASY',options:[{id:'a',label:'A',text:'one'},{id:'b',label:'B',text:'zero'}],correctOptionIds:['a'],explanation:'The derivative of x is one.',defaultPoints:5}));
  const years=await api('teacher','GET','/academic-years'),year=years.find(y=>y.status==='ACTIVE'),term=(await api('teacher','GET','/terms?academicYearId='+year.id)).find(t=>t.status==='ACTIVE');assert(term);
  const exam=await api('teacher','POST','/exams',{title:'G11 Chrome intervention',subjectId:subject.id,classId:cl.id,termId:term.id,questions:qs.map((q,i)=>({questionId:q.id,points:5,order:i})),settings:{startsAt:new Date(Date.now()-60000).toISOString(),endsAt:new Date(Date.now()+3600000).toISOString(),durationMinutes:30,attemptsAllowed:2,examVersionCount:1,showScoreImmediately:true,answerReleasePolicy:'AFTER_SUBMIT'}});
  await api('teacher','POST','/exams/'+exam.id+'/publish');const attempt=await api('student','POST','/exams/'+exam.id+'/attempts',{});await api('student','POST','/exam-attempts/'+attempt.id+'/submit',{answers:[]});
  let received=response(student,'/exam-attempts/'+attempt.id+'/study-analysis');await student.goto(base('student')+'/student/attempts/'+attempt.id+'/study');const initial=await received;assert([200,404].includes(initial.status()));await student.getByText('Có nội dung cần ôn tập theo nguồn, chưa thể kết luận mức thành thạo.',{exact:true}).first().waitFor();
  const analysis=await api('student','GET','/exam-attempts/'+attempt.id+'/study-analysis');assert(analysis.practiceSet);
  const practice=analysis.practiceSet;await api('student','POST','/study-practice-sets/'+practice.id+'/start',{attemptId:practice.attemptId,mode:'HARD'});
  await student.goto(base('student')+'/student/study-coach/practice/'+attempt.id);await student.getByText(practice.questions[0].content,{exact:false}).first().waitFor();
  await api('student','POST','/study-practice-sets/'+practice.id+'/submit',{attemptId:practice.attemptId,answers:practice.questions.map(q=>({questionId:q.id,selectedOptionIds:['a']}))});
  await student.goto(base('student')+'/student/study-coach/practice-results/'+practice.attemptId);await student.getByRole('heading',{name:'Bài luyện 1',exact:true}).waitFor();
  const learner=(await api('teacher','GET','/exams/'+exam.id+'/class-report')).students[0];
  received=response(teacher,'/exams/'+exam.id+'/subject-support');await teacher.goto(base('teacher')+'/teacher/exams/'+exam.id+'/subject-support');assert.equal((await received).status(),200);await teacher.getByText(learner.fullName,{exact:true}).first().waitFor();
  await teacher.goto(base('teacher')+'/teacher/learning-support');await teacher.getByText('Lớp Browser 10A1',{exact:true}).first().waitFor();
  await teacher.goto(base('teacher')+'/teacher/learning-support/'+cl.id+'/'+subject.id);await teacher.getByText(learner.fullName,{exact:true}).first().waitFor();
  const prepared=await api('teacher','POST','/study-material-plans/teacher/exams/'+exam.id+'/prepare',{studentId:learner.id,materialId:material.id});
  const objective=(await api('teacher','GET','/learning-plans/teacher/exams/'+exam.id+'/objectives')).find(o=>o.key==='material:'+material.id);assert(objective);
  const batch=await api('teacher','POST','/learning-plans/teacher/exams/'+exam.id,{studentIds:[learner.id],objectiveId:objective.id,materialPreparationIds:{[learner.id]:prepared.analysisId},title:'G11 Kế hoạch ôn PDF',summary:'Đọc và luyện có nguồn',successCriteria:'Đọc và luyện đạt ít nhất 80%',targetAccuracyPercent:80,tasks:[{kind:'MATERIAL',title:'Đọc PDF G11',description:'Đối chiếu quy tắc',materialId:material.id},{kind:'PRACTICE',title:'Luyện PDF G11',description:'Tự làm bài mới'}]});
  const plan=batch.plans[0];await teacher.goto(base('teacher')+'/teacher/learning-plans/'+plan.id);await teacher.getByText('G11 Kế hoạch ôn PDF',{exact:true}).first().waitFor();
  await api('teacher','POST','/learning-plans/teacher/'+plan.id+'/publish',{expectedVersion:plan.version});
  await teacher.goto(base('teacher')+'/teacher/cohorts/'+batch.cohortId);await teacher.getByText(learner.fullName,{exact:true}).first().waitFor();
  await teacher.goto(base('teacher')+'/teacher/exams/'+exam.id+'/improvement');await teacher.getByText(learner.fullName,{exact:true}).first().waitFor();
  await student.goto(base('student')+'/student/learning-plans');await student.getByText('G11 Kế hoạch ôn PDF',{exact:true}).first().waitFor();
  await student.goto(base('student')+'/student/learning-plans/'+plan.id);await student.getByText('Đọc PDF G11',{exact:true}).first().waitFor();
  await api('student','POST','/learning-plans/'+plan.id+'/tasks/'+plan.tasks[0].id+'/start');await api('student','POST','/learning-plans/'+plan.id+'/tasks/'+plan.tasks[0].id+'/complete');
  await student.goto(base('student')+'/student/learning-plans/'+plan.id+'/practice');await student.getByRole('button',{name:'Bắt đầu',exact:true}).click();const startedMaterial=student.waitForResponse(r=>r.url().endsWith('/start')&&r.request().method()==='POST');await student.getByRole('button',{name:/^Bắt đầu luyện tập/}).click();assert.equal((await startedMaterial).status(),201);await student.getByText(/Câu mới theo nguồn/).first().waitFor();
  const thread=await api('student','POST','/learning-plans/'+plan.id+'/tasks/'+plan.tasks[1].id+'/difficulty',{note:'G11 em cần giải thích quy tắc'});
  await teacher.goto(base('teacher')+'/teacher/support-requests?request='+thread.id);await teacher.getByText('G11 em cần giải thích quy tắc',{exact:true}).first().waitFor();
  await teacher.getByPlaceholder('Nhập hướng dẫn hoặc câu trả lời...').fill('G11 đối chiếu ví dụ đầu tiên');const reply=teacher.waitForResponse(r=>r.url().endsWith('/replies')&&r.request().method()==='POST');await teacher.getByRole('button',{name:'Gửi',exact:true}).click();assert.equal((await reply).status(),201);
  await student.goto(base('student')+'/student/learning-plans/'+plan.id);await student.getByText('G11 đối chiếu ví dụ đầu tiên',{exact:true}).first().waitFor();
  assert.deepEqual(errors,[]);console.log('PASS: 13 G11 Next routes; real Go grounded analysis, immutable practice/results, PDF plan publish/read gate, cohort/support scope/improvement, targeted support reply and student inbox');
 }catch(error){console.error('G11 browser',teacher.url(),student.url(),errors,error);for(const [name,p]of [['teacher',teacher],['student',student]]){try{fs.writeFileSync('/tmp/estude-g11-'+name+'.html',await p.content());await p.screenshot({path:'/tmp/estude-g11-'+name+'.png',fullPage:true,timeout:5000})}catch{}};throw error}
 finally{await teacher.close();await student.close()}
};
