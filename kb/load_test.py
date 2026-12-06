"""Local isolated benchmark. Run with python load_test.py from Windows."""
import csv, json, math, os, platform, re, secrets, socket, subprocess as sp
import tempfile, threading, time, http.client, sys
from concurrent.futures import ThreadPoolExecutor
from datetime import datetime
from pathlib import Path
from urllib.parse import urlencode

ROOT = Path(__file__).resolve().parent
OUT = ROOT.parent / 'load-results' / datetime.now().strftime('%Y%m%d-%H%M%S')
HOST = '127.0.0.1'
TOPICS = ['приемка материалов','передача смены','выдача оборудования','проверка документов',
          'учет имущества','подготовка отчета','организация выезда','возврат инструмента']
QUERIES = ['приемка','"передача смены"','оборудование','проверка документов',
           'имущество','отчет','выезд','возврат инструмента']
secret = secrets.token_hex(24)
samples = []
summary = []

def port():
    with socket.socket() as s:
        s.bind((HOST,0))
        return s.getsockname()[1]

def seed(sql):
    names = ','.join("'"+t+"'" for t in TOPICS)
    sql(f"""
    BEGIN;
    SET LOCAL kb.uid='1';
    INSERT INTO users(login,hash,role)
      SELECT 'reader'||i,hash,'reader' FROM users CROSS JOIN generate_series(1,49) i WHERE login='admin';
    INSERT INTO categories(name) SELECT 'Раздел '||i FROM generate_series(1,10)i;
    INSERT INTO categories(name,parent,restricted)
      SELECT 'Группа '||i,1+(i-1)%10,i%10=0 FROM generate_series(1,40)i;
    INSERT INTO section_access(section,uid,level)
      SELECT c.id,u.id,'read' FROM categories c CROSS JOIN users u WHERE c.restricted AND u.role='reader';
    INSERT INTO tags(name) SELECT unnest(ARRAY[{names}]);
    INSERT INTO articles(title,category_id,body_md)
      SELECT (ARRAY[{names}])[1+(i-1)%8]||' № '||i,11+(i-1)%40,
      '## Порядок работы' || chr(10)||chr(10)||
      'Ответственный сотрудник сверяет данные по объекту '||i||' и фиксирует результат в журнале.'||
      (SELECT string_agg(chr(10)||chr(10)||j||'. Сверьте номер заявки '||(i*10+j)||
       ' с записью в журнале. Если данные расходятся, сообщите руководителю группы и укажите причину расхождения.', '' ORDER BY j)
       FROM generate_series(1,5+i%8) j)
      FROM generate_series(1,5000)i;
    INSERT INTO article_tags SELECT id,1+(id-1)%8 FROM articles;
    COMMIT;
    VACUUM ANALYZE articles;
    ANALYZE;
    """)
    counts=sql("select (select count(*) from users),(select count(*) from articles),(select count(*) from categories)")
    if counts!='50|5000|50': raise RuntimeError(counts)

def login(i):
    c=http.client.HTTPConnection(HOST,http_port,timeout=20)
    c.request('POST','/login',urlencode(dict(login='reader'+str(i),password=secret)),
              {'Content-Type':'application/x-www-form-urlencoded'})
    r=c.getresponse()
    r.read()
    if r.status!=303: raise RuntimeError('login '+str(r.status))
    cookie=r.getheader('Set-Cookie').split(';')[0]
    c.close()
    return cookie

def worker(uid,n,rep,pairs,gate,stop=None):
    c=http.client.HTTPConnection(HOST,http_port,timeout=15)
    rows=[]
    gate.wait(timeout=40)
    j=0
    while j<pairs or (stop is not None and not stop.is_set() and j<500):
        k=(uid*7+j+rep)%8
        article=1+k+8*((uid*37+j*13+rep*71)%625)
        for op,path,marker in [
            ('search','/search?'+urlencode({'q':QUERIES[k]}),TOPICS[k]+' № '),
            ('article','/articles/'+str(article),'data-id="'+str(article)+'"')]:
            err=''
            start=time.perf_counter()
            try:
                c.request('GET',path,headers={'Cookie':cookies[uid]})
                r=c.getresponse()
                data=r.read()
                duration=(time.perf_counter()-start)*1000
                if r.status!=200 or marker.encode() not in data:
                    err='HTTP '+str(r.status)+' or unexpected content'
            except Exception as ex:
                duration=(time.perf_counter()-start)*1000
                err=type(ex).__name__
                c.close()
            rows.append([n,rep,uid+1,op,path,round(duration,4),err])
        j+=1
    c.close()
    return rows

def save_csv(name,header,rows):
    with (OUT/name).open('w',encoding='utf-8-sig',newline='') as f:
        w=csv.writer(f,delimiter=';')
        w.writerow(header)
        w.writerows(rows)

