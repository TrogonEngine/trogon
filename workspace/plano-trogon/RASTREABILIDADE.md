# Rastreabilidade do plano

[Plano](PLANO.md) · [Catálogo](CATALOGO.md) · [Painel](index.html)

A ligação indica onde investigar e como provar o resultado. O critério da linha original continua valendo integralmente. Uma tarefa pode contribuir para mais de um resultado. Os pré-requisitos abaixo são os da fonte. No catálogo as dependências indicam a ordem técnica das atividades propostas.

## Fila do SDK

| Origem | Resultado exigido | Módulo | Pré-requisitos originais | Tarefas |
|---|---|---|---|---|
| [M3-01](../m13-m16/trogon/docs/roadmap.md#L19) | Reproduzir o primeiro desvio a partir do projeto de exemplo | waterworks | — | [W01](CATALOGO.md#w01) |
| [M3-02](../m13-m16/trogon/docs/roadmap.md#L20) | Medir entrada até apresentação nas três salas | render | — | [R03](CATALOGO.md#r03) · [R02](CATALOGO.md#r02) |
| [M3-03](../m13-m16/trogon/docs/roadmap.md#L21) | Reproduzir isoladamente a falha de posicionamento | physics | — | [W02](CATALOGO.md#w02) |
| [M3-04](../m13-m16/trogon/docs/roadmap.md#L22) | Recuperar o áudio físico ao trocar de dispositivo | waterworks | — | [W34](CATALOGO.md#w34) |
| [M3-05](../m13-m16/trogon/docs/roadmap.md#L23) | Reconciliar o teste de 64 personagens com a capacidade real | animation | — | [B06](CATALOGO.md#b06) |
| [M3-06](../m13-m16/trogon/docs/roadmap.md#L24) | Explicar o bloqueio da patrulha após a mudança da porta | navigation | — | [W27](CATALOGO.md#w27) |
| [M3-07](../m13-m16/trogon/docs/roadmap.md#L25) | Repetir uma falha noturna a partir de um relatório | trogon | — | [W03](CATALOGO.md#w03) · [W08](CATALOGO.md#w08) |
| [M4-01](../m13-m16/trogon/docs/roadmap.md#L31) | Conciliar mudanças e preservar os dois candidatos em conflito | core | — | [B01](CATALOGO.md#b01) |
| [M4-02](../m13-m16/trogon/docs/roadmap.md#L32) | Recuperar edições não salvas em várias salas | editor | M4-01 | [B02](CATALOGO.md#b02) |
| [M4-03](../m13-m16/trogon/docs/roadmap.md#L33) | Cancelar e repetir a importação em segundo plano | assets | — | [B03](CATALOGO.md#b03) |
| [M4-04](../m13-m16/trogon/docs/roadmap.md#L34) | Isolar a prévia do documento em edição | editor | M4-02, M4-03 | [B04](CATALOGO.md#b04) |
| [M4-05](../m13-m16/trogon/docs/roadmap.md#L35) | Concluir as salas 4 a 6 no Studio e conferir a repetição | waterworks | M4-04 | [W04](CATALOGO.md#w04) |
| [M4-06](../m13-m16/trogon/docs/roadmap.md#L36) | Separar composição de texto e atalhos | editor | — | [B05](CATALOGO.md#b05) · [B29](CATALOGO.md#b29) |
| [M8-01](../m13-m16/trogon/docs/roadmap.md#L48) | Atravessar terrenos contíguos com personagem e corpo rígido sem reconstruir a fase | physics | — | [W40](CATALOGO.md#w40) · [W24](CATALOGO.md#w24) |
| [M8-02](../m13-m16/trogon/docs/roadmap.md#L49) | Reproduzir o conjunto de terrenos carregados depois de restaurar | worlds | M8-01 | [W40](CATALOGO.md#w40) · [W18](CATALOGO.md#w18) |
| [M8-03](../m13-m16/trogon/docs/roadmap.md#L50) | Trocar detalhe do terreno sem abrir frestas | worlds | M8-02 | [B07](CATALOGO.md#b07) |
| [M8-04](../m13-m16/trogon/docs/roadmap.md#L51) | Respeitar a altura de degrau e alcançar todos os marcos | navigation | — | [W40](CATALOGO.md#w40) · [B13](CATALOGO.md#b13) |
| [M8-05](../m13-m16/trogon/docs/roadmap.md#L52) | Alterar semente ou alcance no inspetor e desfazer | editor | M8-03 | [B08](CATALOGO.md#b08) |
| [M8-06](../m13-m16/trogon/docs/roadmap.md#L53) | Igualar os hashes do passeio sem janela, em janela e após restauração | trogon | M8-03, M8-04 | [W40](CATALOGO.md#w40) · [B07](CATALOGO.md#b07) |
| [M9-01](../m13-m16/trogon/docs/roadmap.md#L63) | Instanciar partes e pesos de um personagem reproduzível | characters | — | [B18](CATALOGO.md#b18) |
| [M9-02](../m13-m16/trogon/docs/roadmap.md#L64) | Assentar os pés sem modificar o corpo físico | animation | M8-01, M9-01 | [B19](CATALOGO.md#b19) · [A24](CATALOGO.md#a24) |
| [M9-03](../m13-m16/trogon/docs/roadmap.md#L65) | Escalonar juntas, triângulos e atualizações com distância | render | M9-01 | [R66](CATALOGO.md#r66) · [B06](CATALOGO.md#b06) |
| [M9-04](../m13-m16/trogon/docs/roadmap.md#L66) | Chegar aos destinos com cem agentes na rede de navegação | navigation | M8-04 | [W29](CATALOGO.md#w29) · [B20](CATALOGO.md#b20) |
| [M9-05](../m13-m16/trogon/docs/roadmap.md#L67) | Transferir pose para o corpo articulado e retomar a animação | physics | M8-01, M9-01 | [W26](CATALOGO.md#w26) |
| [M9-06](../m13-m16/trogon/docs/roadmap.md#L68) | Revisar a fala e o movimento na multidão de cem pessoas | trogon | M9-02, M9-03, M9-04 | [B20](CATALOGO.md#b20) · [W38](CATALOGO.md#w38) |
| [M10-01](../m13-m16/trogon/docs/roadmap.md#L97) | Comparar os estados por tick entre arquiteturas | trogon | — | [E14](CATALOGO.md#e14) · [E18](CATALOGO.md#e18) |
| [M10-02](../m13-m16/trogon/docs/roadmap.md#L98) | Transportar comandos autenticados e cifrados com falhas de rede | netcode | — | [B22](CATALOGO.md#b22) · [E20](CATALOGO.md#e20) |
| [M10-03](../m13-m16/trogon/docs/roadmap.md#L99) | Medir previsão, correção e repetição de passos | netcode | M10-01, M10-02 | [B23](CATALOGO.md#b23) · [E17](CATALOGO.md#e17) |
| [M10-04](../m13-m16/trogon/docs/roadmap.md#L100) | Entrar tarde e retomar a sessão com verificação de sincronismo | netcode | M10-03 | [E15](CATALOGO.md#e15) · [E16](CATALOGO.md#e16) · [E18](CATALOGO.md#e18) |
| [M10-05](../m13-m16/trogon/docs/roadmap.md#L101) | Convergir entre arquiteturas com atraso de 100 ms e perda de 5% | trogon | M8-06, M10-04 | [B24](CATALOGO.md#b24) · [E15](CATALOGO.md#e15) |
| [LAB-01](../m13-m16/trogon/docs/roadmap.md#L120) | Reutilizar um cenário em outro projeto | playtest | — | [W05](CATALOGO.md#w05) |
| [LAB-02](../m13-m16/trogon/docs/roadmap.md#L121) | Localizar a primeira mudança antes do objetivo falhar | editor | LAB-01 | [W06](CATALOGO.md#w06) |
| [LAB-03](../m13-m16/trogon/docs/roadmap.md#L122) | Inspecionar sugestões de Codex e Claude Code sem execução automática | agents | LAB-01 | [W07](CATALOGO.md#w07) |
| [LAB-04](../m13-m16/trogon/docs/roadmap.md#L123) | Comparar propostas concorrentes em cena alterada | agents | M4-01, LAB-03 | [W39](CATALOGO.md#w39) · [B01](CATALOGO.md#b01) |
| [LAB-05](../m13-m16/trogon/docs/roadmap.md#L124) | Exportar regressão reproduzível e sem dados privados | playtest | LAB-02, M3-07 | [W08](CATALOGO.md#w08) |
| [NEXT-01](../m13-m16/trogon/docs/roadmap.md#L130) | Medir continuidade da fonte com o ouvinte em movimento | audio3d | — | [W35](CATALOGO.md#w35) |
| [NEXT-02](../m13-m16/trogon/docs/roadmap.md#L131) | Executar 2D ao lado de 3D com projeções isoladas | render | — | [A06](CATALOGO.md#a06) · [A12](CATALOGO.md#a12) |
| [NEXT-03](../m13-m16/trogon/docs/roadmap.md#L132) | Editar, salvar, jogar e desfazer o mapa 2D | editor | NEXT-02, M4-04 | [A08](CATALOGO.md#a08) · [A09](CATALOGO.md#a09) · [A12](CATALOGO.md#a12) |
| [NEXT-04](../m13-m16/trogon/docs/roadmap.md#L133) | Reproduzir os bytes do pacote em dois caminhos limpos | assets | M4-03 | [E08](CATALOGO.md#e08) · [E11](CATALOGO.md#e11) |
| [NEXT-05](../m13-m16/trogon/docs/roadmap.md#L134) | Atualizar dois consumidores e restaurar a versão anterior | trogon | LAB-01 | [E05](CATALOGO.md#e05) |
| [NEXT-06](../m13-m16/trogon/docs/roadmap.md#L135) | Conferir a distribuição do SDK Linux em máquina limpa | trogon | NEXT-05 | [E12](CATALOGO.md#e12) |
| [NEXT-07](../m13-m16/trogon/docs/roadmap.md#L136) | Vincular cada declaração de suporte a uma evidência | trogon | — | [E27](CATALOGO.md#e27) |
| [PROCEDURAL-01](../m13-m16/trogon/docs/roadmap.md#L144) | Reutilizar nós espaciais tipados e rejeitar ciclos | procedural | — | [B09](CATALOGO.md#b09) |
| [PROCEDURAL-02](../m13-m16/trogon/docs/roadmap.md#L145) | Regenerar só a região dependente sem deixar trabalho parcial | procedural | PROCEDURAL-01 | [W16](CATALOGO.md#w16) |
| [PROCEDURAL-03](../m13-m16/trogon/docs/roadmap.md#L146) | Investigar um ramo ao lado da vista e desfazer a geração | editor | PROCEDURAL-01, M4-04 | [B10](CATALOGO.md#b10) · [W15](CATALOGO.md#w15) |
| [PROCEDURAL-04](../m13-m16/trogon/docs/roadmap.md#L147) | Comparar edição proposta com sementes fixas | agents | PROCEDURAL-02, PROCEDURAL-03, LAB-03 | [B11](CATALOGO.md#b11) |
| [WORLDS-01](../m13-m16/trogon/docs/roadmap.md#L155) | Gerar terreno e biomas sem costuras | worlds | PROCEDURAL-02 | [B12](CATALOGO.md#b12) · [B07](CATALOGO.md#b07) |
| [WORLDS-02](../m13-m16/trogon/docs/roadmap.md#L156) | Alcançar marcos por estradas em cem sementes | worlds | WORLDS-01, LAB-01 | [B13](CATALOGO.md#b13) |
| [WORLDS-03](../m13-m16/trogon/docs/roadmap.md#L157) | Publicar apenas interiores com objetivo solucionável | worlds | PROCEDURAL-01, LAB-01 | [B14](CATALOGO.md#b14) |
| [WORLDS-04](../m13-m16/trogon/docs/roadmap.md#L158) | Conservar a sala travada no mesmo percurso em 2D e 3D | editor | WORLDS-03, PROCEDURAL-03, NEXT-03 | [B15](CATALOGO.md#b15) |
| [GAMEUI-01](../m13-m16/trogon/docs/roadmap.md#L166) | Dispor componentes do jogo sem o editor | gameui | — | [B16](CATALOGO.md#b16) |
| [GAMEUI-02](../m13-m16/trogon/docs/roadmap.md#L167) | Criar vida e inventário no canvas e testar proporções de tela | editor | GAMEUI-01, M4-04 | [A35](CATALOGO.md#a35) · [A36](CATALOGO.md#a36) |
| [GAMEUI-03](../m13-m16/trogon/docs/roadmap.md#L168) | Animar, navegar e restaurar foco sem vazar ações | gameui | GAMEUI-02 | [B17](CATALOGO.md#b17) · [A36](CATALOGO.md#a36) |
| [GAMEUI-04](../m13-m16/trogon/docs/roadmap.md#L169) | Acionar um painel 3D uma só vez e respeitar oclusão | render | GAMEUI-01 | [A37](CATALOGO.md#a37) |
| [CHARACTERS-01](../m13-m16/trogon/docs/roadmap.md#L177) | Reimportar peças com identidade e pose compatíveis | characters | — | [A15](CATALOGO.md#a15) · [B21](CATALOGO.md#b21) |
| [CHARACTERS-02](../m13-m16/trogon/docs/roadmap.md#L178) | Combinar corpo, olhos, face e fala com erro máximo de um quadro de animação | characters | CHARACTERS-01 | [A20](CATALOGO.md#a20) · [A21](CATALOGO.md#a21) · [W38](CATALOGO.md#w38) · [B18](CATALOGO.md#b18) |
| [CHARACTERS-03](../m13-m16/trogon/docs/roadmap.md#L179) | Medir GPU e revisar transições de aparência da multidão | render | CHARACTERS-01, M3-05 | [R66](CATALOGO.md#r66) · [B06](CATALOGO.md#b06) |
| [CHARACTERS-04](../m13-m16/trogon/docs/roadmap.md#L180) | Reabrir um personagem, ouvir o diálogo e desfazer a troca de peça | editor | CHARACTERS-02, CHARACTERS-03, M4-04 | [B21](CATALOGO.md#b21) · [A21](CATALOGO.md#a21) |

## Dependências externas

A [lista de mudanças](../m13-m16/trogon/docs/blueprint/13-roadmap.md) reúne necessidades por biblioteca. O [calendário local](../m13-m16/trogon/docs/upstream/README.md) detalha usos separados de algumas delas. As datas são referências provisórias de necessidade. Acompanhar todas em [B33](CATALOGO.md#b33). Uma correção encerrada na origem ainda pede conferência da versão que o jogo consome.

| Calendário | Objetivo | Pacote | Situação registrada | Data indicada | Tarefas relacionadas |
|---|---|---|---|---|---|
| [U0](../m13-m16/trogon/docs/upstream/README.md#L17) | Versão de UI compatível com os módulos fixados | M3.1 | Concluído na agenda | 2026-12-14 | [E03](CATALOGO.md#e03) |
| [U19](../m13-m16/trogon/docs/upstream/README.md#L18) | Rótulo da tecla conforme layout ativo | M3.2 | Mantido no fork | 2026-12-21 | [B05](CATALOGO.md#b05) · [B31](CATALOGO.md#b31) |
| [U24](../m13-m16/trogon/docs/upstream/README.md#L19) | Alternativa à captura de ponteiro recusada | M3.2 | Concluído na agenda | 2026-12-21 | [B32](CATALOGO.md#b32) |
| [U8](../m13-m16/trogon/docs/upstream/README.md#L20) | Medição pelo mesmo modelador de glifos do desenho | M3.9 | Enviado | 2027-01-11 | [B29](CATALOGO.md#b29) |
| [U1](../m13-m16/trogon/docs/upstream/README.md#L21) | Composição no quadro do programa hospedeiro | M3.10 | Mantido no fork | 2027-01-18 | [R12](CATALOGO.md#r12) |
| [U2](../m13-m16/trogon/docs/upstream/README.md#L22) | Consumo de eventos e consulta de foco | M3.10 | Mantido no fork | 2027-01-18 | [B17](CATALOGO.md#b17) |
| [U3](../m13-m16/trogon/docs/upstream/README.md#L23) | Origem, escala e dimensão da vista GPU | M3.10 | Mantido no fork | 2027-01-18 | [B27](CATALOGO.md#b27) |
| [U5](../m13-m16/trogon/docs/upstream/README.md#L24) | Custo de leitura de tabelas e contornos de fontes | M3.10 | Concluído na agenda | 2027-01-18 | [E29](CATALOGO.md#e29) · [B29](CATALOGO.md#b29) |
| [U9](../m13-m16/trogon/docs/upstream/README.md#L25) | Quebra de linha a partir de métricas reais | M3.10 | Mantido no fork | 2027-01-18 | [B29](CATALOGO.md#b29) |
| [U10](../m13-m16/trogon/docs/upstream/README.md#L26) | Família tipográfica e fontes de reserva | M3.10 | Mantido no fork | 2027-01-18 | [B29](CATALOGO.md#b29) · [B30](CATALOGO.md#b30) |
| [U12](../m13-m16/trogon/docs/upstream/README.md#L27) | Navegação direcional, escopo e controle | M3.10 | Mantido no fork | 2027-01-18 | [B17](CATALOGO.md#b17) · [A36](CATALOGO.md#a36) |
| [U16](../m13-m16/trogon/docs/upstream/README.md#L28) | Relógio substituível em testes | M3.10 | Mantido no fork | 2027-01-18 | [W01](CATALOGO.md#w01) · [B17](CATALOGO.md#b17) |
| [U11a](../m13-m16/trogon/docs/upstream/README.md#L29) | Redimensionamento de painéis encaixados | M4a.4 | Mantido no fork | 2027-03-15 | [B27](CATALOGO.md#b27) |
| [U14a](../m13-m16/trogon/docs/upstream/README.md#L30) | Atalho de item de menu | M4a.4 | Planejado | 2027-03-15 | [B28](CATALOGO.md#b28) |
| [U6](../m13-m16/trogon/docs/upstream/README.md#L31) | Cache da árvore e navegação após expansão | M4a.6 | Planejado | 2027-03-29 | [A39](CATALOGO.md#a39) |
| [U19-editor](../m13-m16/trogon/docs/upstream/README.md#L32) | Rótulo da tecla conforme layout ativo | M4a.16 | Planejado | 2027-03-29 | [B05](CATALOGO.md#b05) · [B31](CATALOGO.md#b31) |
| [U20-restore](../m13-m16/trogon/docs/upstream/README.md#L33) | Monitores, restauração e tela cheia | M4a.16 | Planejado | 2027-03-29 | [B32](CATALOGO.md#b32) · [B27](CATALOGO.md#b27) |
| [U10-editor](../m13-m16/trogon/docs/upstream/README.md#L34) | Família tipográfica e fontes de reserva | M4a.16 | Planejado | 2027-03-29 | [B29](CATALOGO.md#b29) · [B30](CATALOGO.md#b30) |
| [U13a](../m13-m16/trogon/docs/upstream/README.md#L35) | Fim de arraste e confirmação | M4a.7 | Enviado | 2027-04-12 | [B28](CATALOGO.md#b28) |
| [U13b](../m13-m16/trogon/docs/upstream/README.md#L36) | Campo numérico | M4a.7 | Planejado | 2027-04-12 | [B28](CATALOGO.md#b28) |
| [U14b](../m13-m16/trogon/docs/upstream/README.md#L37) | Desfazer com foco no texto | M4a.7 | Mantido no fork | 2027-04-12 | [B05](CATALOGO.md#b05) |
| [U7a](../m13-m16/trogon/docs/upstream/README.md#L38) | Composição no campo de texto | M4a.7 | Mantido no fork | 2027-04-12 | [B05](CATALOGO.md#b05) |
| [U7b](../m13-m16/trogon/docs/upstream/README.md#L39) | Método de entrada no Wayland | M4a.7 | Mantido no fork | 2027-04-12 | [B05](CATALOGO.md#b05) · [E23](CATALOGO.md#e23) |
| [U15](../m13-m16/trogon/docs/upstream/README.md#L40) | Arrastar e soltar na janela | M4b.3 | Planejado | 2027-05-24 | [B28](CATALOGO.md#b28) |
| [U13c](../m13-m16/trogon/docs/upstream/README.md#L41) | Seletor de cor | M4b.3 | Planejado | 2027-05-24 | [B28](CATALOGO.md#b28) |
| [U11b](../m13-m16/trogon/docs/upstream/README.md#L42) | Persistência do espaço de trabalho | M4b.7 | Planejado | 2027-06-14 | [B27](CATALOGO.md#b27) |
| [U22](../m13-m16/trogon/docs/upstream/README.md#L43) | Orçamento e uso de memória gráfica | M4b.8 | Rascunho | 2027-07-05 | [R19](CATALOGO.md#r19) · [R66](CATALOGO.md#r66) |
| [U10-game](../m13-m16/trogon/docs/upstream/README.md#L44) | Família tipográfica e fontes de reserva | M6.4 | Planejado | 2027-09-06 | [B29](CATALOGO.md#b29) · [B30](CATALOGO.md#b30) |
| [U12-pad](../m13-m16/trogon/docs/upstream/README.md#L45) | Navegação direcional, escopo e controle | M6.5 | Planejado | 2027-09-13 | [B17](CATALOGO.md#b17) · [A36](CATALOGO.md#a36) |
| [U19-labels](../m13-m16/trogon/docs/upstream/README.md#L46) | Rótulo da tecla conforme layout ativo | M6.5 | Planejado | 2027-09-13 | [B05](CATALOGO.md#b05) · [B31](CATALOGO.md#b31) |
| [U20](../m13-m16/trogon/docs/upstream/README.md#L47) | Monitores, restauração e tela cheia | M6.8 | Planejado | 2027-09-13 | [B32](CATALOGO.md#b32) · [B27](CATALOGO.md#b27) |
| [U21](../m13-m16/trogon/docs/upstream/README.md#L48) | Modo de apresentação e taxa de atualização | M6.8 | Planejado | 2027-09-13 | [B32](CATALOGO.md#b32) · [R03](CATALOGO.md#r03) |
| [U23](../m13-m16/trogon/docs/upstream/README.md#L49) | Leitura e escrita do cache de pipelines | M6.7 | Planejado | 2027-09-27 | [R16](CATALOGO.md#r16) |
| [U5-fix](../m13-m16/trogon/docs/upstream/README.md#L50) | Custo de leitura de tabelas e contornos de fontes | M7.2 | Mantido no fork | 2027-10-25 | [E29](CATALOGO.md#e29) · [B29](CATALOGO.md#b29) |
| [U22-budget](../m13-m16/trogon/docs/upstream/README.md#L51) | Orçamento e uso de memória gráfica | M7.2 | Planejado | 2027-10-25 | [R19](CATALOGO.md#r19) · [R66](CATALOGO.md#r66) |
| [U7c](../m13-m16/trogon/docs/upstream/README.md#L52) | Composição XIM no X11 | Futuro | Adiado | - | [B05](CATALOGO.md#b05) · [E23](CATALOGO.md#e23) |
| [U11c](../m13-m16/trogon/docs/upstream/README.md#L53) | Encaixe por arraste | Futuro | Adiado | - | [B27](CATALOGO.md#b27) |
| [U18](../m13-m16/trogon/docs/upstream/README.md#L54) | Árvore acessível e adaptadores | Futuro | Adiado | - | [A38](CATALOGO.md#a38) · [A39](CATALOGO.md#a39) · [A40](CATALOGO.md#a40) · [A41](CATALOGO.md#a41) |

## Memória técnica de M3 a M7

Usar como índice para reavaliar decisões. A fonte é histórica. Os prazos e nomes antigos de plugins não foram adotados. O vínculo mostra a tarefa mais próxima para conferir o escopo original, inclusive detalhes que não viraram requisito atual. M3.1 e M3-01 pertencem a listas distintas.

| Pacote histórico | Tema a conferir | Onde revisar |
|---|---|---|
| [M3.1](../migration/god3-final/docs/blueprint/13-roadmap.md#L252) | Decisões e versões de dependências | [E03](CATALOGO.md#e03) · [B33](CATALOGO.md#b33) |
| [M3.2](../migration/god3-final/docs/blueprint/13-roadmap.md#L253) | Entrada, câmera e rotas | [B31](CATALOGO.md#b31) · [B32](CATALOGO.md#b32) · [W01](CATALOGO.md#w01) |
| [M3.3](../migration/god3-final/docs/blueprint/13-roadmap.md#L254) | Empurradores, sensores e consultas de interação | [B44](CATALOGO.md#b44) · [W22](CATALOGO.md#w22) |
| [M3.4](../migration/god3-final/docs/blueprint/13-roadmap.md#L255) | Scripts, trabalho assíncrono e retomada | [B43](CATALOGO.md#b43) · [W10](CATALOGO.md#w10) |
| [M3.5](../migration/god3-final/docs/blueprint/13-roadmap.md#L256) | Importação de pele e animação | [A15](CATALOGO.md#a15) · [A19](CATALOGO.md#a19) |
| [M3.6](../migration/god3-final/docs/blueprint/13-roadmap.md#L257) | Eventos e deformação na GPU | [B06](CATALOGO.md#b06) · [B18](CATALOGO.md#b18) |
| [M3.7](../migration/god3-final/docs/blueprint/13-roadmap.md#L258) | Navegação e resultados parciais | [W27](CATALOGO.md#w27) · [W28](CATALOGO.md#w28) |
| [M3.8](../migration/god3-final/docs/blueprint/13-roadmap.md#L259) | Áudio e oclusão entre salas | [W34](CATALOGO.md#w34) · [W36](CATALOGO.md#w36) |
| [M3.9](../migration/god3-final/docs/blueprint/13-roadmap.md#L260) | Composição e atlas de texto | [B29](CATALOGO.md#b29) |
| [M3.10](../migration/god3-final/docs/blueprint/13-roadmap.md#L262) | Integração de UI, entrada e desenho | [B16](CATALOGO.md#b16) · [B17](CATALOGO.md#b17) |
| [M3.11](../migration/god3-final/docs/blueprint/13-roadmap.md#L263) | Subcenas e transição por portas | [W19](CATALOGO.md#w19) · [B43](CATALOGO.md#b43) |
| [M3.12](../migration/god3-final/docs/blueprint/13-roadmap.md#L264) | Partículas de CPU e ordenação | [A31](CATALOGO.md#a31) · [R58](CATALOGO.md#r58) |
| [M3.13](../migration/god3-final/docs/blueprint/13-roadmap.md#L265) | Perfis gráficos e ambiente HDR | [B45](CATALOGO.md#b45) · [R65](CATALOGO.md#r65) |
| [M3.14](../migration/god3-final/docs/blueprint/13-roadmap.md#L271) | Percurso automático e ruído das medições | [R02](CATALOGO.md#r02) · [W01](CATALOGO.md#w01) · [B42](CATALOGO.md#b42) |
| [M3.15](../migration/god3-final/docs/blueprint/13-roadmap.md#L272) | Jogabilidade e salas iniciais | [W01](CATALOGO.md#w01) · [W02](CATALOGO.md#w02) |
| [M3.16](../migration/god3-final/docs/blueprint/13-roadmap.md#L251) | Estabilidade de materiais e pele | [B45](CATALOGO.md#b45) |
| [M3.17](../migration/god3-final/docs/blueprint/13-roadmap.md#L267) | Cenários e formato de reprodução | [W05](CATALOGO.md#w05) · [W08](CATALOGO.md#w08) |
| [M3.18](../migration/god3-final/docs/blueprint/13-roadmap.md#L266) | Persistência das configurações | [B47](CATALOGO.md#b47) |
| [M3.19](../migration/god3-final/docs/blueprint/13-roadmap.md#L261) | Textos e pluralização | [B30](CATALOGO.md#b30) |
| [M3.20](../migration/god3-final/docs/blueprint/13-roadmap.md#L273) | Primeiro teste externo | [B38](CATALOGO.md#b38) |
| [M3.21](../migration/god3-final/docs/blueprint/13-roadmap.md#L268) | Regras de arquivos e revisão local | [E07](CATALOGO.md#e07) · [E33](CATALOGO.md#e33) · [B42](CATALOGO.md#b42) |
| [M3.22](../migration/god3-final/docs/blueprint/13-roadmap.md#L269) | Ensaios agendados e aprovações | [W03](CATALOGO.md#w03) · [E06](CATALOGO.md#e06) |
| [M3.23](../migration/god3-final/docs/blueprint/13-roadmap.md#L270) | Dependências e manutenção de forks | [B33](CATALOGO.md#b33) |
| [M4a.1](../migration/god3-final/docs/blueprint/13-roadmap.md#L424) | Instanciar prefab e verificar limites de lote | [A02](CATALOGO.md#a02) · [B42](CATALOGO.md#b42) |
| [M4a.2](../migration/god3-final/docs/blueprint/13-roadmap.md#L425) | Documentos de salas e nível | [B02](CATALOGO.md#b02) |
| [M4a.3](../migration/god3-final/docs/blueprint/13-roadmap.md#L426) | Modelo, diário, desfazer e gravação condicional | [B01](CATALOGO.md#b01) · [B02](CATALOGO.md#b02) |
| [M4a.4](../migration/god3-final/docs/blueprint/13-roadmap.md#L427) | Janela principal | [B27](CATALOGO.md#b27) |
| [M4a.5](../migration/god3-final/docs/blueprint/13-roadmap.md#L428) | Câmera e vista da cena | [B46](CATALOGO.md#b46) |
| [M4a.6](../migration/god3-final/docs/blueprint/13-roadmap.md#L429) | Hierarquia | [A39](CATALOGO.md#a39) · [B46](CATALOGO.md#b46) |
| [M4a.7](../migration/god3-final/docs/blueprint/13-roadmap.md#L430) | Inspetor e texto | [B05](CATALOGO.md#b05) · [B28](CATALOGO.md#b28) |
| [M4a.8](../migration/god3-final/docs/blueprint/13-roadmap.md#L431) | Desenho sob demanda | [B46](CATALOGO.md#b46) |
| [M4a.9](../migration/god3-final/docs/blueprint/13-roadmap.md#L432) | Salas 4 e 5 e objeto transportado | [W04](CATALOGO.md#w04) · [W19](CATALOGO.md#w19) |
| [M4a.10](../migration/god3-final/docs/blueprint/13-roadmap.md#L433) | Reprodução no editor | [W06](CATALOGO.md#w06) |
| [M4a.11](../migration/god3-final/docs/blueprint/13-roadmap.md#L434) | Recuperação pelo diário | [B02](CATALOGO.md#b02) |
| [M4a.12](../migration/god3-final/docs/blueprint/13-roadmap.md#L435) | Conflitos estruturais | [B01](CATALOGO.md#b01) |
| [M4a.13](../migration/god3-final/docs/blueprint/13-roadmap.md#L436) | Esquemas e propriedade de IDs | [E07](CATALOGO.md#e07) · [B42](CATALOGO.md#b42) |
| [M4a.14](../migration/god3-final/docs/blueprint/13-roadmap.md#L437) | Modelo de leitura dos painéis | [A39](CATALOGO.md#a39) |
| [M4a.15](../migration/god3-final/docs/blueprint/13-roadmap.md#L438) | Subcenas e hierarquia | [W19](CATALOGO.md#w19) · [A01](CATALOGO.md#a01) |
| [M4a.16](../migration/god3-final/docs/blueprint/13-roadmap.md#L439) | Integração ao desktop Linux | [B27](CATALOGO.md#b27) · [B29](CATALOGO.md#b29) · [B32](CATALOGO.md#b32) |
| [M4b.1](../migration/god3-final/docs/blueprint/13-roadmap.md#L529) | Seleção por ID | [B46](CATALOGO.md#b46) |
| [M4b.2](../migration/god3-final/docs/blueprint/13-roadmap.md#L530) | Manipuladores e encaixe | [A01](CATALOGO.md#a01) |
| [M4b.3](../migration/god3-final/docs/blueprint/13-roadmap.md#L531) | Navegador de ativos, miniaturas e seletores | [A05](CATALOGO.md#a05) · [B28](CATALOGO.md#b28) |
| [M4b.4](../migration/god3-final/docs/blueprint/13-roadmap.md#L532) | Sobrescritas e cópia de prefab | [A02](CATALOGO.md#a02) |
| [M4b.5](../migration/god3-final/docs/blueprint/13-roadmap.md#L533) | Prévia e recuperação após falha | [B04](CATALOGO.md#b04) · [B41](CATALOGO.md#b41) |
| [M4b.6](../migration/god3-final/docs/blueprint/13-roadmap.md#L534) | Conversão em segundo plano | [B03](CATALOGO.md#b03) · [E09](CATALOGO.md#e09) |
| [M4b.7](../migration/god3-final/docs/blueprint/13-roadmap.md#L535) | Reinício e recuperação do Studio | [B02](CATALOGO.md#b02) · [B27](CATALOGO.md#b27) |
| [M4b.8](../migration/god3-final/docs/blueprint/13-roadmap.md#L536) | Sala 6 e orçamento gráfico | [W04](CATALOGO.md#w04) · [R19](CATALOGO.md#r19) |
| [M4b.9](../migration/god3-final/docs/blueprint/13-roadmap.md#L537) | Seleção e sobreposições | [B46](CATALOGO.md#b46) |
| [M4b.10](../migration/god3-final/docs/blueprint/13-roadmap.md#L538) | Transações de recursos | [B03](CATALOGO.md#b03) · [E07](CATALOGO.md#e07) |
| [M4b.11](../migration/god3-final/docs/blueprint/13-roadmap.md#L539) | Documentos de material | [A03](CATALOGO.md#a03) · [B28](CATALOGO.md#b28) |
| [M4b.12](../migration/god3-final/docs/blueprint/13-roadmap.md#L540) | Isolamento do jogo | [B04](CATALOGO.md#b04) |
| [M5.1](../migration/god3-final/docs/blueprint/13-roadmap.md#L619) | API do editor em execução e desempenho | [B41](CATALOGO.md#b41) · [R05](CATALOGO.md#r05) |
| [M5.2](../migration/god3-final/docs/blueprint/13-roadmap.md#L620) | Comparação e descarte de alterações | [W39](CATALOGO.md#w39) · [B01](CATALOGO.md#b01) |
| [M5.3](../migration/god3-final/docs/blueprint/13-roadmap.md#L621) | Autoria e reversão de propostas | [W39](CATALOGO.md#w39) |
| [M5.4](../migration/god3-final/docs/blueprint/13-roadmap.md#L622) | Cenários e capturas pela API | [W06](CATALOGO.md#w06) · [W08](CATALOGO.md#w08) |
| [M5.5](../migration/god3-final/docs/blueprint/13-roadmap.md#L623) | Processos auxiliares e verificações de proteção | [B41](CATALOGO.md#b41) · [B42](CATALOGO.md#b42) |
| [M5.6](../migration/god3-final/docs/blueprint/13-roadmap.md#L624) | Mesclagem de cenas e auditoria | [B01](CATALOGO.md#b01) · [B34](CATALOGO.md#b34) |
| [M5.7](../migration/god3-final/docs/blueprint/13-roadmap.md#L625) | Salas 7 e 8 | [B40](CATALOGO.md#b40) |
| [M5.8](../migration/god3-final/docs/blueprint/13-roadmap.md#L626) | Controle de agentes e reconexão | [B41](CATALOGO.md#b41) |
| [M5.9](../migration/god3-final/docs/blueprint/13-roadmap.md#L627) | Justiça das filas e limites | [B41](CATALOGO.md#b41) |
| [M5.10](../migration/god3-final/docs/blueprint/13-roadmap.md#L628) | Conformidade e documentação da API | [B42](CATALOGO.md#b42) |
| [M6.1](../migration/god3-final/docs/blueprint/13-roadmap.md#L718) | Pacote incremental e partida a frio | [E08](CATALOGO.md#e08) · [E11](CATALOGO.md#e11) |
| [M6.2](../migration/god3-final/docs/blueprint/13-roadmap.md#L719) | Pacote, assinatura e falhas | [E11](CATALOGO.md#e11) · [E33](CATALOGO.md#e33) · [E30](CATALOGO.md#e30) |
| [M6.3](../migration/god3-final/docs/blueprint/13-roadmap.md#L720) | Salvamentos e casos de referência | [W12](CATALOGO.md#w12) · [B43](CATALOGO.md#b43) |
| [M6.4](../migration/god3-final/docs/blueprint/13-roadmap.md#L721) | Localização e fontes | [B29](CATALOGO.md#b29) · [B30](CATALOGO.md#b30) |
| [M6.5](../migration/god3-final/docs/blueprint/13-roadmap.md#L722) | Controles e remapeamento | [B31](CATALOGO.md#b31) |
| [M6.6](../migration/god3-final/docs/blueprint/13-roadmap.md#L724) | Primeira execução e preferências | [B47](CATALOGO.md#b47) |
| [M6.7](../migration/god3-final/docs/blueprint/13-roadmap.md#L726) | Preparação e cache de pipelines | [R16](CATALOGO.md#r16) · [R17](CATALOGO.md#r17) |
| [M6.8](../migration/god3-final/docs/blueprint/13-roadmap.md#L723) | Integração com o desktop | [B32](CATALOGO.md#b32) |
| [M6.9](../migration/god3-final/docs/blueprint/13-roadmap.md#L725) | Acessibilidade no jogo | [B47](CATALOGO.md#b47) · [A36](CATALOGO.md#a36) |
| [M6.10](../migration/god3-final/docs/blueprint/13-roadmap.md#L727) | Segundo teste externo | [B39](CATALOGO.md#b39) |
| [M6.11](../migration/god3-final/docs/blueprint/13-roadmap.md#L728) | Integridade e reprodutibilidade | [E08](CATALOGO.md#e08) · [E11](CATALOGO.md#e11) |
| [M7.1](../migration/god3-final/docs/blueprint/13-roadmap.md#L822) | Ensaio prolongado | [E28](CATALOGO.md#e28) |
| [M7.2](../migration/god3-final/docs/blueprint/13-roadmap.md#L823) | Alocações, pausas e memória gráfica | [E29](CATALOGO.md#e29) · [R19](CATALOGO.md#r19) |
| [M7.3](../migration/god3-final/docs/blueprint/13-roadmap.md#L824) | Otimização guiada por perfil | [E29](CATALOGO.md#e29) |
| [M7.4](../migration/god3-final/docs/blueprint/13-roadmap.md#L825) | Entradas geradas e determinismo | [E31](CATALOGO.md#e31) · [E14](CATALOGO.md#e14) |
| [M7.5](../migration/god3-final/docs/blueprint/13-roadmap.md#L826) | Navegador, áudio e dados persistentes | [E26](CATALOGO.md#e26) |
| [M7.6](../migration/god3-final/docs/blueprint/13-roadmap.md#L827) | Modelo de projeto | [B48](CATALOGO.md#b48) |
| [M7.7](../migration/god3-final/docs/blueprint/13-roadmap.md#L828) | Orçamentos e portátil | [B49](CATALOGO.md#b49) · [R02](CATALOGO.md#r02) |
| [M7.8](../migration/god3-final/docs/blueprint/13-roadmap.md#L829) | Compatibilidade e publicação | [E35](CATALOGO.md#e35) · [E27](CATALOGO.md#e27) |
| [M7.9](../migration/god3-final/docs/blueprint/13-roadmap.md#L830) | Aceite de Windows e macOS | [E24](CATALOGO.md#e24) · [E25](CATALOGO.md#e25) · [R08](CATALOGO.md#r08) · [R09](CATALOGO.md#r09) |
| [M7.10](../migration/god3-final/docs/blueprint/13-roadmap.md#L831) | Guias e compatibilidade pública | [B48](CATALOGO.md#b48) · [E05](CATALOGO.md#e05) |
