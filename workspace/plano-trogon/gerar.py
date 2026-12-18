"""Gera os anexos do plano a partir do checkout e dos dados, sem rede."""
from pathlib import Path
from graphlib import TopologicalSorter
from collections import Counter
from markdown_it import MarkdownIt
import re, json, csv, sys

P = Path(__file__).resolve().parent
ROOT = P.parent
OUT = {}
def read(name):
    return (P / name).read_text(encoding="utf-8")
def require(ok, why):
    if not ok:
        raise ValueError(why)
def mdlink(code):
    return f'[{code}](CATALOGO.md#{code.lower()})'
def listlinks(keys):
    return ' · '.join(map(mdlink,keys)) or '—'
def mapping(file):
    rows = {}
    for line in read('dados/'+file+'.txt').splitlines():
        left,title = line.split('|')
        k,*ids = left.split()
        require(ids and k not in rows and set(ids)<=tasks.keys(),line)
        rows[k]=(title,ids)
    return rows

tasks={}
required=set('id area titulo estado prioridade porte dono dep base hoje fazer aceite'.split())
for f in sorted((P/'dados').glob('*.jsonl')):
    for line in f.read_text(encoding='utf-8').splitlines():
        t=json.loads(line)
        k=t['id']
        require(re.fullmatch('[A-Z][0-9]{2}',k) and k not in tasks, k)
        require(required<=set(t) and all(t[a].strip() for a in required-{'dep'}),k)
        require(t['estado'] in ['Validar','Parcial','Investigar','Proposta','Integrar'],k)
        require(t['prioridade'] in ['P0','P1','P2','P3'] and t['porte'] in ['P','M','G','X'],k)
        require((ROOT/t['base']).exists(),t['base'])
        require(len(t['dep'])==len(set(t['dep'])), k)
        tasks[k] = dict(t,origem=[],libera=[])
require(len({d['titulo'] for d in tasks.values()})==len(tasks),'Título repetido')
for k,t in tasks.items():
    for prev in t['dep']:
        tasks[prev]['libera'].append(k)
order=list(TopologicalSorter({k:d['dep'] for k,d in tasks.items()}).static_order())
for k in order:
    t=tasks[k]
    t['nivel']=max([tasks[d]['nivel']+1 for d in t['dep']] or [0])

prefix='../m13-m16/trogon/docs/'
road=mapping('mapa')
up=mapping('upstream')
trace=['# Rastreabilidade do plano','',
       '[Plano](PLANO.md) · [Catálogo](CATALOGO.md) · [Painel](index.html)','',
       'A ligação indica onde investigar e como provar o resultado. O critério da linha original continua valendo integralmente. Uma tarefa pode contribuir para mais de um resultado. Os pré-requisitos abaixo são os da fonte. No catálogo as dependências indicam a ordem técnica das atividades propostas.','','## Fila do SDK','',
       '| Origem | Resultado exigido | Módulo | Pré-requisitos originais | Tarefas |',
       '|---|---|---|---|---|']
def source(name):
    return enumerate(read(prefix+name).splitlines(),1)
def mark(k,ids):
    for i in ids:
        tasks[i]['origem'].append(k)
pattern=r'[A-Z0-9]+-\d\d'
seen={}
for n,l in source('roadmap.md'):
    if l.startswith('| ') and '**' in l:
        key,owner,_,deps=[c.strip() for c in l.split('|')[1:5]]
        k=re.search(pattern,key)[0]
        require(k not in seen,k)
        seen[k]=re.findall(pattern,deps)
        owner=owner.split(']')[0].strip('['+chr(96))
        title,ids=road[k]
        mark(k,ids)
        trace.append(f'| [{k}]({prefix}roadmap.md#L{n}) | {title} | {owner} | {deps} | {listlinks(ids)} |')
