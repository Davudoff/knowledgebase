'use strict'
const $=s=>document.querySelector(s), params=new URLSearchParams(location.search)
function el(tag,parent,text='',cls=''){
 const n=document.createElement(tag);n.textContent=text;n.className=cls;parent.append(n);return n
}
function link(p,text,url,cls){const a=el('a',p,text,cls);a.href=url;return a}
function error(e){const n=$('#notice');n.hidden=false;n.textContent=e.message;n.scrollIntoView({block:'center'})}
async function request(path,data){
 const r=await fetch(path,data?{method:'POST',body:data instanceof FormData?data:new URLSearchParams(data)}:{})
 if(r.status===409&&r.headers.get("content-type")?.includes("application/json"))throw Error((await r.json()).error)
 if(!r.ok||new URL(r.url).pathname==='/login')throw Error(({400:'Проверьте поля, уникальность названия и выбранный раздел.',401:'Сеанс завершён. Войдите снова в другой вкладке.',403:'Недостаточно прав.',404:'Материал недоступен.',409:'Нельзя удалить непустой раздел или отключить последнего администратора.',413:'Файл слишком большой.'})[r.status]||'Не удалось выполнить запрос. Проверьте соединение и сеанс.')
 return r
}
const get=async path=>(await request(path)).json()
async function save(path,data,message='Изменения сохранены'){
 const response=await request(path,data)
 remember(message)
 if(response.redirected)location.assign(response.url)
 else location.reload()
}
async function approveChange(title,body,action,run,danger=false){
 if(await decide(title,body,action,danger))return run()
}
function button(p,label,fn,cls='ghost'){
 const b=el('button',p,label,cls);b.type='button'
 b.onclick=async()=>{b.disabled=true;try{await fn()}catch(e){error(e)}finally{b.disabled=false}}
 return b
}
function select(p,label,options,value){
 const n=el('select',el('label',p,label))
 n.autocomplete="off"
 for(const [id,name] of options)n.add(new Option(name,id))
 if(value!=null)n.value=value
 return n
}
function field(p,name,type='text',value=''){
 const n=el('input',el('label',p,name));n.type=type;n.value=value
 if(type==='password')n.autocomplete='new-password'
 return n
}
function fold(p,title,cls='panel'){const d=el('details',p,'',cls);el('summary',d,title);return d}
const date=v=>new Date(v).toLocaleString('ru-RU')
const sec=id=>'/?category='+id
const url=n=>n.kind==='section'?sec(n.id):'/articles/'+n.id
const label=n=>n.name+(n.archived?' · устарела':'')
const roles=[['reader','Читатель'],['editor','Редактор'],['admin','Администратор']]

