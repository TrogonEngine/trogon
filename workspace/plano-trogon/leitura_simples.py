from pathlib import Path
from html import escape
import json,base64,re
root=Path(__file__).resolve().parent
tasks=[json.loads(line) for f in sorted((root/'dados').glob('*.jsonl')) for line in f.read_text().splitlines()]
first=['E01','E02','E03','R01','R02','R08','R09']
def area(t):
    return 'Primeiros passos' if t['id'] in first else t['area']
def key(a):
    if a=='Primeiros passos':return (0,0)
    if a=='M11':return (1,0)
    if re.fullmatch('M[0-9]+',a):return (2,int(a[1:]))
    return (3,a)
areas=sorted(set(map(area,tasks)),key=key)
intro=(root/'RESUMO.txt').read_text().strip().split('\n\n')
sound=base64.b64encode((root/'RESUMO.mp3').read_bytes()).decode()
text=['\n\n'.join(intro)]
out=['''<!doctype html><html lang="pt-BR"><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><title>Trogon em letras grandes</title>
<style>
:root{color-scheme:light dark;font-size:23px}body{font:1rem/1.65 system-ui,sans-serif;background:#fff;color:#122222;margin:0 auto;padding:1rem;max-width:54ch;overflow-wrap:anywhere}
h1,h2,h3{line-height:1.2}h1{font-size:1.65rem}h2{font-size:1.35rem}h3{font-size:1.12rem}
button,input{font:inherit;border:2px solid currentColor;border-radius:.35rem;padding:.25rem .45rem;max-width:100%;box-sizing:border-box}button{cursor:pointer;background:#004b41;color:white}a{color:#004b41;text-underline-offset:.2em}audio,input{display:block;width:100%;margin:.6rem 0}summary{font-weight:bold;cursor:pointer;padding:.7rem 0}details{border-top:2px solid #98a8a7}article{padding:1em 0;border-top:1px solid #98a8a7}nav{display:flex;gap:.5rem;flex-wrap:wrap}p{margin:.8rem 0}b{display:block}button:focus-visible,summary:focus-visible,a:focus-visible,input:focus-visible{outline:4px solid #d06015;outline-offset:3px}
@media(prefers-color-scheme:dark){body{background:#111d20;color:white}a{color:#afffdd}}
</style><main id="inicio"><nav aria-label="Tamanho da letra"><button onclick="size(-2)" aria-label="Diminuir letra">A−</button><button onclick="size(2)" aria-label="Aumentar letra">A+</button><a href="#tarefas">Ir às tarefas</a></nav>''']
out+=['<h1>'+escape(intro[0])+'</h1><label for="som">Ouvir o resumo em português</label><audio id="som" controls preload="none" src="data:audio/mpeg;base64,'+sound+'"></audio>']
out+=['<p>'+escape(x)+'</p>' for x in intro[1:]]
out+=['<h2 id="tarefas">Tarefas por área</h2><p>Abra um grupo para ler. As sete prioridades aparecem primeiro. A busca também encontra essas tarefas pela área original.</p><label for="busca">Buscar uma tarefa</label><input type="search" id="busca" placeholder="Ex. M11 ou iluminação"><p role="status" id="total">'+str(len(tasks))+' tarefas</p>']
for a in areas:
    rows=sorted([t for t in tasks if area(t)==a],key=lambda t:(t['prioridade'],t['id']))
    text.append(a.upper())
    out.append('<details><summary>'+escape(a)+' ('+str(len(rows))+')</summary>')
    for t in rows:
        title=t['id']+' · '+t['titulo']
        info=t['area']+' · '+t['estado']+' · '+t['prioridade']
        lines=[('O que já existe',t['hoje']),('O que fazer',t['fazer']),('Como conferir',t['aceite']),('Depende de',', '.join(t['dep']) or 'Nenhuma tarefa anterior registrada')]
        text.append(title+'\n'+info+'\n\n'+'\n\n'.join(k+'\n'+v for k,v in lines))
        out.append('<article id="'+t['id']+'"><h3>'+escape(title)+'</h3><p>'+escape(info)+'</p>'+''.join('<p><b>'+k+'</b>'+escape(v)+'</p>' for k,v in lines)+'<a href="#tarefas">Voltar à busca</a></article>')
    out.append('</details>')
out.append('''<a href="#inicio">Voltar ao início</a></main><script>
let n=23;function size(step){n=Math.min(42,Math.max(18,n+step));document.documentElement.style.fontSize=n+'px'}
const norm=s=>s.normalize('NFD').replace(/[\\u0300-\\u036f]/g,'').toLowerCase();
const groups=[...document.querySelectorAll('details')].map(d=>[d,[...d.querySelectorAll('article')].map(el=>[el,norm(el.textContent)])]);
document.getElementById('busca').oninput=e=>{let q=norm(e.target.value.trim()),count=0;for(let [d,rows] of groups){let found=0;for(let [el,s] of rows){el.hidden=/^m[0-9]+$/.test(q)?norm(el.querySelector('p').textContent).split(' · ')[0]!==q:/^[erabwl][0-9]{2}$/.test(q)?el.id.toLowerCase()!==q:!s.includes(q);if(!el.hidden)found++}d.hidden=!found;d.open=!!q&&found>0;count+=found;const sum=d.querySelector('summary');sum.textContent=sum.textContent.replace(/\\(\\d+\\)$/,'('+found+')')}document.getElementById('total').textContent=count+(count===1?' tarefa':' tarefas')};
</script></html>''')
(root/'LER.html').write_text('\n'.join(out))
(root/'LER.txt').write_text('\n\n\n'.join(text)+'\n')