def record(n,rep,rows,elapsed):
    samples.extend(rows)
    for op in sorted(set(r[3] for r in rows)):
        group=[r for r in rows if r[3]==op]
        t=sorted(r[5] for r in group if not r[6])
        limit=1000 if op=='search' else 500
        good=sum(v<=limit for v in t)
        pct=lambda p:round(t[math.ceil(len(t)*p)-1],2) if t else None
        passed=len(t)==len(group) and good>=len(group)*(.95 if op=='search' else 1)
        row=dict(clients=n,run=rep,operation=op,requests=len(group),errors=len(group)-len(t),
                 p50_ms=pct(.5),p95_ms=pct(.95),max_ms=pct(1),limit_ms=limit,
                 over_ms_limit=len(t)-good,success_per_sec=round(len(t)/elapsed,2),passed=passed)
        summary.append(row)
        print(n,rep,op,'p95',row['p95_ms'],'max',row['max_ms'],'errors',row['errors'],flush=True)
    save_csv('requests.csv',['clients','run','user','operation','path','ms','error'],samples)
    save_csv('summary.csv',summary[0].keys(),[r.values() for r in summary])
    (OUT/'report.json').write_text(json.dumps(dict(environment=info,results=summary),ensure_ascii=False,indent=2),encoding='utf8')

def measure():
    for n in [1,5,10,20]:
        with ThreadPoolExecutor(n) as pool:
            for rep in range(4):
                gate=threading.Barrier(n+1)
                jobs=[pool.submit(worker,i,n,rep,2 if rep==0 else 20,gate) for i in range(n)]
                start=time.perf_counter()
                gate.wait(timeout=40)
                rows=[r for job in jobs for r in job.result()]
                if rep: record(n,rep,rows,time.perf_counter()-start)

def browser_probe():
    from playwright.sync_api import sync_playwright
    with sync_playwright() as pw, ThreadPoolExecutor(19) as pool:
        browser=pw.chromium.launch(channel='msedge',headless=True)
        info['browser']=browser.version
        page=browser.new_page()
        key,value=cookies[19].split('=',1)
        page.context.add_cookies([dict(name=key,value=value,url=base)])
        page.goto(base+'/articles/1')
        page.wait_for_selector('#tree summary')
        stop=threading.Event()
        gate=threading.Barrier(20)
        jobs=[pool.submit(worker,i,20,4,0,gate,stop) for i in range(19)]
        rows=[]
        start=time.perf_counter()
        try:
            gate.wait(timeout=40)
            for j in range(30):
                if any(job.done() for job in jobs): raise RuntimeError('Background load ended early')
                path='/articles/'+str(1+j*157)
                err=''
                t=time.perf_counter()
                try:
                    with page.expect_response(lambda r:r.url.endswith('/files'),timeout=15000) as files:
                        response=page.goto(base+path,timeout=15000)
                    if response.status!=200 or files.value.status!=200:
                        raise RuntimeError('HTTP error')
                    files.value.body()
                    page.locator('#tree summary').first.wait_for(timeout=15000)
                    ready=page.evaluate("""async () => {
                      await new Promise(resolve=>requestAnimationFrame(()=>requestAnimationFrame(resolve)))
                      if (!document.querySelector('.doc[data-id]') || !document.querySelector('#notice').hidden)
                        throw Error('Missing article or visible error')
                      return performance.now()
                    }""")
                except Exception as ex:
                    ready=(time.perf_counter()-t)*1000
                    err=str(ex)[:150]
                rows.append([20,4,20,'browser',path,round(ready,4),err])
        finally:
            stop.set()
        for job in jobs: rows.extend(job.result())
        record(20,4,rows,time.perf_counter()-start)
        browser.close()