require(seen.keys()==road.keys() and len(seen)==58,'Conferir a fila do SDK')
require(set(TopologicalSorter(seen).static_order())==set(road),'Referência ausente')
trace+=['','## Dependências externas','',
        'A [lista de mudanças]('+prefix+'blueprint/13-roadmap.md) reúne necessidades por biblioteca. O [calendário local]('+prefix+'upstream/README.md) detalha usos separados de algumas delas. As datas são referências provisórias de necessidade. Acompanhar todas em '+mdlink('B33')+'. Uma correção encerrada na origem ainda pede conferência da versão que o jogo consome.','',
        '| Calendário | Objetivo | Pacote | Situação registrada | Data indicada | Tarefas relacionadas |','|---|---|---|---|---|---|']
labels={'done':'Concluído na agenda','planned':'Planejado','carried':'Mantido no fork','filed':'Enviado','deferred':'Adiado','draft':'Rascunho'}
blue=set()
for n,l in source('blueprint/13-roadmap.md'):
    if l.startswith('| U'):
        blue.update(l.split('|')[1].strip().split(', '))
require(blue==set(up),'IDs do blueprint')
cal={}
for n,l in source('upstream/README.md'):
    if not l.startswith('| U'):continue
    k,pkg,state,date=[v.strip() for v in l.split('|')[1:5]]
    title,ids=up[k.split('-')[0]]
    require(k not in cal,k)
    cal[k]=state
    mark(k,ids)
    trace.append(f'| [{k}]({prefix}upstream/README.md#L{n}) | {title} | {pkg.replace("Later","Futuro")} | {labels[state]} | {date} | {listlinks(ids)} |')
require({i.split('-')[0] for i in cal}==blue,'Agenda sem correspondência')
legacy=mapping('historico')
archive='../migration/god3-final/docs/blueprint/13-roadmap.md'
historic={}
for n,line in enumerate(read(archive).splitlines(),1):
    if re.match(r'^\| M[3-7][ab]?\.\d+ \|',line):
        historic[line.split('|')[1].strip()]=n
require(historic.keys()==legacy.keys(),'Pacote histórico sem vínculo')
trace+=['','## Memória técnica de M3 a M7','',
        'Usar como índice para reavaliar decisões. A fonte é histórica. Os prazos e nomes antigos de plugins não foram adotados. O vínculo mostra a tarefa mais próxima para conferir o escopo original, inclusive detalhes que não viraram requisito atual. M3.1 e M3-01 pertencem a listas distintas.','','| Pacote histórico | Tema a conferir | Onde revisar |','|---|---|---|']
for k,(name,ids) in legacy.items():
    mark(k,ids)
    trace.append(f'| [{k}]({archive}#L{historic[k]}) | {name} | {listlinks(ids)} |')
OUT['RASTREABILIDADE.md']='\n'.join(trace)+'\n'
records=sorted(tasks.values(),key=lambda t:(t['prioridade'],t['nivel'],t['id']))
def pathlink(t):
    return '[§'+t['base']+'§](../'+t['base']+')'
md=['# Catálogo de entregas','',
    '[Plano](PLANO.md) · [Rastreabilidade](RASTREABILIDADE.md) · [Painel](index.html)','',
    'Cada item é uma hipótese de trabalho ou uma verificação pendente. Os caminhos são pontos de partida no checkout. Conferir a versão efetiva do módulo com E01 antes de editar. A indicação de equipe é uma proposta. A coluna de origem associa atividades à fila local, sem transformar ideias novas em compromissos.','']
areas=sorted(set(t['area'] for t in records),key=lambda a:(0,int(a[1:])) if re.fullmatch(r'M\d+',a) else (1,a))
for i,a in enumerate(areas):
    md.append(f'- [{a}](#area{i}) · '+str(sum(t['area']==a for t in records)))