async function init(){
 if(!$('#directory'))return
 if(matchMedia('(max-width:800px)').matches)$('#directory').open=false
 const nodes=await get('/api/tree'), sections=nodes.filter(n=>n.kind==='section')
 const byId=new Map(sections.map(n=>[n.id,n])), children=new Map()
 for(const n of nodes){if(!children.has(n.parent))children.set(n.parent,[]);children.get(n.parent).push(n)}
 const kids=id=>children.get(id)||[]
 const article=nodes.find(n=>n.kind==='article'&&location.pathname.split('/')[2]==n.id)
 const current=Number(params.get('category'))||article?.parent||null
 const path=[]
 for(let n=byId.get(current);n;n=byId.get(n.parent))path.unshift(n)
 function branch(p,id){
  for(const n of kids(id)){
   if(n.kind==='article'){link(p,label(n),url(n),article===n?'selected':'');continue}
   const d=fold(p,n.name,'branch')
   d.ontoggle=()=>{if(d.open&&d.children.length===1){
    const list=el('div',d);link(list,'Обзор раздела →',url(n));branch(list,n.id)
   }}
   d.open=path.includes(n)
  }
 }
 const tree=$('#tree')
 function filter(){
  tree.replaceChildren()
  const q=$('#filter').value.toLowerCase().trim()
  if(!q)branch(tree,null)
  else for(const n of nodes)if(n.name.toLowerCase().includes(q))link(tree,label(n),url(n))
  if(!tree.children.length)el('p',tree,q?'Совпадений нет':'Материалов пока нет')
 }
 $('#filter').oninput=filter;filter()
 if(path.length){
  let p=$('#crumb')||el('p',$('#cards'))
  p.replaceChildren();link(p,'Главная','/')
  for(const n of path){p.append(' / ');link(p,n.name,url(n))}
 }
 if($('#cards')&&!params.has('tag')){
  if(current)$('#headline').textContent=byId.get(current)?.name||'Раздел недоступен'
  for(const n of kids(current).filter(n=>n.kind==='section')){
   const card=link($('#cards'),'',url(n),'topic card')
   const icon=el('span',card,'','icon')
   const shapes=['M4 5h6l2 2h8v12H4z M4 10h16','M5 4h14v16H5z M9 4v9l3-2 3 2V4','M3 8l9-5 9 5-9 5z M3 12l9 5 9-5 M3 16l9 5 9-5','M6 3h9l4 4v14H6z M10 11h5 M10 15h5']
   icon.innerHTML='<svg width="30" height="30" viewBox="0 0 24 24" fill="#ABC3FF" stroke="#536EDF" stroke-width="1.5" stroke-linejoin="round"><path d="'+shapes[(n.id-1)%4]+'"/></svg>'
   const box=el('div',card),items=kids(n.id)
   el('h3',box,n.name);el('p',box,items.slice(0,3).map(x=>x.name).join(' · ')||'В разделе пока нет материалов.')
   el('strong',box,'Открыть раздел →');el('small',box,'Материалов — '+items.length)
  }
  if(current){
   const shown=new Set([...document.querySelectorAll('[data-item]')].map(x=>+x.dataset.item))
   for(const n of kids(current))if(n.kind==='article'&&!shown.has(n.id))link($('#article-list'),label(n),url(n),'card')
  }
 }
 for(const n of nodes.filter(n=>n.archived)){const p=$('[data-item="'+n.id+'"]');if(p)el('strong',p,'Устаревшая статья','warn')}
 if($('.editor'))for(const o of $('.editor select').options)if(o.value&&!byId.get(+o.value)?.editable)o.disabled=true
 if($('#sections'))for(const n of sections){
  const p=el('div',$('#sections'),'','card')
  const title=link(p,'',url(n),'section-title')
  const parentName=byId.get(n.parent)?.name
  if(parentName)el('span',title,parentName,'section-parent')
  title.append(n.name)
  if(!n.editable)continue
  const d=fold(p,'Изменить раздел','')
  const name=field(d,'Название','text',n.name)
  const parent=select(d,'Родительский раздел',[['','Верхний уровень'],...sections.filter(x=>x.editable&&x!==n).map(x=>[x.id,x.name])],n.parent)
  button(d,'Сохранить',async()=>{
   if(parent.value!==String(n.parent??'')&&!await decide('Переместить раздел «'+n.name+'»?','Вложенные материалы переместятся вместе с ним. Права доступа могут измениться.','Переместить'))return
   await save('/api/categories/'+n.id,{name:name.value,parent:parent.value})
  },'')
  if(!kids(n.id).length)button(d,'Удалить',()=>approveChange('Удалить раздел «'+n.name+'»?','Пустой раздел исчезнет из дерева. Восстановить его через историю нельзя.','Удалить раздел',()=>save('/categories/'+n.id+'/delete',{},'Раздел удалён'),true),'danger')
 }
 if($('#sections'))setupSections(sections)
 if($('#admin'))await administration(sections)
}
async function documentPage(doc){
 const base='/api/articles/'+doc.dataset.id+'/',edit=doc.dataset.edit==='true',arch=doc.dataset.archive==='true'
 if(edit){
  const remove=$('#remove-article')
  remove.disabled=false
  remove.onclick=async()=>{
   if(!await decide('Удалить статью «'+doc.querySelector('h1').textContent+'»?','Статья, история изменений и ссылки на вложения будут удалены. Чтобы сохранить историю, пометьте статью устаревшей.','Удалить статью',true))return
   remove.disabled=true
   try{await save(location.pathname+'/delete',{},'Статья удалена')}catch(e){error(e);remove.disabled=false}
  }
  button(doc.querySelector('.actions'),arch?'Вернуть в поиск':'Пометить устаревшей',()=>approveChange(
   arch?'Вернуть статью в поиск?':'Пометить статью устаревшей?',
   arch?'Статья снова появится в результатах поиска у сотрудников с доступом.':'Статья исчезнет из поиска. Её по-прежнему можно будет открыть через дерево или по ссылке.',
   arch?'Вернуть':'Пометить',()=>save(base+'archive',{archived:!arch},arch?'Статья возвращена в поиск':'Статья отмечена как устаревшая')))
 }
 const p=$('#files'),files=await get(base+'files')
 if(files.length||edit)el('h2',p,'Вложения')
 for(const f of files){
  const row=el('div',p,'','file'),src=base+'files/'+f.id
  link(row,f.name+' · '+Math.ceil(f.size/1024)+' КБ',src)
  if(/\.(png|jpe?g|webp|gif)$/i.test(f.name)){
   const img=el('img',row);img.src=src;img.alt=f.name;img.loading='lazy'
   if(edit)el('code',row,'![Описание]('+src+')')
  }
  if(edit)button(row,'Удалить файл',()=>approveChange('Удалить файл «'+f.name+'»?','Ссылки на это вложение перестанут открываться, в том числе в старых версиях статьи.','Удалить файл',()=>save(src+'/delete',{},'Файл удалён из статьи'),true),'danger')
 }
 if(!edit)return
 const input=field(p,'Файл или изображение до 10 МиБ','file')
 button(p,'Прикрепить',()=>{const f=input.files[0];if(!f||f.size>10485760)throw Error('Выберите файл до 10 МиБ.');const data=new FormData();data.append('file',f);return save(base+'files',data)})
 const history=fold($('#history'),'История и сравнение версий','')
 history.ontoggle=async()=>{
  if(!history.open||history.children.length>1)return
  try{
   const versions=await get(base+'versions')
   const opts=versions.map(v=>[v.id,'№ '+v.id+' · '+date(v.created)+' · '+v.title])
   const left=select(history,'Исходная версия',opts,versions[1]?.id)
   const right=select(history,'Сравнить с версией',opts)
   const out=el('div',history,'','compare')
   function compare(){
    out.replaceChildren()
    const pair=[left,right].map(s=>versions.find(v=>v.id==s.value))
    pair.forEach((v,i)=>{
     const col=el('div',out)
     el('h3',col,'№ '+v.id+' · '+v.title,v.title!==pair[1-i].title?'diff':'')
     el('p',col,(v.tags||[]).join(', '),JSON.stringify(v.tags)!==JSON.stringify(pair[1-i].tags)?'diff':'')
     const lines=pair[1-i].body.split('\n')
     v.body.split('\n').forEach((line,j)=>el('div',col,line||' ',line===lines[j]?'':'diff'))
     button(col,'Восстановить № '+v.id,()=>approveChange('Восстановить версию № '+v.id+'?','Заголовок «'+v.title+'», текст и теги от '+date(v.created)+' станут новой версией. История, раздел и вложения сохранятся.','Восстановить',()=>save(base+'versions/'+v.id+'/restore',{},'Создана новая версия на основе № '+v.id)))
    })
   }
   left.onchange=right.onchange=compare;compare()
  }catch(e){error(e)}
 }
}