def main():
    global http_port,base,cookies,info
    pg=sorted(Path(os.environ['ProgramFiles'],'PostgreSQL').glob('*/bin/pg_ctl.exe'))[-1].parent
    OUT.mkdir(parents=True)
    print('Results:',OUT,flush=True)
    info=dict(start=datetime.now().astimezone().isoformat(),os=platform.platform(),cpu=platform.processor(),
              threads=os.cpu_count(),go=sp.check_output(['go','version'],text=True).strip(),
              postgres=sp.check_output([pg/'postgres.exe','--version'],text=True).strip(),
              users=50,articles=5000,sections=50,queries=QUERIES,shared_buffers_MB=64,
              method='Local mixed HTTP, 2 warmup pairs per client, 3 runs of 20 pairs per client. Run 4: 19 HTTP clients and one Edge browser. Nearest rank percentiles on valid responses.')
    dbport=port()
    http_port=port()
    while dbport==http_port:http_port=port()
    base=f'http://{HOST}:{http_port}'
    with tempfile.TemporaryDirectory(prefix='kb-load-') as tmp:
        root=Path(tmp)
        db=root/'db'
        exe=root/'server.exe'
        env={k:v for k,v in os.environ.items() if not k.startswith(('PG','KB_'))}
        env.update(PGPASSWORD=secret,PGCLIENTENCODING='UTF8',KB_ADMIN_PASSWORD=secret,KB_LOCAL_HTTP='1',
                   ADDR=f'{HOST}:{http_port}',GIN_MODE='release',KB_FILES=str(root/'files'),
                   DATABASE_URL=f'postgres://kb:{secret}@{HOST}:{dbport}/postgres?sslmode=disable')
        def run(*args,data=None):
            if args[0]==pg/'pg_ctl.exe':
                sp.run(args,env=env,cwd=ROOT,stdin=sp.DEVNULL,stdout=sp.DEVNULL,check=True)
                return
            res=sp.run(args,env=env,cwd=ROOT,input=data,stdout=sp.PIPE,check=True)
            return res.stdout.decode('utf8','replace').strip()
        def sql(text):
            return run(pg/'psql.exe','-XAt','-v','ON_ERROR_STOP=1','-h',HOST,'-p',str(dbport),'-U','kb','-d','postgres',data=text.encode())
        print('Building application and preparing isolated PostgreSQL...',flush=True)
        run('go','build','-o',exe,'./cmd/server')
        pwfile=root/'password'
        pwfile.write_text(secret+'\n',encoding='ascii')
        run(pg/'initdb.exe','-D',db,'-U','kb','-A','scram-sha-256','--pwfile='+str(pwfile),'--locale=C','-E','UTF8')
        pwfile.unlink()
        ctl=[pg/'pg_ctl.exe','-D',db,'-w']
        run(*ctl,'start','-l',root/'pg.log','-o',f'-h {HOST} -p {dbport} -c shared_buffers=64MB -c max_connections=60')
        try:
            with (root/'app.log').open('wb') as log, sp.Popen([exe],env=env,cwd=ROOT,stdout=log,stderr=log) as app:
                try:
                    for _ in range(200):
                        if app.poll() is not None:raise RuntimeError('Test server exited')
                        try:
                            with socket.create_connection((HOST,http_port),timeout=.2):break
                        except OSError:time.sleep(.1)
                    else:raise RuntimeError('Startup timeout')
                    seed(sql)
                    cookies=[login(i) for i in range(1,21)]
                    measure()
                    if '--http-only' not in sys.argv:browser_probe()
                finally:
                    if app.poll() is None:app.terminate()
        finally:
            run(*ctl,'stop','-m','fast')
    write_protocol(OUT)
    print('Finished:',OUT,flush=True)
    if not all(r['passed'] for r in summary):print('Some limits exceeded. See summary.csv.')

def write_protocol(folder):
    report=json.loads((folder/'report.json').read_text(encoding='utf8'))
    env=report['environment']
    lines=['Нагрузочное тестирование корпоративной базы знаний',env['start'],
           env['os'],env['go'],env['postgres'],'Edge '+env.get('browser','не запускался'),
           'Локальный стенд. Клиенты, приложение и PostgreSQL работают на одном компьютере.',
           '50 учётных записей, 50 разделов, 5000 синтетических статей без вложений.',
           'Каждый клиент входит под своей учётной записью читателя.',
           'Вход и прогрев исключены из замеров. Между запросами нет искусственных пауз.',
           'Каждый уровень нагрузки проходит три серии по 20 пар запросов на клиента.',
           'Серия 4 измеряет открытие 30 статей в Edge при работе ещё 19 HTTP-клиентов.',
           'В браузере учитываются загрузка страницы, появление дерева, ответ списка вложений и два кадра отрисовки.',
           'Поиск измеряется до получения HTML. Порог 1000 мс для 95 % запросов.',
           'Для статьи принят строгий предел 500 мс на каждое открытие.',
           'Перцентили рассчитаны по корректным ответам. Ошибки и превышения указаны отдельно.',
           'Запросы: '+', '.join(env['queries']),'',
           'Клиенты | Серия | Операция | Число | Ошибки | Медиана, мс | P95, мс | Максимум, мс | Сверх лимита']
    names={'article':'Статья HTTP','search':'Поиск HTTP','browser':'Статья Edge'}
    for r in report['results']:
        lines.append(' | '.join(map(str,[r['clients'],r['run'],names[r['operation']],r['requests'],
                  r['errors'],r['p50_ms'],r['p95_ms'],r['max_ms'],r['over_ms_limit']])))
    lines.append('')
    for op,name in names.items():
        group=[r for r in report['results'] if r['operation']==op]
        status='нет данных' if not group else ('норматив выполнен' if all(r['passed'] for r in group) else 'норматив не выполнен')
        lines.append(name+' — '+status)
    (folder/'Протокол.txt').write_text('\n'.join(lines)+'\n',encoding='utf-8-sig')

if __name__=='__main__':main()
