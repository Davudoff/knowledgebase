'use strict'

function decide(title,body,action,danger=false){
 const dialog=document.querySelector('#decision')
 if(dialog.open)return Promise.resolve(false)
 const ok=dialog.querySelector('#approve')
 dialog.querySelector('#decision-title').textContent=title
 dialog.querySelector('#decision-body').textContent=body
 ok.textContent=action
 ok.className=danger?'destructive':''
 dialog.returnValue='cancel'
 const previous=document.activeElement
 return new Promise(resolve=>{
  dialog.addEventListener('close',()=>{
   resolve(dialog.returnValue==='yes')
   requestAnimationFrame(()=>{if(document.activeElement===document.body)previous?.focus({preventScroll:true})})
  },{once:true})
  dialog.showModal()
  dialog.querySelector('[value=cancel]').focus()
 })
}
function say(message){
 const box=document.querySelector('#feedback')
 box.textContent=message
 box.hidden=false
 clearTimeout(say.timer)
 say.timer=setTimeout(()=>box.hidden=true,4500)
}
function remember(message){
 try{sessionStorage.setItem('kb-feedback',message)}catch{}
}
try{
 const msg=sessionStorage.getItem('kb-feedback')
 sessionStorage.removeItem('kb-feedback')
 if(msg)say(msg)
}catch{}
const normalizeTerm=s=>s.trim().toLocaleLowerCase('ru').replaceAll('ё','е').replace(/\s+/g,' ')
function filterList(input,items,count,empty){
 const update=()=>{
  const query=normalizeTerm(input.value)
  let n=0
  for(const [node,title] of items){
   node.hidden=!normalizeTerm(title).includes(query)
   if(!node.hidden)n++
  }
  count.textContent=n?'Показано '+n+' из '+items.length:items.length?'Совпадений нет. Попробуйте другую часть названия.':empty
 }
 input.addEventListener('input',update)
 update()
 return update
}
function setupSections(sections){
 const input=document.querySelector('#section-query')
 const items=Array.from(document.querySelector('#sections').children,(el,i)=>[el,sections[i].name])
 const update=filterList(input,items,document.querySelector('#section-count'),'Доступных разделов пока нет.')
 document.querySelector('#clear-sections').onclick=()=>{input.value='';update();input.focus()}
}
function setupQuestions(input){
 const groups=Array.from(document.querySelectorAll('.faq-group'))
 const topics=document.querySelector('#topics')
 let selected=null
 function update(){
  const q=normalizeTerm(input.value)
  let total=0
  for(const g of groups){
   let n=0
   for(const item of g.querySelectorAll('details')){
    item.hidden=!!(selected&&selected!==g)||!normalizeTerm(item.textContent).includes(q)
    if(!item.hidden)n++
   }
   g.hidden=!n
   total+=n
  }
  document.querySelector('#faq-count').textContent=total?(q||selected?'Найдено вопросов — '+total:''):'Нет совпадений. Очистите поиск или выберите «Все темы».'
 }
 for(const group of [null,...groups]){
  const b=document.createElement('button')
  b.type='button'
  b.textContent=group?group.querySelector('h2').textContent:'Все темы'
  b.setAttribute('aria-pressed',String(!group))
  b.onclick=()=>{
   selected=group
   for(const item of topics.children)item.setAttribute('aria-pressed',String(item===b))
   update()
  }
  topics.append(b)
 }
 input.addEventListener('input',update)
 update()
}
if(document.querySelector('#faq-query'))setupQuestions(document.querySelector('#faq-query'))
if(document.querySelector('#tag-query'))filterList(document.querySelector('#tag-query'),Array.from(document.querySelectorAll('.tag-grid a'),a=>[a,a.querySelector('span').textContent]),document.querySelector('#tag-count'),'Тегов пока нет.')
const copySample=document.querySelector('#copy-sample')
if(copySample)copySample.onclick=async()=>{
 const sample=document.querySelector('#sample-text')
 try{await navigator.clipboard.writeText(sample.textContent);say('Шаблон скопирован')}
 catch{
  const range=document.createRange()
  range.selectNodeContents(sample)
  const selection=window.getSelection()
  selection.removeAllRanges()
  selection.addRange(range)
  say('Текст выделен. Скопируйте его через меню браузера.')
 }
}