async function administration(sections){
 const p=$('#admin'),base='/api/admin/',users=await get(base+'users')
 switch(params.get('tab')){
 case 'audit':{
  el('h2',p,'Журнал действий')
  const logs=await get(base+'audit'+(params.has('before')?'?before='+Number(params.get('before')):''))
  const names={'/login':'Вход','/logout':'Выход','/articles':'Создание статьи','/articles/:id':'Изменение статьи','/categories':'Создание раздела','/api/categories/:id':'Изменение раздела','/api/admin/users':'Создание пользователя','/api/admin/users/:id':'Изменение пользователя',archive:'Изменение статуса',restore:'Восстановление версии',delete:'Удаление',files:'Загрузка файла',restrict:'Настройка доступа',':user':'Изменение прав'}
  for(const v of logs){
   const [method,route]=v.action.split(' '),row=el('div',p,'','card')
   el('strong',row,method==='GET'?'Просмотр':names[route]||names[route.split('/').pop()]||route)
   el('div',row,date(v.created)+' · '+users.find(u=>u.id===v.uid)?.login+' · '+v.target)
  }
  if(logs.length===100)link(p,'Далее →','?tab=audit&before='+logs.at(-1).id,'btn')
  break}
 case 'access':{
  el('h2',p,'Доступ к разделам')
  el('p',p,'Эти разрешения действуют в закрытых разделах и их подразделах. Для редактирования нужна роль «Редактор» на вкладке «Пользователи». В открытых разделах этой роли достаточно.')
  const grants=await get(base+'access')
  for(const n of sections){
   const list=grants.filter(x=>x.id===n.id),restricted=list[0].restricted,route=base+'categories/'+n.id
   const d=fold(p,n.name+' · '+(restricted?'закрыт':'без собственных ограничений'))
   button(d,restricted?'Снять ограничение':'Закрыть раздел',()=>approveChange('Изменить доступ к разделу «'+n.name+'»?',restricted?'Собственное ограничение раздела будет снято. Ограничения других уровней сохранятся.':'Для доступа к разделу и его подразделам потребуется персональное разрешение. Администраторы сохранят доступ.',restricted?'Снять ограничение':'Закрыть раздел',()=>save(route+'/restrict',{restricted:!restricted})))
   for(const u of users.filter(x=>x.role!=='admin')){
    const row=el('div',d,'','row')
    const level=select(row,u.login+' · '+roles.find(x=>x[0]===u.role)[1]+(u.blocked?' · заблокирован':''),[['none','Нет разрешения'],['read','Чтение'],['edit','Редактирование (для редакторов)']],list.find(x=>x.uid===u.id)?.level)
    const note=el('p',d)
    note.setAttribute('role','status')
    function explain(){
     note.textContent=u.blocked?'Вход заблокирован. Проверьте состояние на вкладке «Пользователи».':
      u.role==='reader'&&level.value==='edit'?'Пока у пользователя роль «Читатель», он сможет только читать. Для редактирования измените роль на вкладке «Пользователи».':''
    }
    level.onchange=explain;explain()
    button(row,'Применить',async()=>{if(!await decide('Изменить разрешение для '+u.login+'?',n.name+' — '+level.selectedOptions[0].text+'. Учитываются также роль и ограничения родительских разделов.','Применить'))return;await request(route+'/access/'+u.id,{level:level.value});explain();note.textContent='Сохранено. '+note.textContent})
   }
  }
  break}
 default:{
  el('h2',p,'Пользователи')
  el('p',p,'Логин не определяет роль. Для редактирования выберите роль «Редактор» и состояние «Активен». После сохранения сотруднику нужно войти заново.')
  for(const u of [null,...users]){
   const d=fold(p,u?u.login+' · '+roles.find(x=>x[0]===u.role)[1]+(u.blocked?' · заблокирован':''):'＋ Добавить пользователя')
   const login=u?null:field(d,'Логин')
   const role=select(d,'Роль',roles,u?.role)
   const blocked=u?select(d,'Состояние',[['false','Активен'],['true','Заблокирован']],String(u.blocked)):null
   const pass=field(d,u?'Новый пароль (оставьте пустым, чтобы сохранить прежний)':'Пароль от 12 символов','password')
   if(u)el('p',d,'При сохранении все сеансы этого пользователя завершатся.')
   button(d,u?'Сохранить':'Создать',async()=>{
    if((!u||pass.value)&&[...pass.value].length<12)throw Error('Введите пароль от 12 символов.')
    if(u){
     const summary=[role.selectedOptions[0].text,blocked.selectedOptions[0].text]
     if(pass.value)summary.push('смена пароля')
     if(!await decide('Изменить запись «'+u.login+'»?',summary.join(' · ')+'. Все текущие сеансы пользователя завершатся.','Сохранить'))return
    }else if(role.value==='admin'&&!await decide('Создать администратора?',login.value+' получит полный доступ ко всем разделам и управлению пользователями.','Создать'))return
    return save(base+'users'+(u?'/'+u.id:''),{login:login?.value||'',password:pass.value,role:role.value,blocked:blocked?.value||''})
   },'')
  }
 }}
}
async function drafts(form){
 const key='draft:'+document.body.dataset.user+':'+form.action,status=$('#draft')
 const persist=()=>{try{sessionStorage.setItem(key,JSON.stringify(Object.fromEntries(new FormData(form))));status.textContent='Черновик сохранён в этой вкладке до её закрытия.'}catch{status.textContent='Браузер не сохранил черновик. Скопируйте текст перед выходом.'}}
 form.oninput=persist
 form.onsubmit=async e=>{
  e.preventDefault();persist()
  const data=new FormData(form)
  form.inert=true
  try{
   const r=await request(form.action,data)
   if(!r.redirected)throw Error('Сохранение не подтверждено.')
   try{sessionStorage.removeItem(key)}catch{}
   remember("Статья сохранена")
   location.assign(r.url)
  }catch(e){error(Error(e.message+' Текст остался в форме. Проверьте сохранение перед повторной отправкой.'))}
  finally{form.inert=false}
 }
 try{
  const saved=sessionStorage.getItem(key)
  if(saved&&await decide('Вернуть черновик?','В этой вкладке остался несохранённый текст. Можно подставить его в форму и проверить перед публикацией.','Вернуть черновик')){
   for(const [k,v] of Object.entries(JSON.parse(saved)))form.elements.namedItem(k).value=v
   status.textContent='Восстановлен черновик. Проверьте раздел и текст перед сохранением.'
  }
 }catch{status.textContent='Локальное хранение недоступно.'}
}
if($('.editor'))drafts($('.editor'))
const articlePage=$('.doc[data-id]')
if(articlePage)documentPage(articlePage).catch(error)
if($('#results')){
 let timer
 $('.finder input').oninput=e=>{
  clearTimeout(timer);const q=e.target.value
  timer=setTimeout(async()=>{
   try{const path='/search?q='+encodeURIComponent(q)
    const r=await request(path)
    const html=new DOMParser().parseFromString(await r.text(),'text/html')
    if($('.finder input').value===q){$('#results').replaceChildren(...html.querySelector('#results').childNodes);history.replaceState(null,'',path)}
   }catch(e){error(e)}
  },300)
 }
}
init().catch(error)

if($('#directory'))matchMedia('(max-width:800px)').addEventListener('change',e=>$('#directory').open=!e.matches)
for(const a of document.querySelectorAll('nav a'))if(a.href===location.href)a.setAttribute('aria-current','page')