for i,a in enumerate(areas):
    md+=['',f'<a id="area{i}"></a>',f'## {a}','']
    for k,t in sorted(tasks.items()):
        if t['area']!=a:continue
        info=' · '.join(filter(None,[t.get('grupo'),t['prioridade'],t['estado'],'Porte '+t['porte'],t['dono']]))
        md+=[f'<a id="{k.lower()}"></a>',f'### {k} · '+t['titulo'],'',info,'',
             '**Ponto de partida**  '+t['hoje']+'  ',pathlink(t),'',
             '**Trabalho**  '+t['fazer'],'','**Aceite**  '+t['aceite'],'',
             '**Depende de**  '+listlinks(t['dep'])+'  ','**Libera diretamente**  '+listlinks(t['libera'])+'  ',
             '**Referências na matriz**  '+(', '.join(t['origem']) or 'Extensão do plano')+'  ',f'[Abrir no painel](index.html#{k}) · [Índice](#area0)','']
OUT['CATALOGO.md']='\n'.join(md).replace("§",chr(96))
import io
f=io.StringIO(newline='')
w=csv.writer(f,delimiter=';')
cols='id area grupo titulo prioridade estado porte dono dep libera origem nivel base hoje fazer aceite'.split()
w.writerow('ID|Área|Grupo|Título|Prioridade|Situação|Porte|Equipe sugerida|Depende de|Libera|Referências|Nível técnico|Caminho|Ponto de partida|Trabalho|Critério de aceite'.split('|'))
for t in records:
    w.writerow([', '.join(t[c]) if isinstance(t.get(c),list) else t.get(c,'') for c in cols])
OUT['backlog.csv']='\ufeff'+f.getvalue()
template=read('painel.html.in')
require(template.count('__DADOS__')==1,'Template')
OUT['index.html']=template.replace('__DADOS__',json.dumps(records,ensure_ascii=False).replace('<',r'\u003c'))
def html_page(name, body):
    nav=[]
    def heading(m):
        anchor='sec-'+str(len(nav)+1)
        nav.append(f'<a href="#{anchor}">{m[1]}</a>')
        return f'<h2 id="{anchor}">{m[1]}</h2>'
    page=MarkdownIt("commonmark",{"html":True}).enable("table").render(body)
    page=re.sub(r'<h2>(.*?)</h2>',heading,page)
    page=page.replace('<table>','<div class="scroll"><table>').replace('</table>','</table></div>')
    page=page.replace('[ ] ', '☐ ')
    for doc in ['PLANO','CATALOGO','RASTREABILIDADE']:
        page=page.replace(f'href="{doc}.md',f'href="{doc}.html')
    return read('leitura.html.in').replace('__TITLE__',name).replace('__TOC__',''.join(nav)).replace('__ARTICLE__',page)

for name, title in [('PLANO','Plano de engenharia'),('CATALOGO','Catálogo'),('RASTREABILIDADE','Matriz')]:
    body=OUT.get(name+'.md') or read(name+'.md')
    OUT[name+'.html']=html_page(title,body)
    for target in re.findall(r'\]\(([^)]+)\)',body):
        path,_,frag=target.partition('#')
        if path.startswith('https://'):continue
        require(not path or path in OUT or (P/path).exists(),target)
        if path=='CATALOGO.md' or (not path and name=='CATALOGO'):
            require(f'id="{frag}"' in OUT['CATALOGO.md'] or not frag,target)
        if path=='index.html' and frag:
            require(frag in tasks,target)
for file,body in OUT.items():
    if '--check' in sys.argv:
        require((P/file).read_bytes()==body.encode('utf-8'),'Desatualizado '+file)
    else:
        (P/file).write_bytes(body.encode('utf-8'))
print(len(tasks),'tarefas,',len(areas),'áreas,',len(road),'resultados,',len(blue),'IDs externos,',len(cal),'linhas de calendário.')
for field in ['estado','prioridade','porte','nivel']:
    print(field,dict(Counter(t[field] for t in records)))
print('Agenda',dict(Counter(cal.values())))
