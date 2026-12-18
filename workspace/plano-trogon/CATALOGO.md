# Catálogo de entregas

[Plano](PLANO.md) · [Rastreabilidade](RASTREABILIDADE.md) · [Painel](index.html)

Cada item é uma hipótese de trabalho ou uma verificação pendente. Os caminhos são pontos de partida no checkout. Conferir a versão efetiva do módulo com E01 antes de editar. A indicação de equipe é uma proposta. A coluna de origem associa atividades à fila local, sem transformar ideias novas em compromissos.

- [M3](#area0) · 8
- [M4](#area1) · 6
- [M5](#area2) · 8
- [M6](#area3) · 3
- [M7](#area4) · 4
- [M8](#area5) · 8
- [M9](#area6) · 7
- [M10](#area7) · 5
- [M11](#area8) · 69
- [M12](#area9) · 7
- [M13](#area10) · 10
- [M14](#area11) · 7
- [M15](#area12) · 5
- [M16](#area13) · 7
- [Animação](#area14) · 5
- [Assets](#area15) · 5
- [Cinemática](#area16) · 4
- [Física](#area17) · 6
- [Gameplay](#area18) · 4
- [IA](#area19) · 3
- [Mundos](#area20) · 5
- [Operação](#area21) · 1
- [Plataformas](#area22) · 6
- [Procedural](#area23) · 6
- [SDK](#area24) · 10
- [Studio](#area25) · 9
- [UI](#area26) · 7
- [VFX](#area27) · 4
- [Vida no mundo](#area28) · 12
- [Áudio](#area29) · 3

<a id="area0"></a>
## M3

<a id="b06"></a>
### B06 · Reconciliar o ensaio de 64 personagens com o limite de juntas

P1 · Validar · Porte M · animação + render

**Ponto de partida**  M3-05 cita 64 personagens. O renderizador atual compartilha gfx.MaxFrameJoints entre paletas de tamanho variável.  
[`m11-m12/render/README.md`](../m11-m12/render/README.md)

**Trabalho**  Repetir 63, 64 e 65 personagens como regressão histórica. Construir também paletas cuja soma fique uma junta abaixo, no limite e uma acima do orçamento real.

**Aceite**  A capacidade real aceita a soma exata sem erro. O excesso gera JointOverflows e diagnóstico, sem deformar o vizinho. Anexar imagens por software e Vulkan para revisão e justificar diferenças do contrato antigo.

**Depende de**  [R01](CATALOGO.md#r01)  
**Libera diretamente**  [R66](CATALOGO.md#r66)  
**Referências na matriz**  M3-05, M9-03, CHARACTERS-03, M3.6  
[Abrir no painel](index.html#B06) · [Índice](#area0)

<a id="b38"></a>
### B38 · Observar um jogador novo nas três primeiras salas

P1 · Validar · Porte M · design + QA

**Ponto de partida**  O percurso automatizado conhece os objetivos. O plano original também exige a leitura de alguém que não desenvolveu o jogo.  
[`waterworks`](../waterworks)

**Trabalho**  Com uma cópia limpa, observar uma pessoa descobrir movimento, câmera e interação sem instrução verbal. Registrar tempo até cada objetivo, pedidos de ajuda e primeira tentativa sem sucesso, com consentimento.

**Aceite**  Anotar se completou cada sala sozinho e reproduzir o primeiro bloqueio com a rota registrada. Após corrigir pistas, repetir com outro participante sem antecipar a solução.

**Depende de**  [W01](CATALOGO.md#w01)  
**Libera diretamente**  [B39](CATALOGO.md#b39)  
**Referências na matriz**  M3.20  
[Abrir no painel](index.html#B38) · [Índice](#area0)

<a id="b43"></a>
### B43 · Restaurar um estado com trabalhos pendentes

P1 · Validar · Porte G · core + scripting

**Ponto de partida**  Os acompanhamentos de M2 incluem estado de entrada, aleatoriedade, sensores, consultas de navegação e tarefas de script.  
[`core`](../core)

**Trabalho**  Gravar no instante de um gatilho com tecla pressionada, consulta de rota, tarefa suspensa e transição de sala. Variar o número de trabalhadores ao restaurar e comparar por sistema.

**Aceite**  A trilha de eventos, a ordem de conclusão observável e os hashes por tick coincidem com a execução contínua. Trabalho cancelado não emite efeito tardio nem duplica um gatilho.

**Depende de**  [W01](CATALOGO.md#w01)  
**Libera diretamente**  [B44](CATALOGO.md#b44)  
**Referências na matriz**  M3.4, M3.11, M6.3  
[Abrir no painel](index.html#B43) · [Índice](#area0)

<a id="w01"></a>
### W01 · Reproduzir a primeira divergência de Waterworks

P1 · Validar · Porte M · waterworks

**Ponto de partida**  Waterworks já registra partidas e compara a simulação. O roteiro M3 pede que outra pessoa consiga localizar a primeira diferença.  
[`waterworks/game/session/replay.go`](../waterworks/game/session/replay.go)

**Trabalho**  Preparar uma partida de referência e uma variante com uma alteração conhecida. Entregar comandos, versão do conteúdo e entradas a alguém que não preparou o caso.

**Aceite**  Em outra cópia limpa, a partida original passa e a variante aponta o mesmo primeiro tick divergente. Registrar o campo, o esperado e o obtido.

**Depende de**  —  
**Libera diretamente**  [B38](CATALOGO.md#b38) · [B43](CATALOGO.md#b43)  
**Referências na matriz**  M3-01, U16, M3.2, M3.14, M3.15  
[Abrir no painel](index.html#W01) · [Índice](#area0)

<a id="w02"></a>
### W02 · Isolar a semente que muda o contato físico

P1 · Validar · Porte M · physics + waterworks

**Ponto de partida**  Os testes de queda exercitam a sessão e o código de contato. Uma execução isolada pode esconder estado herdado da varredura.  
[`waterworks/game/session/drop_test.go`](../waterworks/game/session/drop_test.go)

**Trabalho**  Repetir a semente isolada, na varredura original, após as vizinhas e na ordem inversa. Em cada caso comparar primeiro contato, tick de falha e uso da recuperação alternativa.

**Aceite**  As quatro execuções concordam nesses três dados e no hash final ou produzem a menor sequência que reproduz a diferença.

**Depende de**  —  
**Libera diretamente**  —  
**Referências na matriz**  M3-03, M3.15  
[Abrir no painel](index.html#W02) · [Índice](#area0)

<a id="w03"></a>
### W03 · Reproduzir a bateria noturna de simulação

P1 · Validar · Porte M · trogon + playtest

**Ponto de partida**  Há cenários de sessão executáveis por teste. A prova de repetição da bateria em uma segunda cópia é uma entrega própria de M3.  
[`waterworks/game/session/scenario_runner_test.go`](../waterworks/game/session/scenario_runner_test.go)

**Trabalho**  Registrar versões dos módulos, entradas, sementes, ordem, limites e comando da bateria. Repetir com diretório temporário vazio e sem reaproveitar resultados de teste.

**Aceite**  Cada falha reaparece no mesmo cenário e tick. Antes de substituir uma imagem de referência, anexar ambos os hashes, o motivo e o nome de quem revisou a mudança.

**Depende de**  —  
**Libera diretamente**  [W08](CATALOGO.md#w08)  
**Referências na matriz**  M3-07, M3.22  
[Abrir no painel](index.html#W03) · [Índice](#area0)

<a id="w27"></a>
### W27 · Revalidar a patrulha após fechar uma porta

P1 · Validar · Porte M · navigation

**Ponto de partida**  TestPatrolDoor já rejeita uma grade que continua aberta. Também existe cobertura de fechamento durante o cálculo de uma rota.  
[`waterworks/game/session/patrol_door_test.go`](../waterworks/game/session/patrol_door_test.go)

**Trabalho**  Combinar o fechamento com restauração de checkpoint, troca de sala e conclusão tardia do cálculo. Registrar a região, o tick de invalidação e a nova rota com a revisão da grade.

**Aceite**  Em cada combinação, a patrulha para ou muda de caminho antes da porta. O controle que ignora a atualização é detectado e reabrir permite recalcular a passagem.

**Depende de**  —  
**Libera diretamente**  —  
**Referências na matriz**  M3-06, M3.7  
[Abrir no painel](index.html#W27) · [Índice](#area0)

<a id="w34"></a>
### W34 · Confirmar recuperação após troca de dispositivo de áudio

P1 · Validar · Porte M · waterworks + mixer

**Ponto de partida**  O Mixer selecionado pelo SDK consegue ajustar a taxa e preservar vozes. A continuidade de efeitos e a saída audível dependem também do dispositivo real.  
[`mixer/output.go`](../mixer/output.go)

**Trabalho**  Desconectar fisicamente a saída durante fala, música e reverberação. Testar taxas iguais e diferentes, registrando dispositivo, backend, taxa efetiva, duração do silêncio e interrupções por falta de amostras em dez minutos.

**Aceite**  A reprodução volta sem reiniciar o jogo nem duplicar falas. Publicar a contagem de interrupções, o tempo até a volta do som e o destino das caudas dos efeitos. Separar resultados físicos dos virtuais.

**Depende de**  —  
**Libera diretamente**  [W35](CATALOGO.md#w35)  
**Referências na matriz**  M3-04, M3.8  
[Abrir no painel](index.html#W34) · [Índice](#area0)


<a id="area1"></a>
## M4

<a id="b01"></a>
### B01 · Conciliar edições concorrentes da mesma cena

P1 · Validar · Porte M · core + editor

**Ponto de partida**  Há código de mesclagem de documentos, hierarquia e referências. O fluxo deve sobreviver a dois autores reais.  
[`m11-m12/editor/document/merge.go`](../m11-m12/editor/document/merge.go)

**Trabalho**  Partir de uma base comum e variar ordem, edição de campo, mudança de pai e exclusão. Separar operações independentes de conflitos e reaplicar apenas após escolha explícita.

**Aceite**  As edições independentes produzem o mesmo documento em ambas as ordens. O conflito preserva base e dois candidatos, o arquivo salvo continua legível e cancelar não o modifica.

**Depende de**  —  
**Libera diretamente**  [B02](CATALOGO.md#b02) · [B34](CATALOGO.md#b34) · [W39](CATALOGO.md#w39)  
**Referências na matriz**  M4-01, LAB-04, M4a.3, M4a.12, M5.2, M5.6  
[Abrir no painel](index.html#B01) · [Índice](#area0)

<a id="b02"></a>
### B02 · Recuperar a sessão com várias salas e histórico

P1 · Validar · Porte M · editor

**Ponto de partida**  Documento e área de trabalho têm rotinas de recuperação. Uma gravação interrompida pode envolver mais de uma sala.  
[`m11-m12/editor/document/recovery.go`](../m11-m12/editor/document/recovery.go)

**Trabalho**  Manter duas salas editadas sem salvar. Interromper uma cópia descartável antes e depois da escrita do diário. Mudar um dos arquivos externamente antes de reabrir.

**Aceite**  O Studio recupera seleção, hierarquia e histórico da sala ativa. Desfazer em uma sala preserva a outra. Uma alteração concorrente exige escolha e mantém cópia recuperável.

**Depende de**  [B01](CATALOGO.md#b01)  
**Libera diretamente**  [B04](CATALOGO.md#b04)  
**Referências na matriz**  M4-02, M4a.2, M4a.3, M4a.11, M4b.7  
[Abrir no painel](index.html#B02) · [Índice](#area0)

<a id="b03"></a>
### B03 · Cancelar e refazer uma importação de material

P1 · Validar · Porte M · assets + editor

**Ponto de partida**  O navegador prevê recuperação. Importação interrompida também pode deixar prévias e referências desatualizadas.  
[`m11-m12/editor/browser/recover.go`](../m11-m12/editor/browser/recover.go)

**Trabalho**  Interromper a leitura, a conversão e a publicação em ensaios separados. Inspecionar dependentes, miniatura, arquivos temporários e identidade após reiniciar e repetir.

**Aceite**  Em cada ponto o material anterior funciona. A repetição resulta em um GUID estável, uma prévia correta e uma única árvore de dependências igual à de uma importação limpa.

**Depende de**  —  
**Libera diretamente**  [B04](CATALOGO.md#b04) · [E08](CATALOGO.md#e08)  
**Referências na matriz**  M4-03, M4b.6, M4b.10  
[Abrir no painel](index.html#B03) · [Índice](#area0)

<a id="b04"></a>
### B04 · Isolar a prévia do estado editável

P1 · Validar · Porte M · editor + core

**Ponto de partida**  Prévia e autoria usam a mesma cena como entrada. A simulação pode mudar transformações e criar entidades.  
[`m11-m12/editor/studio/preview_test.go`](../m11-m12/editor/studio/preview_test.go)

**Trabalho**  Salvar o resumo do documento, alinhar um objeto à grade, iniciar a prévia, interagir e sair. Repetir por parada normal e erro do jogo, com inspeção de recursos e seleção.

**Aceite**  A cena editada volta ao resumo anterior ao Play. Nenhuma entidade temporária é salva. Uma única operação desfaz o alinhamento inicial.

**Depende de**  [B02](CATALOGO.md#b02) · [B03](CATALOGO.md#b03)  
**Libera diretamente**  [B08](CATALOGO.md#b08) · [B10](CATALOGO.md#b10) · [B40](CATALOGO.md#b40) · [W04](CATALOGO.md#w04)  
**Referências na matriz**  M4-04, M4b.5, M4b.12  
[Abrir no painel](index.html#B04) · [Índice](#area0)

<a id="b05"></a>
### B05 · Testar composição de texto, atalhos e desfazer

P1 · Validar · Porte M · editor + plataforma

**Ponto de partida**  A lista de dependências separa composição no campo, protocolo da janela e rótulos de teclado.  
[`m13-m16/trogon/docs/blueprint/13-roadmap.md`](../m13-m16/trogon/docs/blueprint/13-roadmap.md)

**Trabalho**  Executar acentos, tecla morta, seleção de candidato japonês, Esc e desfazer em campos de nome e valor. Variar layout durante a sessão em X11, Wayland e plataformas suportadas.

**Aceite**  Registrar layout, método de entrada e backend. Composição não dispara comando de cena. Confirmar gera uma edição, cancelar restaura o texto e sair do campo devolve o atalho à cena.

**Depende de**  —  
**Libera diretamente**  [B29](CATALOGO.md#b29)  
**Referências na matriz**  M4-06, U19, U19-editor, U14b, U7a, U7b, U19-labels, U7c, M4a.7  
[Abrir no painel](index.html#B05) · [Índice](#area0)

<a id="w04"></a>
### W04 · Percorrer as salas 4 a 6 com salvamento e retorno

P1 · Validar · Porte G · waterworks

**Ponto de partida**  Há cobertura da integração de salas e testes específicos para transições. A campanha depende da continuidade entre as salas produzidas.  
[`waterworks/game/rooms/editor_integration_test.go`](../waterworks/game/rooms/editor_integration_test.go)

**Trabalho**  Gerar as salas pelo editor, jogar pelo teclado desde a terceira sala e reiniciar em cada checkpoint. Voltar após descarregar a sala e comparar com a execução contínua.

**Aceite**  Cada saída chega ao destino correto. Itens, portas, objetivos e posição permanecem coerentes em todas as restaurações e o replay coincide com a execução sem janela até a última saída.

**Depende de**  [B04](CATALOGO.md#b04)  
**Libera diretamente**  —  
**Referências na matriz**  M4-05, M4a.9, M4b.8  
[Abrir no painel](index.html#W04) · [Índice](#area0)


<a id="area2"></a>
## M5

<a id="b40"></a>
### B40 · Construir e testar as salas 7 e 8 por comandos de agentes

P1 · Validar · Porte G · agentes + waterworks

**Ponto de partida**  O pacote histórico M5.7 pede autoria em cena compartilhada. O fluxo reproduzível do laboratório permite controlar as entradas.  
[`m13-m16/trogon/docs/agent-guards.md`](../m13-m16/trogon/docs/agent-guards.md)

**Trabalho**  Reproduzir localmente duas propostas gravadas para as salas, revisar o diff e aceitar por autor. Testar fronteiras de visibilidade, objetivo, retorno e desfazer. Não depender de chamadas pagas.

**Aceite**  Somente comandos de autoria aprovados chegam ao documento. A rota entra na sala 8 sem lacuna de visibilidade. Uma proposta obsoleta não substitui a outra e a auditoria distingue os autores.

**Depende de**  [W39](CATALOGO.md#w39) · [B04](CATALOGO.md#b04)  
**Libera diretamente**  —  
**Referências na matriz**  M5.7  
[Abrir no painel](index.html#B40) · [Índice](#area0)

<a id="b41"></a>
### B41 · Testar concorrência, reconexão e limites da API do editor

P1 · Validar · Porte G · agentes + SDK

**Ponto de partida**  O servidor e os processos auxiliares podem servir vários experimentos. Uma sessão interrompida não deve bloquear as demais.  
[`m13-m16/trogon/headless`](../m13-m16/trogon/headless)

**Trabalho**  Combinar um cliente leve e outro no limite, desconectar durante uma aplicação, reconectar com token antigo e cancelar um trabalho lento. Registrar fila, duração, bytes e instâncias restantes.

**Aceite**  O cliente leve continua atendido dentro do limite publicado. A repetição não aplica duas vezes uma mudança. O token vencido é rejeitado e os recursos do cliente encerrado são recolhidos.

**Depende de**  [W05](CATALOGO.md#w05)  
**Libera diretamente**  [B42](CATALOGO.md#b42)  
**Referências na matriz**  M4b.5, M5.1, M5.5, M5.8, M5.9  
[Abrir no painel](index.html#B41) · [Índice](#area0)

<a id="b42"></a>
### B42 · Conferir ajuda, esquema e proteções da API

P1 · Validar · Porte M · SDK + agentes

**Ponto de partida**  A lista de importações e as verificações de mudanças protegidas ajudam a detectar erros de agentes cooperativos.  
[`m13-m16/trogon/docs/agent-guards.md`](../m13-m16/trogon/docs/agent-guards.md)

**Trabalho**  Comparar o esquema de comandos, a referência e a resposta a argumentos válidos, inválidos e em reinício. Em cópia de teste, exercitar os casos negativos de arquivos protegidos e atualização indevida de expectativas.

**Aceite**  Cada método anunciado tem exemplo reproduzível e erro identificável. A checagem detecta alterações protegidas. Registrar a política efetiva da fila de integração separadamente dos testes locais.

**Depende de**  [B41](CATALOGO.md#b41)  
**Libera diretamente**  —  
**Referências na matriz**  M3.14, M3.21, M4a.1, M4a.13, M5.5, M5.10  
[Abrir no painel](index.html#B42) · [Índice](#area0)

<a id="w05"></a>
### W05 · Demonstrar o laboratório em um segundo projeto

P1 · Validar · Porte M · playtest

**Ponto de partida**  Lamps já usa a mesma Suite que Waterworks e documenta um caso aprovado e uma falha deliberada. O ponto a verificar é a integração das duas formas de executar o projeto.  
[`playtest/example/lamps`](../playtest/example/lamps)

**Trabalho**  Executar porch e storm pela linha de comando e pelo laboratório do editor, com a mesma cena. Cancelar nova execução durante uma edição sem salvar e comparar o estado antes e depois.

**Aceite**  Porch passa no passo 2 e tick 6. Storm falha no passo 5 e tick 45 pela luz da adega, com ação, semente e hash iguais nas duas interfaces. Cancelar deixa a cena intacta.

**Depende de**  —  
**Libera diretamente**  [B13](CATALOGO.md#b13) · [B14](CATALOGO.md#b14) · [B41](CATALOGO.md#b41) · [E05](CATALOGO.md#e05) · [W06](CATALOGO.md#w06) · [W07](CATALOGO.md#w07)  
**Referências na matriz**  LAB-01, M3.17  
[Abrir no painel](index.html#W05) · [Índice](#area0)

<a id="w06"></a>
### W06 · Encontrar a primeira causa observável da falha

P1 · Parcial · Porte G · playtest

**Ponto de partida**  O laboratório distingue a falta do fusível no tick 529 da falha das bombas no 729. Observar só a expectativa final esconde a sequência intermediária.  
[`m13-m16/trogon/docs/playtest-lab.md`](../m13-m16/trogon/docs/playtest-lab.md)

**Trabalho**  Guardar uma janela limitada de entradas e campos observáveis. Retomar do checkpoint anterior à divergência e comparar a reprodução com a execução boa, identificando lacunas na gravação.

**Aceite**  O exemplo destaca o fusível 200 ticks antes da falha final. Restaurar apenas o fusível elimina a falha no caso de controle e uma gravação incompleta sinaliza incerteza.

**Depende de**  [W05](CATALOGO.md#w05)  
**Libera diretamente**  [W08](CATALOGO.md#w08)  
**Referências na matriz**  LAB-02, M4a.10, M5.4  
[Abrir no painel](index.html#W06) · [Índice](#area0)

<a id="w07"></a>
### W07 · Verificar sugestões de cenários de Codex e Claude Code

P1 · Integrar · Porte M · agents

**Ponto de partida**  O módulo valida o catálogo, exige expectativas e vincula a aprovação ao resumo do cenário. As duas integrações já têm respostas simuladas para testes locais.  
[`agents/proposal/README.md`](../agents/proposal/README.md)

**Trabalho**  Conferir a prévia de ambas as integrações com respostas gravadas. Após aprovação, executar o cenário contra o caso bom e a variante com defeito sem gravar a sugestão automaticamente.

**Aceite**  O cenário distingue os dois casos. Ações desconhecidas, execuções sem limite, expectativas vazias e resumo alterado são rejeitados. A automação não faz chamadas pagas.

**Depende de**  [W05](CATALOGO.md#w05)  
**Libera diretamente**  [B11](CATALOGO.md#b11) · [W39](CATALOGO.md#w39)  
**Referências na matriz**  LAB-03  
[Abrir no painel](index.html#W07) · [Índice](#area0)

<a id="w08"></a>
### W08 · Exportar experimentos reproduzíveis para automação

P1 · Parcial · Porte M · playtest

**Ponto de partida**  Os experimentos já comparam estados ao inverter amostras. O roteiro do laboratório também pede a reprodução independente de um relatório.  
[`playtest/experiment`](../playtest/experiment)

**Trabalho**  Salvar a divergência, parâmetros, semente, ordem, versão da suíte, resumo dos dados e comando autônomo. Excluir caminhos locais, prompts, respostas do modelo e credenciais.

**Aceite**  Em outra cópia do projeto, repetir a falha e a varredura da escada de 20 a 55 com três abordagens nas duas ordens. Conferir cada hash, detectar alteração dos dados e assegurar que os segredos de teste ficaram de fora.

**Depende de**  [W03](CATALOGO.md#w03) · [W06](CATALOGO.md#w06)  
**Libera diretamente**  —  
**Referências na matriz**  M3-07, LAB-05, M3.17, M5.4  
[Abrir no painel](index.html#W08) · [Índice](#area0)

<a id="w39"></a>
### W39 · Revisar propostas simultâneas sobre uma cena alterada

P1 · Integrar · Porte G · agents + core

**Ponto de partida**  O fluxo de propostas pede confirmação da seleção e da revisão da cena antes da aplicação. Dois autores podem propor mudanças com base na mesma revisão.  
[`agents/proposal/README.md`](../agents/proposal/README.md)

**Trabalho**  Preparar duas propostas concorrentes e aplicar a primeira pelo histórico de comandos. Recalcular a comparação da segunda, associar cada operação ao autor e testar cancelamento e reversão individual.

**Aceite**  A segunda proposta vencida nunca sobrescreve a primeira. Cancelar preserva a cena e desfazer uma alteração independente de um autor mantém a do outro, com ambas as decisões registradas.

**Depende de**  [B01](CATALOGO.md#b01) · [W07](CATALOGO.md#w07)  
**Libera diretamente**  [B40](CATALOGO.md#b40)  
**Referências na matriz**  LAB-04, M5.2, M5.3  
[Abrir no painel](index.html#W39) · [Índice](#area0)


<a id="area3"></a>
## M6

<a id="b39"></a>
### B39 · Executar a instalação e a segunda sessão de um jogador externo

P1 · Validar · Porte M · produto + QA

**Ponto de partida**  A distribuição e a execução pelo desenvolvedor têm condições diferentes. O segundo teste histórico cobre o pacote destinado ao jogador.  
[`m13-m16/trogon/packaging`](../m13-m16/trogon/packaging)

**Trabalho**  Entregar o pacote em máquina limpa, observar instalação, início, configurações, salvamento e retorno após reiniciar. Anotar qualquer dependência implícita de ferramenta ou explicação.

**Aceite**  O participante abre o jogo sem o SDK, encontra o objetivo, retoma a partida e localiza o relatório de erro. Registrar obstáculos por severidade e repetir a etapa afetada.

**Depende de**  [B38](CATALOGO.md#b38) · [E11](CATALOGO.md#e11)  
**Libera diretamente**  —  
**Referências na matriz**  M6.10  
[Abrir no painel](index.html#B39) · [Índice](#area0)

<a id="b47"></a>
### B47 · Testar primeira execução e recuperação de configurações

P1 · Integrar · Porte M · gameplay + plataforma

**Ponto de partida**  Menus, preferências, opções visuais e acessibilidade precisam sobreviver ao reinício e à mudança de monitor.  
[`waterworks`](../waterworks)

**Trabalho**  Em perfil vazio, configurar som, legendas, assistência visual, controle e vídeo. Simular arquivo inválido e modo de vídeo que não é confirmado pelo jogador. Abrir de novo com outra tela.

**Aceite**  A expiração restaura o último modo legível. Valores incorretos são explicados e recuperados, sem apagar partidas. Navegar e confirmar continua possível por teclado e controle.

**Depende de**  [B17](CATALOGO.md#b17) · [R65](CATALOGO.md#r65)  
**Libera diretamente**  —  
**Referências na matriz**  M3.18, M6.6, M6.9  
[Abrir no painel](index.html#B47) · [Índice](#area0)

<a id="e11"></a>
### E11 · Gerar e abrir pacotes de jogo reproduzíveis

P1 · Validar · Porte M · assets + trogon

**Ponto de partida**  TestBakePak cobre o caminho de geração de pacotes. A distribuição deve funcionar sem os diretórios originais e sem o cache da máquina de autoria.  
[`m13-m16/trogon/cmd/assetbake/pak_test.go`](../m13-m16/trogon/cmd/assetbake/pak_test.go)

**Trabalho**  Gerar o pacote em duas raízes com ordem de criação distinta e comparar conteúdo, identificadores, metadados e bytes. Executar o jogo usando apenas o pacote e testar rejeição de um arquivo truncado.

**Aceite**  Na mesma versão e alvo os hashes coincidem. A cena abre com todos os recursos no diretório isolado. O pacote truncado falha com causa identificável antes de substituir a última instalação válida.

**Depende de**  [E03](CATALOGO.md#e03) · [E08](CATALOGO.md#e08) · [E10](CATALOGO.md#e10)  
**Libera diretamente**  [B39](CATALOGO.md#b39) · [E13](CATALOGO.md#e13) · [E28](CATALOGO.md#e28) · [E33](CATALOGO.md#e33)  
**Referências na matriz**  NEXT-04, M6.1, M6.2, M6.11  
[Abrir no painel](index.html#E11) · [Índice](#area0)


<a id="area4"></a>
## M7

<a id="b48"></a>
### B48 · Criar e distribuir um jogo mínimo a partir do modelo

P1 · Validar · Porte M · SDK + documentação

**Ponto de partida**  Há um gerador de projeto. O roteiro de instalação deve funcionar com a versão publicada em ambiente novo.  
[`m13-m16/trogon/cmd/newgame`](../m13-m16/trogon/cmd/newgame)

**Trabalho**  Uma segunda pessoa segue o guia, cria projeto em caminho com espaços, adiciona um recurso, executa teste sem janela, abre o jogo e empacota. Registrar divergências de comandos ou dependências.

**Aceite**  O fluxo termina sem copiar um caminho do repositório de desenvolvimento. Cada comando do guia foi executado na versão documentada e a receita de atualização funciona no projeto criado.

**Depende de**  [E12](CATALOGO.md#e12)  
**Libera diretamente**  —  
**Referências na matriz**  M7.6, M7.10  
[Abrir no painel](index.html#B48) · [Índice](#area0)

<a id="b49"></a>
### B49 · Decidir a meta de desempenho em hardware portátil

P1 · Validar · Porte M · render + plataforma

**Ponto de partida**  O plano anterior menciona hardware portátil no aceite. Resultados de uma GPU de mesa não caracterizam consumo ou restrição térmica nesse alvo.  
[`migration/god3-final/docs/blueprint/13-roadmap.md`](../migration/god3-final/docs/blueprint/13-roadmap.md)

**Trabalho**  Se o portátil entrar na matriz, executar a rota a frio e após aquecimento com perfil de energia registrado. Conferir controlador, escala de texto, suspensão, retomada e latência.

**Aceite**  Anexar tempo de quadro, temperatura disponível e autonomia observada com duração da amostra. Se não houver aparelho ou meta aprovada, manter a linha explicitamente sem suporte medido.

**Depende de**  [E29](CATALOGO.md#e29) · [R03](CATALOGO.md#r03)  
**Libera diretamente**  —  
**Referências na matriz**  M7.7  
[Abrir no painel](index.html#B49) · [Índice](#area0)

<a id="e28"></a>
### E28 · Reexecutar o teste prolongado de Waterworks

P1 · Validar · Porte G · waterworks + trogon

**Ponto de partida**  O plano histórico M7.1 especifica várias sementes, ao menos 10 mil passos por mundo sem janela e quatro horas com janela em lavapipe e na GPU de referência. Um ensaio isolado de áudio não cobre o jogo completo.  
[`migration/god3-final/docs/blueprint/13-roadmap.md`](../migration/god3-final/docs/blueprint/13-roadmap.md)

**Trabalho**  Adaptar a rota à candidata e repetir abertura, troca de mundo, gravação, carregamento e encerramento. Medir goroutines, heap após coleta, memória gráfica e falhas por ciclo após aquecimento.

**Aceite**  Anexar séries temporais e resultados das três modalidades. Nenhuma goroutine da partida sobrevive ao encerramento. Memória estabiliza na faixa documentada para a rota ou o relatório identifica o primeiro ciclo de crescimento.

**Depende de**  [E11](CATALOGO.md#e11)  
**Libera diretamente**  [E29](CATALOGO.md#e29)  
**Referências na matriz**  M7.1  
[Abrir no painel](index.html#E28) · [Índice](#area0)

<a id="e35"></a>
### E35 · Decidir a publicação por plataforma com provas da candidata

P1 · Validar · Porte M · trogon

**Ponto de partida**  Os módulos têm versões independentes e o SDK registra a combinação testada. O plano histórico admite recorte Linux enquanto as demais homologações seguem abertas. É preciso declarar o alcance efetivo de cada entrega.  
[`m13-m16/trogon/docs/versions.md`](../m13-m16/trogon/docs/versions.md)

**Trabalho**  Reunir matriz, inventário, regressões, guias de uso e mudanças de API. Ensaiar em ambiente limpo um projeto gerado pelo modelo do SDK, com edição, recuperação, execução de cenário e empacotamento com e sem go.work. Exigir também as provas específicas das plataformas e funcionalidades anunciadas, como E23 para Linux e E15 para rede entre máquinas.

**Aceite**  O relatório decide publicar ou reter por alvo e aponta a evidência ou o bloqueio correspondente. A amostra pública anterior compila ou cada quebra tem instrução testada de atualização. Artefatos e notas identificam a mesma revisão e excluem do suporte as combinações sem prova.

**Depende de**  [E05](CATALOGO.md#e05) · [E06](CATALOGO.md#e06) · [E27](CATALOGO.md#e27) · [E29](CATALOGO.md#e29) · [E30](CATALOGO.md#e30) · [E31](CATALOGO.md#e31) · [E33](CATALOGO.md#e33) · [R02](CATALOGO.md#r02) · [B25](CATALOGO.md#b25) · [B26](CATALOGO.md#b26) · [E23](CATALOGO.md#e23)  
**Libera diretamente**  —  
**Referências na matriz**  M7.8  
[Abrir no painel](index.html#E35) · [Índice](#area0)


<a id="area5"></a>
## M8

<a id="b07"></a>
### B07 · Validar as costuras do terreno em movimento na RTX

P1 · Validar · Porte M · worlds + render

**Ponto de partida**  Os recortes de terreno e o passeio do SDK permitem variar o detalhe por distância.  
[`worlds/patches.go`](../worlds/patches.go)

**Trabalho**  Percorrer uma borda em diagonal e alternar a distância de visão entre dois níveis. Comparar posições e normais dos vértices comuns, incluindo o caso de quatro vizinhos.

**Aceite**  A aresta coincide em ambas as direções, sem fresta visível ou quadro de chão ausente. Guardar captura lenta, chamadas de desenho, memória e tempos na RTX.

**Depende de**  [R01](CATALOGO.md#r01)  
**Libera diretamente**  [B08](CATALOGO.md#b08) · [W40](CATALOGO.md#w40)  
**Referências na matriz**  M8-03, M8-06, WORLDS-01  
[Abrir no painel](index.html#B07) · [Índice](#area0)

<a id="b08"></a>
### B08 · Provar a edição de terreno pelo inspetor

P1 · Integrar · Porte M · editor + worlds

**Ponto de partida**  Há geração no editor e o mundo pode ser derivado a partir de parâmetros. A edição deve chegar à vista jogável.  
[`m11-m12/editor/procgraph/generate.go`](../m11-m12/editor/procgraph/generate.go)

**Trabalho**  Alterar semente e distância de visão separadamente. Cancelar uma regeneração longa, salvar a seguinte e abrir novamente com uma edição manual bloqueada.

**Aceite**  A vista atualiza o terreno sem editar triângulos. Desfazer uma vez restaura os parâmetros e o resultado anterior. Recarga e cancelamento preservam a edição manual.

**Depende de**  [B07](CATALOGO.md#b07) · [B04](CATALOGO.md#b04)  
**Libera diretamente**  [B36](CATALOGO.md#b36)  
**Referências na matriz**  M8-05  
[Abrir no painel](index.html#B08) · [Índice](#area0)

<a id="w17"></a>
### W17 · Preservar alterações locais durante a regeneração

P1 · Integrar · Porte G · worlds

**Ponto de partida**  O módulo de mundos possui alterações locais e o passeio usa terreno gerado. Uma estrada modificada pode invalidar um objeto posicionado antes da mudança.  
[`worlds/patches.go`](../worlds/patches.go)

**Trabalho**  Associar as alterações a IDs e revisões do gerador. Aplicar exclusões, deslocamentos e objetos extras ao reabrir células, registrando conflitos quando a origem desaparecer.

**Aceite**  Mover um marco e excluir uma árvore, sair da região e regressar. As duas mudanças persistem após reiniciar e uma origem removida produz um conflito identificável sem apagar a alteração.

**Depende de**  [W16](CATALOGO.md#w16) · [B09](CATALOGO.md#b09)  
**Libera diretamente**  [B36](CATALOGO.md#b36)  
**Referências na matriz**  Extensão do plano  
[Abrir no painel](index.html#W17) · [Índice](#area0)

<a id="w18"></a>
### W18 · Gerenciar várias fontes de carregamento de mundo

P1 · Parcial · Porte G · worlds

**Ponto de partida**  O passeio já percorre terreno carregado por região. Uma câmera remota ou uma missão ativa pode precisar de outra região simultaneamente.  
[`m13-m16/trogon/cmd/internal/tour/tour.go`](../m13-m16/trogon/cmd/internal/tour/tour.go)

**Trabalho**  Unir pedidos por célula, dar prioridade ao caminho do jogador e manter referências independentes por solicitante. Medir filas, memória e custo de atualização com orçamento configurável.

**Aceite**  Separar e reunir dois solicitantes, teleportar um deles e remover o outro durante a carga. Cada célula compartilhada é criada uma vez e o conjunto residente retorna ao limite após esvaziar a fila.

**Depende de**  —  
**Libera diretamente**  [W19](CATALOGO.md#w19) · [W28](CATALOGO.md#w28)  
**Referências na matriz**  M8-02  
[Abrir no painel](index.html#W18) · [Índice](#area0)

<a id="w19"></a>
### W19 · Preservar entidades entre interiores e exterior

P1 · Integrar · Porte G · worlds

**Ponto de partida**  Waterworks guarda o estado de salas ausentes por identidade. A geração de interiores e a residência do terreno têm ciclos de vida próprios.  
[`waterworks/game/session/residency.go`](../waterworks/game/session/residency.go)

**Trabalho**  Transferir entidades por passagens com um único proprietário e salvar o estado das regiões inativas. Adiar a travessia até que o destino tenha chão, colisão e caminho carregados.

**Aceite**  Levar um objeto através da porta, descarregar o exterior e restaurar em ambos os lados. O objeto existe uma única vez e a volta preserva a porta, o inventário e o destino.

**Depende de**  [W18](CATALOGO.md#w18)  
**Libera diretamente**  —  
**Referências na matriz**  M3.11, M4a.9, M4a.15  
[Abrir no painel](index.html#W19) · [Índice](#area0)

<a id="w20"></a>
### W20 · Medir precisão a grande distância da origem

P2 · Investigar · Porte G · worlds

**Ponto de partida**  O passeio faz comparações de estado. Essas comparações permitem investigar a precisão dos contatos quando se desloca toda a cena.  
[`m13-m16/trogon/cmd/internal/tour/exact_test.go`](../m13-m16/trogon/cmd/internal/tour/exact_test.go)

**Trabalho**  Executar o mesmo trajeto perto da origem e a distâncias crescentes, inclusive negativas. Medir o primeiro desvio e experimentar coordenadas locais por célula se houver perda significativa.

**Aceite**  Publicar o maior deslocamento testado sem mudança no tick de contato ou na célula visitada. Se houver mudança de origem, comparar também a restauração durante a travessia.

**Depende de**  —  
**Libera diretamente**  —  
**Referências na matriz**  Extensão do plano  
[Abrir no painel](index.html#W20) · [Índice](#area0)

<a id="w28"></a>
### W28 · Ligar caminhos em níveis sobrepostos e regiões parciais

P1 · Parcial · Porte G · navigation

**Ponto de partida**  A navegação une grades e admite trajetos parciais. Uma ponte sobre uma estrada exige distinguir duas posições com as mesmas coordenadas horizontais.  
[`navigation/stitch.go`](../navigation/stitch.go)

**Trabalho**  Identificar os níveis por região e conexão, marcando custo, direção e altura transitável. Recalcular o trecho afetado ao mudar a residência ou bloquear uma passagem.

**Aceite**  O agente sob a ponte só alcança o tabuleiro pelo acesso permitido. Descarregar o destino produz uma rota parcial segura e recarregá-lo completa o trajeto sem atravessar degraus proibidos.

**Depende de**  [W18](CATALOGO.md#w18) · [W24](CATALOGO.md#w24)  
**Libera diretamente**  —  
**Referências na matriz**  M3.7  
[Abrir no painel](index.html#W28) · [Índice](#area0)

<a id="w40"></a>
### W40 · Conferir o passeio do SDK com e sem janela

P1 · Validar · Porte M · trogon + worlds

**Ponto de partida**  TestTour e TestTourSeeds já exercitam o terreno gerado sem janela. O comando de demonstração permite comparar o hash em execução visível.  
[`m13-m16/trogon/cmd/internal/tour/tour_test.go`](../m13-m16/trogon/cmd/internal/tour/tour_test.go)

**Trabalho**  Rodar o percurso com as mesmas sementes, variando a quantidade de trabalhadores. Restaurar no cruzamento de uma borda e comparar o resultado com o modo -tour -ci do programa de janela. Incluir um corpo rígido cruzando a costura e verificar que adicionar solo não reconstrói a fase.

**Aceite**  Cada marco é alcançado sem queda nem degrau acima da capacidade do agente. O hash final e o conjunto de regiões no mesmo tick coincidem entre execuções. Com o agente parado na mesma célula, não há reconstrução do solo.

**Depende de**  [B07](CATALOGO.md#b07)  
**Libera diretamente**  [B19](CATALOGO.md#b19) · [B24](CATALOGO.md#b24) · [W29](CATALOGO.md#w29)  
**Referências na matriz**  M8-01, M8-02, M8-04, M8-06  
[Abrir no painel](index.html#W40) · [Índice](#area0)


<a id="area6"></a>
## M9

<a id="b18"></a>
### B18 · Reproduzir um personagem montado a partir de um preset

P1 · Validar · Porte M · characters + SDK

**Ponto de partida**  A personagem tem partes, pose e expressões. É necessário conferir o caminho completo do componente até o quadro.  
[`characters/character.go`](../characters/character.go)

**Trabalho**  Instanciar o mesmo preset duas vezes com expressões diferentes. Reproduzir e comparar os IDs das partes, juntas, pesos e posição do corpo depois de restaurar o estado.

**Aceite**  As duas instâncias mantêm poses independentes. Os mesmos ticks reproduzem os pesos de referência. Remover uma peça obrigatória produz erro explicável antes de desenhar.

**Depende de**  —  
**Libera diretamente**  [A16](CATALOGO.md#a16) · [B19](CATALOGO.md#b19) · [B21](CATALOGO.md#b21) · [W26](CATALOGO.md#w26) · [W38](CATALOGO.md#w38) · [R66](CATALOGO.md#r66)  
**Referências na matriz**  M9-01, CHARACTERS-02, M3.6  
[Abrir no painel](index.html#B18) · [Índice](#area0)

<a id="b19"></a>
### B19 · Medir pés e pelve em terreno irregular

P1 · Validar · Porte M · animation + física

**Ponto de partida**  O passeio e a multidão fornecem piso e personagens para testar o apoio.  
[`m13-m16/trogon/cmd/internal/crowd`](../m13-m16/trogon/cmd/internal/crowd)

**Trabalho**  Medir por fase da passada o afastamento vertical e o deslizamento de cada pé em rampa, degrau e borda. Comparar hash do centro físico com ajuste visual ligado e desligado.

**Aceite**  A pelve acompanha a inclinação dentro dos limites do rig. O pé em apoio permanece dentro da tolerância definida no arquivo de teste. O ajuste não desloca o corpo simulado.

**Depende de**  [B18](CATALOGO.md#b18) · [W40](CATALOGO.md#w40)  
**Libera diretamente**  [B20](CATALOGO.md#b20)  
**Referências na matriz**  M9-02  
[Abrir no painel](index.html#B19) · [Índice](#area0)

<a id="b20"></a>
### B20 · Assinar a travessia de cem personagens

P1 · Validar · Porte M · SDK + QA

**Ponto de partida**  A demonstração reúne multidão, variações de aparência e uma fala. Há números de referência e ressalvas visuais.  
[`m13-m16/trogon/cmd/internal/crowd`](../m13-m16/trogon/cmd/internal/crowd)

**Trabalho**  Reproduzir o roteiro completo com cem pessoas e oito aparências. Registrar destino por agente, o início da fala aos dez segundos, oclusões, sobreposição de braços e alcance das sombras.

**Aceite**  Todos chegam pela malha navegável. Revisor avalia fala, transições e conflitos em vídeo. Uma falha continua aberta com intervalo de quadros, versão e semente.

**Depende de**  [B19](CATALOGO.md#b19) · [W29](CATALOGO.md#w29) · [R66](CATALOGO.md#r66) · [W38](CATALOGO.md#w38)  
**Libera diretamente**  —  
**Referências na matriz**  M9-04, M9-06  
[Abrir no painel](index.html#B20) · [Índice](#area0)

<a id="w26"></a>
### W26 · Integrar queda física à multidão em movimento

P2 · Integrar · Porte G · physics

**Ponto de partida**  TestSomebodyFalls verifica a transição entre pose e corpo físico. A cena com cem pessoas acrescenta rotas, vizinhos e troca de região durante a queda.  
[`m13-m16/trogon/cmd/internal/crowd/fall_test.go`](../m13-m16/trogon/cmd/internal/crowd/fall_test.go)

**Trabalho**  Acionar a queda em personagens identificados, suspender sua locomoção e recompor a rota quando recuperarem o apoio. Limitar corpos ativos e registrar o custo de quedas simultâneas.

**Aceite**  Derrubar um personagem e depois um grupo entre os cem. Salvar durante a queda e conferir continuidade da posição, recuperação de cada rota e liberação dos corpos após o retorno.

**Depende de**  [B18](CATALOGO.md#b18)  
**Libera diretamente**  —  
**Referências na matriz**  M9-05  
[Abrir no painel](index.html#W26) · [Índice](#area0)

<a id="w29"></a>
### W29 · Resolver congestionamentos em passagens estreitas

P1 · Parcial · Porte G · navigation

**Ponto de partida**  Na multidão, um pedestre bloqueado pode esperar e voltar. Isso mantém a cena em movimento, mas pode impedir a chegada ao objetivo.  
[`m13-m16/trogon/cmd/internal/crowd/crowd.go`](../m13-m16/trogon/cmd/internal/crowd/crowd.go)

**Trabalho**  Distinguir impedimento temporário de rota impossível. Experimentar fila com prioridade por tempo de espera, passagem alternada e desvio local compatível com o raio do agente.

**Aceite**  Cruzar fluxos opostos em uma passagem nas sementes 1, 7 e 42. Medir chegadas, colisões, retornos e espera máxima. Todos os agentes com passagem livre ao fim da fila devem chegar na mesma ordem a cada repetição.

**Depende de**  [W40](CATALOGO.md#w40)  
**Libera diretamente**  [B20](CATALOGO.md#b20)  
**Referências na matriz**  M9-04  
[Abrir no painel](index.html#W29) · [Índice](#area0)

<a id="w33"></a>
### W33 · Reduzir o custo da simulação de personagens distantes

P2 · Investigar · Porte G · ai

**Ponto de partida**  A multidão oferece um cenário de cem personagens e medições de custo. Decisões de rota e percepção também consomem tempo fora do campo de visão.  
[`m13-m16/trogon/cmd/internal/crowd/bench_test.go`](../m13-m16/trogon/cmd/internal/crowd/bench_test.go)

**Trabalho**  Medir custos por atividade e testar frequências por distância e importância. Manter eventos de missão e prazos em ticks, distribuindo consultas caras e restaurando o nível completo antes de uma interação.

**Aceite**  Comparar a referência e a variante com as mesmas sementes. Publicar tempo p95 por atividade, chegadas, eventos perdidos e erro de posição nas transições, recusando a variante se perder eventos de missão.

**Depende de**  [R66](CATALOGO.md#r66)  
**Libera diretamente**  —  
**Referências na matriz**  Extensão do plano  
[Abrir no painel](index.html#W33) · [Índice](#area0)

<a id="w38"></a>
### W38 · Validar inteligibilidade e sincronismo da fala na cena

P1 · Parcial · Porte M · audio3d

**Ponto de partida**  A multidão sincroniza a fala com ajustes de velocidade de até 3%. O roteiro relata 20 ms de desvio com quadros irregulares e dificuldade para distinguir algumas palavras.  
[`m13-m16/trogon/cmd/internal/crowd/sound.go`](../m13-m16/trogon/cmd/internal/crowd/sound.go)

**Trabalho**  Capturar a frase em ritmo regular e irregular, com pausas e retomadas. Comparar cada marcador de som à pose correspondente e pedir a ouvintes que transcrevam a fala sem legenda.

**Aceite**  Publicar o desvio máximo e p95 em milissegundos, as palavras confundidas e a gravação por condição. Corrigir deriva acumulada e repetir a transcrição dos trechos alterados.

**Depende de**  [B18](CATALOGO.md#b18)  
**Libera diretamente**  [B20](CATALOGO.md#b20)  
**Referências na matriz**  M9-06, CHARACTERS-02  
[Abrir no painel](index.html#W38) · [Índice](#area0)


<a id="area7"></a>
## M10

<a id="b22"></a>
### B22 · Validar o transporte com falhas determinísticas

P1 · Validar · Porte M · netcode + SDK

**Ponto de partida**  O demonstrador de rede e o ensaio UDP não cobrem sozinhos todas as classes de falha da fila original.  
[`m13-m16/trogon/cmd/internal/together`](../m13-m16/trogon/cmd/internal/together)

**Trabalho**  Repetir atraso, perda, duplicação e troca de ordem com semente fixa. Verificar autenticação e confidencialidade no transporte Go, descarte de pacote inválido e limites de fila.

**Aceite**  A mesma semente repete o padrão. Pacote alterado não aplica comando, não encerra o par e não excede os limites de alocação registrados. Guardar a captura sanitizada.

**Depende de**  [E02](CATALOGO.md#e02)  
**Libera diretamente**  [B23](CATALOGO.md#b23) · [E15](CATALOGO.md#e15)  
**Referências na matriz**  M10-02  
[Abrir no painel](index.html#B22) · [Índice](#area0)

<a id="b23"></a>
### B23 · Medir o custo de corrigir uma previsão errada

P1 · Validar · Porte M · netcode + desempenho

**Ponto de partida**  O modo de dois jogadores permite comparar comandos confirmados e estado previsto.  
[`m13-m16/trogon/cmd/internal/together`](../m13-m16/trogon/cmd/internal/together)

**Trabalho**  Introduzir mudança de direção atrasada, retomar o último estado confirmado e simular novamente. Medir custo por tick, número de passos dentro do quadro e correção visual.

**Aceite**  O estado corrigido coincide com a execução sem atraso. Informar quantos ticks cabem no orçamento escolhido e como o cliente recupera atrasos maiores sem repetir efeitos.

**Depende de**  [B22](CATALOGO.md#b22) · [E14](CATALOGO.md#e14)  
**Libera diretamente**  [B24](CATALOGO.md#b24)  
**Referências na matriz**  M10-03  
[Abrir no painel](index.html#B23) · [Índice](#area0)

<a id="b24"></a>
### B24 · Completar a partida com entrada tardia e retorno

P1 · Validar · Porte M · SDK + rede

**Ponto de partida**  M10 combina o passeio de terreno com a sessão de dois jogadores. M14 amplia o ensaio de transporte e reconexão.  
[`m13-m16/trogon/cmd/internal/together`](../m13-m16/trogon/cmd/internal/together)

**Trabalho**  Entrar após a partida começar, sair durante a travessia de célula e retornar sob atraso e perda. Executar um segundo caso com divergência deliberada. Usar amd64 e ARM64 físicos, 100 ms de atraso e 5% de perda.

**Aceite**  Anfitrião e cliente convergem no mesmo tick confirmado e visitam os marcos. O controle negativo informa primeiro tick e componente divergentes. Guardar logs dos dois lados.

**Depende de**  [B23](CATALOGO.md#b23) · [E15](CATALOGO.md#e15) · [W40](CATALOGO.md#w40) · [E18](CATALOGO.md#e18)  
**Libera diretamente**  —  
**Referências na matriz**  M10-05  
[Abrir no painel](index.html#B24) · [Índice](#area0)

<a id="e14"></a>
### E14 · Confirmar determinismo em ARM64 físico

P1 · Validar · Porte M · editor + trogon

**Ponto de partida**  A CI prevê replay-arm64 em executor ARM para repositório público. O registro local inclui QEMU. A configuração do trabalho sozinha não confirma a execução nativa da candidata.  
[`m13-m16/trogon/.github/workflows/ci.yml`](../m13-m16/trogon/.github/workflows/ci.yml)

**Trabalho**  Repetir os replays gravados e as provas de física em amd64 e arm64 físicos com a mesma revisão, comandos e sementes. Publicar identificação da CPU, compilador, modo de execução e hashes intermediários.

**Aceite**  Os 1.200 passos da rota gravada e os 180 passos de TestPolygonBodyReplay concordam entre arquiteturas. Indicar o primeiro passo divergente em falha e manter emulação em coluna separada.

**Depende de**  [E03](CATALOGO.md#e03)  
**Libera diretamente**  [B23](CATALOGO.md#b23) · [E15](CATALOGO.md#e15)  
**Referências na matriz**  M10-01, M7.4  
[Abrir no painel](index.html#E14) · [Índice](#area0)

<a id="e17"></a>
### E17 · Separar efeitos confirmados de passos reprocessados

P1 · Parcial · Porte G · trogon

**Ponto de partida**  Session.Replaying distingue reprocessamento da simulação. Consumidores ainda precisam decidir como tratar som, partículas, pontuação e gravações quando uma previsão muda.  
[`m13-m16/trogon/netcode/rollback/rollback.go`](../m13-m16/trogon/netcode/rollback/rollback.go)

**Trabalho**  Criar exemplo com identidade de evento por passo e entidade, confirmação e cancelamento de efeitos previstos. Medir custo de restaurar o estado e repetir comandos sob atraso e rajadas de perda.

**Aceite**  O roteiro com correção de previsão produz a mesma pontuação e hash da execução sem previsão. Cada evento confirmado é gravado uma vez, o efeito invalidado é retirado e o relatório inclui duração máxima de reprocessamento.

**Depende de**  [E02](CATALOGO.md#e02)  
**Libera diretamente**  —  
**Referências na matriz**  M10-03  
[Abrir no painel](index.html#E17) · [Índice](#area0)


<a id="area8"></a>
## M11

<a id="b25"></a>
### B25 · Reavaliar as quatro diferenças visuais na RTX

Regressões históricas · P1 · Validar · Porte M · render + QA

**Ponto de partida**  Há divergências históricas em m2-room-probe, m2-room-noprobe, m3-gi e m2-error-fixed. Os testes de novas funções não substituem essas quatro referências.  
[`m13-m16/trogon/docs/upstream/README.md`](../m13-m16/trogon/docs/upstream/README.md)

**Trabalho**  Executar cada grupo em processo novo na RTX e em lavapipe. Guardar imagem, diferença ampliada e comparação por passe. Investigar o primeiro passe divergente antes de qualquer troca de referência.

**Aceite**  Aplicar os dois cortes históricos, no máximo 36 pixels com diferença acima de 8 e SSIM mínimo de 0,990. Manter cada desvio aberto até explicar e revisar a imagem.

**Depende de**  [R01](CATALOGO.md#r01)  
**Libera diretamente**  [E35](CATALOGO.md#e35)  
**Referências na matriz**  Extensão do plano  
[Abrir no painel](index.html#B25) · [Índice](#area0)

<a id="b26"></a>
### B26 · Repetir ciclos de criação e liberação de instâncias Vulkan

Regressões históricas · P1 · Validar · Porte M · GPU + plataforma

**Ponto de partida**  Com wgpu v0.35.6, a solicitação 19 de adaptador falhou na NVIDIA. O ensaio de referência concluiu 32 ciclos em lavapipe.  
[`m13-m16/trogon/docs/upstream/README.md`](../m13-m16/trogon/docs/upstream/README.md)

**Trabalho**  Repetir 32 ciclos por processo com a versão fixada e com a candidata em ambos os adaptadores. Registrar retornos, memória, objetos vivos e fila final após destruir a janela.

**Aceite**  Todos os ciclos devolvem adaptador válido sem crescimento persistente de objetos. Se ocorrer falha, guardar o primeiro índice e o caso mínimo, sem reiniciar para esconder a falha.

**Depende de**  [R01](CATALOGO.md#r01)  
**Libera diretamente**  [E35](CATALOGO.md#e35) · [R06](CATALOGO.md#r06)  
**Referências na matriz**  Extensão do plano  
[Abrir no painel](index.html#B26) · [Índice](#area0)

<a id="b45"></a>
### B45 · Validar a conversão HDR para ambiente e a execução longa com pele

P1 · Validar · Porte M · render + assets

**Ponto de partida**  O plano histórico pede um ambiente assado a partir de HDR e uma prova prolongada de material físico, incluindo malha animada.  
[`migration/god3-final/docs/blueprint/13-roadmap.md`](../migration/god3-final/docs/blueprint/13-roadmap.md)

**Trabalho**  Converter ambiente com direção e intensidade conhecidas. Comparar a sonda com o céu de controle e manter as cenas estática e animada por trinta minutos cada na GPU de referência.

**Aceite**  Pontos luminosos mantêm direção e faixa linear antes do mapeamento. Registrar evolução de memória, imagens no início e no fim e ausência de falha do dispositivo.

**Depende de**  [R43](CATALOGO.md#r43) · [E08](CATALOGO.md#e08)  
**Libera diretamente**  —  
**Referências na matriz**  M3.13, M3.16  
[Abrir no painel](index.html#B45) · [Índice](#area0)

<a id="r01"></a>
### R01 · Fixar a referência gráfica reproduzível

Medição · P0 · Integrar · Porte M · render + SDK

**Ponto de partida**  A última comparação de Waterworks usou Xvfb antes dos ajustes finais. Um ensaio dividiu CPU com compilações.  
[`m11-m12/render/docs/native-shaders.md`](../m11-m12/render/docs/native-shaders.md)

**Trabalho**  Identificar árvore, diferenças locais, módulos efetivos, cache, preset, resolução, MSAA, rota, energia, driver e monitor. Compilar as duas variantes antes de medir e gravar o manifesto.

**Aceite**  Duas instalações repetem a mesma rota e a mesma configuração. Um campo ausente invalida a comparação, sem apagar o dado bruto.

**Depende de**  [E01](CATALOGO.md#e01)  
**Libera diretamente**  [B06](CATALOGO.md#b06) · [B07](CATALOGO.md#b07) · [B25](CATALOGO.md#b25) · [B26](CATALOGO.md#b26) · [R02](CATALOGO.md#r02) · [R03](CATALOGO.md#r03) · [R04](CATALOGO.md#r04) · [R06](CATALOGO.md#r06) · [R07](CATALOGO.md#r07) · [R08](CATALOGO.md#r08) · [R09](CATALOGO.md#r09) · [R10](CATALOGO.md#r10) · [R12](CATALOGO.md#r12) · [R14](CATALOGO.md#r14) · [R16](CATALOGO.md#r16) · [R17](CATALOGO.md#r17) · [R18](CATALOGO.md#r18) · [R21](CATALOGO.md#r21) · [R29](CATALOGO.md#r29) · [R36](CATALOGO.md#r36) · [R55](CATALOGO.md#r55) · [R59](CATALOGO.md#r59) · [R66](CATALOGO.md#r66)  
**Referências na matriz**  Extensão do plano  
[Abrir no painel](index.html#R01) · [Índice](#area0)

<a id="r02"></a>
### R02 · Medir a cauda de latência em tela física

Medição · P0 · Validar · Porte M · render + Waterworks

**Ponto de partida**  As medianas antigas de intervalo p99 foram 57,906 e 59,275 ms. A diferença não prova ganho nem regressão sustentável.  
[`m11-m12/render/docs/native-shaders.md`](../m11-m12/render/docs/native-shaders.md)

**Trabalho**  Alternar referência e candidata em ordem AB e BA com aquecimento igual, sem compilação paralela. Gravar intervalos, tempo de CPU de desenho, memória, imagens e travadas por sala. Separar execução fria e quente.

**Aceite**  Publicar seis pares propostos válidos, todos os valores atípicos e a mediana de cada grupo. Repetir sessões contaminadas, informar motivo e não misturar monitor e Xvfb.

**Depende de**  [R01](CATALOGO.md#r01)  
**Libera diretamente**  [E35](CATALOGO.md#e35)  
**Referências na matriz**  M3-02, M3.14, M7.7  
[Abrir no painel](index.html#R02) · [Índice](#area0)

<a id="r03"></a>
### R03 · Medir do comando à apresentação

Medição · P1 · Parcial · Porte G · platform + render

**Ponto de partida**  O intervalo de atualização só mede parte da experiência. O item M3-02 pede a cadeia completa nas três primeiras salas.  
[`m11-m12/render/window/frame.go`](../m11-m12/render/window/frame.go)

**Trabalho**  Correlacionar evento, tick, extração, fila, submissão e apresentação por ID. Distinguir registro de apresentação de emissão física de luz. Separar VSync e janela sem sincronização.

**Aceite**  Por sala, obter p50, p95, p99, dispersão e ticks por quadro. Mostrar indisponível quando o backend não confirmar apresentação e nunca contar um quadro descartado como exibido.

**Depende de**  [R01](CATALOGO.md#r01)  
**Libera diretamente**  [B49](CATALOGO.md#b49) · [R05](CATALOGO.md#r05)  
**Referências na matriz**  M3-02, U21  
[Abrir no painel](index.html#R03) · [Índice](#area0)

<a id="r04"></a>
### R04 · Atribuir custo de GPU por passe

Medição · P1 · Proposta · Porte G · gpu + render

**Ponto de partida**  O controlador de resolução espera uma duração externa. O tempo gasto enviando comandos não mede todo o trabalho da GPU.  
[`m11-m12/render/passes.go`](../m11-m12/render/passes.go)

**Trabalho**  Verificar suporte a consultas de tempo em cada backend, gravar pares por passe e consumir resultados atrasados em anel. Tratar relógio inválido, consultas perdidas e fila saturada.

**Aceite**  Um passe pesado eleva seu próprio custo. A captura sem suporte não bloqueia a fila nem inventa valor. Registrar custo do instrumento desligado e ligado.

**Depende de**  [R01](CATALOGO.md#r01)  
**Libera diretamente**  [A34](CATALOGO.md#a34) · [R05](CATALOGO.md#r05) · [R20](CATALOGO.md#r20) · [R28](CATALOGO.md#r28) · [R40](CATALOGO.md#r40) · [R43](CATALOGO.md#r43) · [R46](CATALOGO.md#r46) · [R64](CATALOGO.md#r64)  
**Referências na matriz**  Extensão do plano  
[Abrir no painel](index.html#R04) · [Índice](#area0)

<a id="r05"></a>
### R05 · Inspecionar uma travada do jogo até o passe

Medição · P1 · Proposta · Porte G · diagnostics + Studio

**Ponto de partida**  Há estatísticas e contadores separados. É preciso correlacionar o quadro ruim com as decisões que o antecederam.  
[`m11-m12/render/render.go`](../m11-m12/render/render.go)

**Trabalho**  Criar trilhas de CPU, GPU, carregamento, GC e apresentação. Exportar recorte com IDs do pacote, modo e tamanho interno sem caminhos privados. Permitir saltar ao primeiro evento anômalo.

**Aceite**  Injetar compilação lenta, pausa de simulação e saturação de GPU em ensaios separados. Um segundo desenvolvedor identifica as três causas a partir dos registros.

**Depende de**  [R03](CATALOGO.md#r03) · [R04](CATALOGO.md#r04)  
**Libera diretamente**  —  
**Referências na matriz**  M5.1  
[Abrir no painel](index.html#R05) · [Índice](#area0)

<a id="r06"></a>
### R06 · Definir quem cria e quem libera o dispositivo da janela

Dispositivos · P1 · Investigar · Porte G · platform + gpu + render

**Ponto de partida**  Platform cria o dispositivo da janela. Render adota os recursos e verifica os limites concedidos. A API fixada não oferece fábrica pública para a troca direta.  
[`m11-m12/render/window/window.go`](../m11-m12/render/window/window.go)

**Trabalho**  Propor interface de criação com contrato de ciclo de vida, seleção do adaptador e thread. Prototipar em ramo isolado. Manter a adoção atual se o ganho não compensar a alteração de Platform.

**Aceite**  Demonstrar criação, falha parcial, destruição, fechamento duplo seguro e recuperação em janela e sem janela. Registrar decisão técnica e propriedade de cada recurso.

**Depende de**  [R01](CATALOGO.md#r01) · [B26](CATALOGO.md#b26)  
**Libera diretamente**  —  
**Referências na matriz**  Extensão do plano  
[Abrir no painel](index.html#R06) · [Índice](#area0)

<a id="r07"></a>
### R07 · Provar paridade entre janela e execução sem janela

Dispositivos · P1 · Validar · Porte M · render + platform

**Ponto de partida**  O teste compara limites e recursos Vulkan. Xvfb e uma placa física medem aspectos diferentes.  
[`m13-m16/trogon/cmd/internal/integration/vulkan_linux_test.go`](../m13-m16/trogon/cmd/internal/integration/vulkan_linux_test.go)

**Trabalho**  Rodar na mesma placa e driver, com e sem janela. Registrar IDs, limites, recursos opcionais, escala e modo de apresentação. Repetir após mover a janela e recriar a superfície.

**Aceite**  TestVulkanWindowMatchesHeadless passa sem pular. Divergência de adaptador abre resultado inconclusivo. A restauração mantém o dispositivo válido e sem fallback silencioso.

**Depende de**  [R01](CATALOGO.md#r01)  
**Libera diretamente**  [R11](CATALOGO.md#r11) · [R27](CATALOGO.md#r27)  
**Referências na matriz**  Extensão do plano  
[Abrir no painel](index.html#R07) · [Índice](#area0)

<a id="r08"></a>
### R08 · Certificar Direct3D 12 em Windows físico

Dispositivos · P0 · Validar · Porte G · gpu + render

**Ponto de partida**  HLSL foi gerado. Esse resultado não demonstra aceitação pelo compilador de Windows nem igualdade de pixels no hardware.  
[`m11-m12/render/native_shader_test.go`](../m11-m12/render/native_shader_test.go)

**Trabalho**  Executar a seleção explícita dx12, sem fallback, comparar WGSL e o caminho SPIR-V em WARP e placa física em relatórios separados. Exercitar compute, morfos, MSAA, perda e retorno do foco.

**Aceite**  TestDX12BuiltinParity e TestDX12CrossBitCount passam no adaptador declarado. Guardar imagens e erros da camada de depuração. WARP não encerra a tarefa física.

**Depende de**  [R01](CATALOGO.md#r01)  
**Libera diretamente**  [R13](CATALOGO.md#r13) · [R15](CATALOGO.md#r15)  
**Referências na matriz**  M7.9  
[Abrir no painel](index.html#R08) · [Índice](#area0)

<a id="r09"></a>
### R09 · Certificar Metal em Mac físico

Dispositivos · P0 · Validar · Porte G · gpu + render

**Ponto de partida**  Há histórico de vazamento e limites em dispositivos virtuais Apple. O estado atual em hardware real segue sem prova.  
[`m13-m16/trogon/docs/upstream/1-metal-blockptr-leak.md`](../m13-m16/trogon/docs/upstream/1-metal-blockptr-leak.md)

**Trabalho**  Rodar em Apple Silicon, confrontar o caminho padrão e o experimental. Medir memória após ciclos de criação, troca de tamanho, recarga e encerramento. Conferir vínculos visíveis a mais de um estágio.

**Aceite**  TestMetalBuiltinParity e TestMetalCrossBitCount passam. A memória estabiliza após aquecimento, sem objetos vivos indevidos. Registrar versão do macOS, chip e instrumentos.

**Depende de**  [R01](CATALOGO.md#r01)  
**Libera diretamente**  [R13](CATALOGO.md#r13)  
**Referências na matriz**  M7.9  
[Abrir no painel](index.html#R09) · [Índice](#area0)

<a id="r10"></a>
### R10 · Expandir cobertura Vulkan além da RTX

Dispositivos · P1 · Validar · Porte G · render + QA

**Ponto de partida**  Há resultados locais em lavapipe e RTX 3070 Ti. Outros fornecedores precisam de evidência da revisão atual.  
[`m13-m16/trogon/docs/platforms.md`](../m13-m16/trogon/docs/platforms.md)

**Trabalho**  Repetir raster, transparência, computação, multidraw, compressão de texturas e limites em Intel integrada e AMD. Gravar diferenças de capacidade e escolher o caminho reduzido quando necessário.

**Aceite**  Cada célula publicada traz modelo, driver, sistema, recursos, imagens e resultado da rota. Nenhum teste pulado recebe selo de aprovação.

**Depende de**  [R01](CATALOGO.md#r01)  
**Libera diretamente**  —  
**Referências na matriz**  Extensão do plano  
[Abrir no painel](index.html#R10) · [Índice](#area0)

<a id="r11"></a>
### R11 · Cobrir perda real de dispositivo e de superfície

Dispositivos · P1 · Parcial · Porte G · render + platform

**Ponto de partida**  O plugin reconstrói o renderizador e preserva volumes de pós-processamento. O teste de recuperação injeta falhas.  
[`m11-m12/render/recover.go`](../m11-m12/render/recover.go)

**Trabalho**  Estender ao retorno de suspensão, mudança de monitor, minimização e superfície inválida. Regerar recursos derivados, invalidar handles antigos e reconstruir o controlador de resolução.

**Aceite**  Após recuperação o mundo tem o mesmo hash, materiais, aparência e HUD retornam. Duas tentativas consecutivas frustradas mostram a tela de erro sem laço infinito.

**Depende de**  [R07](CATALOGO.md#r07)  
**Libera diretamente**  —  
**Referências na matriz**  Extensão do plano  
[Abrir no painel](index.html#R11) · [Índice](#area0)

<a id="r12"></a>
### R12 · Verificar sincronização entre miniaturas e apresentação

Dispositivos · P1 · Validar · Porte M · render + gpu

**Ponto de partida**  O envio Vulkan fora da tela protege semáforos da imagem da janela. Há mais combinações de uso de superfície que um quadro trivial.  
[`m11-m12/render/wgpu/swapchain.go`](../m11-m12/render/wgpu/swapchain.go)

**Trabalho**  Alternar leitura de pixels, upload, miniatura, resolve MSAA, janela sem desenho, resize e apresentação na mesma fila. Ativar camadas de validação no laboratório.

**Aceite**  Nenhuma espera infinita, apresentação dupla ou advertência de sincronização. Confirmar consumo do semáforo apenas pelo envio que usa a superfície.

**Depende de**  [R01](CATALOGO.md#r01)  
**Libera diretamente**  —  
**Referências na matriz**  U1  
[Abrir no painel](index.html#R12) · [Índice](#area0)

<a id="r13"></a>
### R13 · Decidir a promoção do caminho SPIR-V nos outros backends

Shaders · P1 · Parcial · Porte M · render + shader

**Ponto de partida**  Os 62 módulos embutidos chegam aos escritores HLSL e MSL. Em DX12 e Metal a opção continua experimental. Projetos e recargas ficam em WGSL.  
[`m11-m12/render/internal/builtinshader/compile.go`](../m11-m12/render/internal/builtinshader/compile.go)

**Trabalho**  Comparar compilação fria, número de variantes, tempo de primeira imagem e erros nativos por família de GPU. Definir ativação gradual por backend com opção de reversão.

**Aceite**  Só trocar o padrão de um backend com imagens e custos aceitos nele. Uma recarga inválida mantém o último programa válido e explica arquivo e linha.

**Depende de**  [R08](CATALOGO.md#r08) · [R09](CATALOGO.md#r09)  
**Libera diretamente**  —  
**Referências na matriz**  Extensão do plano  
[Abrir no painel](index.html#R13) · [Índice](#area0)

<a id="r14"></a>
### R14 · Remover a necessidade de reduzir OpBitCount localmente

Shaders · P2 · Parcial · Porte M · shader + render

**Ponto de partida**  A expansão por operações inteiras cobre o caso escalar u32 usado pelos morfos. Tipos com sinal ou vetores ainda usam a alternativa WGSL.  
[`m11-m12/render/internal/builtinshader/bitcount.go`](../m11-m12/render/internal/builtinshader/bitcount.go)

**Trabalho**  Adicionar suporte tipado ao leitor compartilhado, testar largura, sinal e vetores. Comparar módulos antes de escolher entre a regra local e a versão do leitor.

**Aceite**  A matriz de tipos passa na leitura e nos dois escritores. Comparar as 65.600 entradas com referência de CPU e repetir os testes de morfos. Retirar a regra local só após atualizar as versões.

**Depende de**  [R01](CATALOGO.md#r01)  
**Libera diretamente**  —  
**Referências na matriz**  Extensão do plano  
[Abrir no painel](index.html#R14) · [Índice](#area0)

<a id="r15"></a>
### R15 · Investigar a geração direta de DXIL

Shaders · P2 · Investigar · Porte X · shader + gpu

**Ponto de partida**  A opção GOGPU_DX12_DXIL é independente da tradução para HLSL. O estudo anterior falhou em iluminação e compute.  
[`m11-m12/render/docs/native-shaders.md`](../m11-m12/render/docs/native-shaders.md)

**Trabalho**  Guardar exemplos mínimos de cada falha, distinguir erro de emissão, validação e criação de pipeline. Comparar com a rota HLSL e identificar quais casos justificam manter o experimento.

**Aceite**  Publicar a matriz por estágio e uma decisão. Liberar a opção para jogo apenas com o corpus aprovado e teste de imagem em Windows.

**Depende de**  [R08](CATALOGO.md#r08)  
**Libera diretamente**  —  
**Referências na matriz**  Extensão do plano  
[Abrir no painel](index.html#R15) · [Índice](#area0)

<a id="r16"></a>
### R16 · Persistir cache de pipelines com invalidação correta

Shaders · P1 · Parcial · Porte G · gpu + render

**Ponto de partida**  O compartilhamento atual evita recompilar fontes iguais dentro de um renderizador. Isso não garante reutilização após reiniciar o processo.  
[`m11-m12/render/builtin_modules.go`](../m11-m12/render/builtin_modules.go)

**Trabalho**  Avaliar cache do driver e suporte a serialização. Chavear por adaptador, driver, compilador, fonte expandida, layout, formatos e amostragem. Escrever atomicamente e limitar tamanho.

**Aceite**  Medir primeira cena fria e quente. Arquivo truncado, troca de driver e alteração de include recompilam sem fechar o jogo. Registrar acertos, descartes e tempo poupado.

**Depende de**  [R01](CATALOGO.md#r01)  
**Libera diretamente**  —  
**Referências na matriz**  U23, M6.7  
[Abrir no painel](index.html#R16) · [Índice](#area0)

<a id="r17"></a>
### R17 · Antecipar variantes antes da primeira aparição

Shaders · P1 · Parcial · Porte M · render + assets

**Ponto de partida**  PrewarmBuiltins cobre variantes padrão e pode incluir as de aparência. Materiais e efeitos opcionais dependem da configuração da cena.  
[`m11-m12/render/prewarm_test.go`](../m11-m12/render/prewarm_test.go)

**Trabalho**  Capturar combinações usadas durante rotas, gerar manifesto por pacote e carregar por orçamento antes da próxima sala. Não pré-compilar o produto cartesiano de opções.

**Aceite**  Rota já aquecida não compila no quadro de entrada de uma sala. Variante inesperada aparece no relatório com origem e custo. A memória respeita o limite definido para o ensaio.

**Depende de**  [R01](CATALOGO.md#r01)  
**Libera diretamente**  —  
**Referências na matriz**  M6.7  
[Abrir no painel](index.html#R17) · [Índice](#area0)

<a id="r18"></a>
### R18 · Recolher recursos de cenas descarregadas

Memória · P1 · Parcial · Porte G · scenerender + assets

**Ponto de partida**  O próprio extrator registra que uploads sem instância podem permanecer até o encerramento.  
[`m11-m12/render/scenerender/plugin.go`](../m11-m12/render/scenerender/plugin.go)

**Trabalho**  Contabilizar referências de mundos, prefabs, prévias e pacotes ainda em voo. Liberar após confirmação da GPU, com tolerância curta para reentrada e cancelamento.

**Aceite**  Alternar duas salas e uma prévia por 100 ciclos propostos. Os recursos retornam ao patamar estável, sem usar ID liberado nem perder dados de uma vista ativa.

**Depende de**  [R01](CATALOGO.md#r01)  
**Libera diretamente**  [R19](CATALOGO.md#r19) · [R39](CATALOGO.md#r39)  
**Referências na matriz**  Extensão do plano  
[Abrir no painel](index.html#R18) · [Índice](#area0)

<a id="r19"></a>
### R19 · Gerir residência de texturas e mips

Memória · P1 · Parcial · Porte G · render + assets

**Ponto de partida**  O limite de VRAM já pode descartar mips altos durante upload. Falta planejar a volta do detalhe conforme uso.  
[`m11-m12/render/render.go`](../m11-m12/render/render.go)

**Trabalho**  Medir densidade projetada, pedir níveis gradualmente, priorizar vistas principais e manter mips mínimos. Controlar filas por bytes e evitar oscilação no limite.

**Aceite**  Aproximar, afastar e atravessar portal com orçamento apertado. A textura melhora quando há espaço, sem repetição de uploads em repouso. Registrar pico temporário e permanência.

**Depende de**  [R18](CATALOGO.md#r18)  
**Libera diretamente**  [R41](CATALOGO.md#r41) · [R42](CATALOGO.md#r42)  
**Referências na matriz**  U22, U22-budget, M4b.8, M7.2  
[Abrir no painel](index.html#R19) · [Índice](#area0)

<a id="r20"></a>
### R20 · Ligar resolução dinâmica à medição do aplicativo

Memória · P1 · Parcial · Porte M · render + SDK

**Ponto de partida**  O controlador opera em 50%, 75% e 100% de cada dimensão. A aplicação ainda fornece o custo de quadro.  
[`m11-m12/render/dynamic_resolution.go`](../m11-m12/render/dynamic_resolution.go)

**Trabalho**  Consumir amostra válida após leitura, excluir espera de apresentação e aquecimento. Disponibilizar orçamento e teto, indicar escala efetiva e restaurar modo manual ao desligar.

**Aceite**  Induzir carga sustentada, pico único e recuperação. Só a primeira deve baixar qualidade de forma estável. A escala sobe conforme a política, sem mudar HUD, picking nem estado da simulação.

**Depende de**  [R04](CATALOGO.md#r04)  
**Libera diretamente**  [R34](CATALOGO.md#r34) · [R65](CATALOGO.md#r65)  
**Referências na matriz**  Extensão do plano  
[Abrir no painel](index.html#R20) · [Índice](#area0)

<a id="r21"></a>
### R21 · Dar aos volumes uma representação na cena

Pós-processamento · P1 · Integrar · Porte M · core + render

**Ponto de partida**  SetPostProcess recebe uma aparência global e volumes em memória. A demonstração constrói tudo em Go.  
[`m11-m12/render/postprocess.go`](../m11-m12/render/postprocess.go)

**Trabalho**  Registrar um componente de cena com GUID, forma, parâmetros, peso, prioridade e transição. Guardar a transformação no mundo e definir como tratar escala não uniforme e rotação de caixa. Manter schema_version 1.

**Aceite**  Caixa, esfera, volume desativado e parâmetros extremos salvam e reabrem. Forma ambígua, número não finito e propriedade fora do intervalo geram erro com a entidade e preservam o documento.

**Depende de**  [R01](CATALOGO.md#r01)  
**Libera diretamente**  [R22](CATALOGO.md#r22)  
**Referências na matriz**  Extensão do plano  
[Abrir no painel](index.html#R21) · [Índice](#area0)

<a id="r22"></a>
### R22 · Extrair volumes sem contaminar mundos e câmeras

Pós-processamento · P1 · Integrar · Porte G · scenerender + render

**Ponto de partida**  PostProcessAt amostra por posição, mas a lista configurada pertence ao renderizador. Studio, jogo e miniatura podem dividir o dispositivo.  
[`m11-m12/render/scenerender/plugin.go`](../m11-m12/render/scenerender/plugin.go)

**Trabalho**  Separar os conjuntos por mundo e vista no pacote extraído. Ordenar por prioridade e um desempate persistente. Copiar ao publicar, reaproveitar buffers quando a revisão não muda e tratar câmera sem volume.

**Aceite**  Duas cenas sobrepostas em coordenadas idênticas mantêm tratamentos distintos. Reordenar entidades não altera a imagem. Remover um volume ou sair de Play limpa só o conjunto afetado.

**Depende de**  [R21](CATALOGO.md#r21)  
**Libera diretamente**  [R23](CATALOGO.md#r23) · [R24](CATALOGO.md#r24) · [R62](CATALOGO.md#r62)  
**Referências na matriz**  Extensão do plano  
[Abrir no painel](index.html#R22) · [Índice](#area0)

<a id="r23"></a>
### R23 · Editar o volume diretamente no Studio

Pós-processamento · P1 · Proposta · Porte G · editor

**Ponto de partida**  A cena de demonstração troca cores em execução. Faltam ferramentas para o autor posicionar e revisar essas áreas.  
[`m11-m12/editor/studio/viewport.go`](../m11-m12/editor/studio/viewport.go)

**Trabalho**  Criar comando de inclusão, contorno da área interna e zona de transição, alças de tamanho e campos numéricos. Mostrar câmeras afetadas, peso final e botão de comparação temporária. Integrar teclado, leitor de tela e diário.

**Aceite**  Criar sem código uma caixa fria e uma esfera quente. Arrastar continuamente resulta em um único desfazer. Comparar, salvar, fechar, reabrir e repetir a rota sem diferenças inesperadas.

**Depende de**  [R22](CATALOGO.md#r22) · [A01](CATALOGO.md#a01)  
**Libera diretamente**  [R24](CATALOGO.md#r24) · [R25](CATALOGO.md#r25)  
**Referências na matriz**  Extensão do plano  
[Abrir no painel](index.html#R23) · [Índice](#area0)

<a id="r24"></a>
### R24 · Provar a transição em movimento e em captura

Pós-processamento · P1 · Validar · Porte M · QA + render

**Ponto de partida**  Há verificações de pixels, bordas, sobreposição, prewarm e restauração. Os três PNGs da demonstração usam grades fixas na mesma câmera.  
[`m11-m12/render/postprocess_test.go`](../m11-m12/render/postprocess_test.go)

**Trabalho**  Gravar percurso amostrado desde fora até dentro da região, incluindo canto da caixa, centro da esfera e empate. Repetir em software e Vulkan com FXAA e escala reduzida.

**Aceite**  Comparar valores interpolados com referência independente para os pesos 0, 0,5 e 1. O percurso inverso coincide, o HUD não muda e desligar o efeito restaura os bytes de referência no mesmo dispositivo.

**Depende de**  [R22](CATALOGO.md#r22) · [R23](CATALOGO.md#r23)  
**Libera diretamente**  [R65](CATALOGO.md#r65)  
**Referências na matriz**  Extensão do plano  
[Abrir no painel](index.html#R24) · [Índice](#area0)

<a id="r25"></a>
### R25 · Reutilizar perfis de cor e sobrescrever campos

Pós-processamento · P2 · Proposta · Porte M · editor + assets

**Ponto de partida**  Cada volume atual substitui a aparência completa segundo seu peso, inclusive parâmetros iguais a zero.  
[`m11-m12/render/postprocess.go`](../m11-m12/render/postprocess.go)

**Trabalho**  Introduzir perfil compartilhado por GUID com substituições explícitas por propriedade, prévia e comando para restaurar herança. Definir cor neutra e ciclo de edição de referências ausentes.

**Aceite**  Dois ambientes compartilham contraste. Um substitui somente a saturação. Editar o perfil atualiza ambos sem desfazer a exceção, e remover o perfil mostra o diagnóstico correto.

**Depende de**  [R23](CATALOGO.md#r23)  
**Libera diretamente**  [R26](CATALOGO.md#r26)  
**Referências na matriz**  Extensão do plano  
[Abrir no painel](index.html#R25) · [Índice](#area0)

<a id="r26"></a>
### R26 · Importar tabelas de transformação de cor

Pós-processamento · P2 · Proposta · Porte G · assets + render

**Ponto de partida**  A correção atual é paramétrica com faixas de luminância. Produções podem precisar de uma transformação preparada fora do motor.  
[`m11-m12/render/shaders/grade.wgsl`](../m11-m12/render/shaders/grade.wgsl)

**Trabalho**  Definir domínio e espaço de cor, tamanho suportado e ordem dos eixos de uma LUT 3D. Validar na importação, prever textura achatada para backend limitado e ajustar intensidade.

**Aceite**  A tabela identidade preserva a rampa dentro da tolerância registrada. Uma tabela de troca de canais coincide com referência de CPU. Entrada malformada não substitui a última versão.

**Depende de**  [R25](CATALOGO.md#r25)  
**Libera diretamente**  —  
**Referências na matriz**  Extensão do plano  
[Abrir no painel](index.html#R26) · [Índice](#area0)

<a id="r27"></a>
### R27 · Definir uma cadeia de saída HDR de ponta a ponta

Pós-processamento · P2 · Proposta · Porte X · platform + render

**Ponto de partida**  Há alvo HDR interno e conversão para apresentação. Essa etapa não certifica saída HDR em um monitor.  
[`m11-m12/render/shaders/post.wgsl`](../m11-m12/render/shaders/post.wgsl)

**Trabalho**  Negociar formato e espaço da superfície. Mapear luminância, branco da interface, metadados e retorno SDR por monitor. Tratar mudanças de tela e capturas separadamente.

**Aceite**  Calibrar em monitor compatível, conferir padrões de preto e recorte, legibilidade e captura SDR. Ao voltar a monitor SDR, a cena não fica lavada nem a interface estoura.

**Depende de**  [R07](CATALOGO.md#r07)  
**Libera diretamente**  —  
**Referências na matriz**  Extensão do plano  
[Abrir no painel](index.html#R27) · [Índice](#area0)

<a id="r28"></a>
### R28 · Estender exposição e câmera física

Pós-processamento · P2 · Parcial · Porte G · render + editor

**Ponto de partida**  A lente já mede exposição em grade, suaviza a adaptação e usa foco e abertura. O modo Low retira profundidade de campo.  
[`m11-m12/render/lens.go`](../m11-m12/render/lens.go)

**Trabalho**  Avaliar histograma com percentis, máscara de medição, trava de exposição e transição após corte. Exibir foco e zona nítida no visor, preservando a opção atual em baixo custo.

**Aceite**  Entrar e sair de uma sala com janela brilhante. Medir adaptação sem oscilação e resposta a um único pixel intenso. A trava mantém EV e uma câmera não usa histórico de outra.

**Depende de**  [R04](CATALOGO.md#r04)  
**Libera diretamente**  —  
**Referências na matriz**  Extensão do plano  
[Abrir no painel](index.html#R28) · [Índice](#area0)

<a id="r29"></a>
### R29 · Identificar a história de cada vista

Temporal · P1 · Proposta · Porte G · render + core

**Ponto de partida**  A pirâmide de profundidade usa histórico de visibilidade. Ainda é preciso definir a identidade temporal da imagem de câmera.  
[`m11-m12/render/targets.go`](../m11-m12/render/targets.go)

**Trabalho**  Introduzir ID estável por câmera e destino, matrizes anteriores sem jitter e razão de invalidação. Tratar corte, teleporte, troca de mundo, zoom brusco, resize e perda do dispositivo.

**Aceite**  Trocar a ordem de duas vistas em quadros seguidos não cruza históricos. Pausar, voltar no tempo e trocar resolução não reutiliza dados inválidos. Registrar motivos de descarte.

**Depende de**  [R01](CATALOGO.md#r01)  
**Libera diretamente**  [A28](CATALOGO.md#a28) · [R30](CATALOGO.md#r30) · [R45](CATALOGO.md#r45) · [R46](CATALOGO.md#r46) · [R52](CATALOGO.md#r52) · [R62](CATALOGO.md#r62)  
**Referências na matriz**  Extensão do plano  
[Abrir no painel](index.html#R29) · [Índice](#area0)

<a id="r30"></a>
### R30 · Gerar vetores de movimento de câmera e objetos rígidos

Temporal · P1 · Proposta · Porte G · render + core

**Ponto de partida**  A reconstrução precisa localizar onde um ponto visível estava no quadro anterior, inclusive quando o objeto se move com a câmera parada.  
[`m11-m12/render/shaders/mesh.wgsl`](../m11-m12/render/shaders/mesh.wgsl)

**Trabalho**  Definir convenção de sinal, unidade, profundidade reversa e escala interna. Guardar transformações anteriores por identidade de instância. Descrever fundo, objeto novo e superfície invisível.

**Aceite**  Cena estática dá vetor zero. Uma translação conhecida de oito pixels recupera direção e módulo. Movimento de câmera e movimento do objeto se cancelam no caso projetado. Exibir mapa de vetores.

**Depende de**  [R29](CATALOGO.md#r29)  
**Libera diretamente**  [R31](CATALOGO.md#r31) · [R32](CATALOGO.md#r32)  
**Referências na matriz**  Extensão do plano  
[Abrir no painel](index.html#R30) · [Índice](#area0)

<a id="r31"></a>
### R31 · Corrigir velocidade de pele, morfos e vegetação

Temporal · P2 · Proposta · Porte G · render + animation

**Ponto de partida**  O deslocamento de um vértice animado não se deduz da matriz rígida. Pele e morfos já são aplicados na geometria atual.  
[`m11-m12/render/shaders/skin.wgsl`](../m11-m12/render/shaders/skin.wgsl)

**Trabalho**  Preservar paletas e pesos anteriores com limite de memória. Reproduzir a mesma deformação do passe de cor. Marcar como inválidas trocas de topologia e instâncias sem estado anterior.

**Aceite**  Com câmera fixa e personagem falando, lábios, punhos e tecido têm movimento local. A troca de LOD não lança vetores pela tela. Medir custo por personagem no close e na multidão.

**Depende de**  [R30](CATALOGO.md#r30)  
**Libera diretamente**  [R33](CATALOGO.md#r33) · [R35](CATALOGO.md#r35)  
**Referências na matriz**  Extensão do plano  
[Abrir no painel](index.html#R31) · [Índice](#area0)

<a id="r32"></a>
### R32 · Implementar antisserrilhamento temporal em resolução nativa

Temporal · P2 · Proposta · Porte X · render

**Ponto de partida**  A referência oferece FXAA e MSAA. Nenhum desses modos acumula amostras de cor de quadros anteriores.  
[`m11-m12/render/antialias_test.go`](../m11-m12/render/antialias_test.go)

**Trabalho**  Adicionar jitter determinístico, reprojeção por velocidade e rejeição por profundidade. Limitar o histórico pela vizinhança e excluir HUD. Usar resolução nativa primeiro e preservar o modo espacial como saída segura.

**Aceite**  Comparar sequências de grades finas, texto 3D e objeto cruzando uma porta com referência superamostrada. Quantificar cintilação e persistência após oclusão. O primeiro quadro depois de um corte não mostra a cena anterior.

**Depende de**  [R30](CATALOGO.md#r30)  
**Libera diretamente**  [R33](CATALOGO.md#r33) · [R34](CATALOGO.md#r34)  
**Referências na matriz**  Extensão do plano  
[Abrir no painel](index.html#R32) · [Índice](#area0)

<a id="r33"></a>
### R33 · Tratar pixels sem histórico confiável

Temporal · P2 · Proposta · Porte G · render + effects

**Ponto de partida**  Vidro, faíscas e superfícies emissivas podem mudar cor sem corresponder ao movimento da superfície opaca.  
[`m11-m12/render/shaders/particle.wgsl`](../m11-m12/render/shaders/particle.wgsl)

**Trabalho**  Produzir máscara de reatividade e confiança para partículas, reflexos, cabelo e iluminação variável. Combinar com rejeição por desoclusão e visualizar o peso aceito.

**Aceite**  Uma faísca apagada não deixa trilha persistente. Uma face em movimento não perde detalhes na boca. Registrar comparação com a máscara ligada e desligada e custo de preenchimento.

**Depende de**  [R31](CATALOGO.md#r31) · [R32](CATALOGO.md#r32) · [A33](CATALOGO.md#a33)  
**Libera diretamente**  [R34](CATALOGO.md#r34)  
**Referências na matriz**  Extensão do plano  
[Abrir no painel](index.html#R33) · [Índice](#area0)

<a id="r34"></a>
### R34 · Reconstruir a imagem na resolução de saída

Temporal · P2 · Proposta · Porte X · render

**Ponto de partida**  A resolução dinâmica atual varia a quantidade de pixels internos. A ampliação atual não reconstrói detalhes com amostras de quadros anteriores.  
[`m11-m12/render/dynamic_resolution.go`](../m11-m12/render/dynamic_resolution.go)

**Trabalho**  Separar histórico em resolução nativa do raster interno, adaptar jitter e filtros à escala e invalidar regiões sem amostra. Medir nitidez sem acentuar halos e manter UI nativa.

**Aceite**  Executar transições 100→75→50→100% em panorâmica, corte e cena estática. Comparar qualidade, memória e tempo com escala espacial e quadro nativo. Sem histórico válido, retornar com segurança ao filtro espacial.

**Depende de**  [R20](CATALOGO.md#r20) · [R32](CATALOGO.md#r32) · [R33](CATALOGO.md#r33)  
**Libera diretamente**  —  
**Referências na matriz**  Extensão do plano  
[Abrir no painel](index.html#R34) · [Índice](#area0)

<a id="r35"></a>
### R35 · Desfoque de movimento por velocidade

Temporal · P2 · Proposta · Porte G · render + câmera

**Ponto de partida**  O efeito de foco segue distância. Desfoque por movimento exige trajetória e intervalo de exposição.  
[`m11-m12/render/lens.go`](../m11-m12/render/lens.go)

**Trabalho**  Configurar obturador, intensidade e teto de amostras. Rejeitar fundo atrás de primeiro plano por profundidade, manter HUD nítido e desativar durante pausa e corte.

**Aceite**  Objeto móvel borra apenas na direção do deslocamento. Um quadro parado ou obturador zero mantém a referência. Verificar em duas taxas de quadros e com a opção de acessibilidade desligando o efeito.

**Depende de**  [R31](CATALOGO.md#r31)  
**Libera diretamente**  —  
**Referências na matriz**  Extensão do plano  
[Abrir no painel](index.html#R35) · [Índice](#area0)

<a id="r36"></a>
### R36 · Medir descarte correto em cenas adversas

Geometria · P1 · Validar · Porte M · render + Waterworks

**Ponto de partida**  No corredor 6 foram descartados 95,3% de 42.074 meshlets com pixels preservados. A meta desse caso é no mínimo 70%.  
[`m11-m12/render/lod_test.go`](../m11-m12/render/lod_test.go)

**Trabalho**  Repetir na revisão candidata com percurso lateral, giro rápido, abertura de portas, câmera muito próxima e múltiplas vistas. Separar descarte por frustum, face e oclusão.

**Aceite**  No caso oficial comparar cada pixel com oclusão desligada e registrar o limiar. Nas variações não sumir geometria visível. Publicar contagens e verificar caminho sem multidraw.

**Depende de**  [R01](CATALOGO.md#r01)  
**Libera diretamente**  [R37](CATALOGO.md#r37) · [R38](CATALOGO.md#r38) · [R41](CATALOGO.md#r41)  
**Referências na matriz**  Extensão do plano  
[Abrir no painel](index.html#R36) · [Índice](#area0)

<a id="r37"></a>
### R37 · Descartar partes deformadas sem cortar o personagem

Geometria · P2 · Parcial · Porte G · render + animation

**Ponto de partida**  Malhas com pele ou morfos usam limites expandidos e podem ser desenhadas inteiras. Isso protege o resultado com mais trabalho de GPU.  
[`m11-m12/render/morph.go`](../m11-m12/render/morph.go)

**Trabalho**  Calcular envelopes conservadores por grupo de vértices e lista de articulações. Reavaliar limites de pesos extremos, poses negativas e LOD. Voltar ao desenho inteiro na dúvida.

**Aceite**  Varrer poses extremas contra desenho sem descarte, inclusive sombra e seleção. Nenhum pixel ou extremidade desaparece e a economia de triângulos supera o custo do cálculo na cena alvo.

**Depende de**  [R36](CATALOGO.md#r36)  
**Libera diretamente**  [R47](CATALOGO.md#r47)  
**Referências na matriz**  Extensão do plano  
[Abrir no painel](index.html#R37) · [Índice](#area0)

<a id="r38"></a>
### R38 · Gerar hierarquias de grupos de triângulos no bake

Geometria · P2 · Proposta · Porte X · assets + render

**Ponto de partida**  Já há níveis de detalhe e meshlets. O próximo passo é uma representação que permita refinar só partes necessárias da malha.  
[`m11-m12/render/lod.go`](../m11-m12/render/lod.go)

**Trabalho**  Agrupar triângulos espacialmente, calcular erro geométrico, simplificar preservando fronteiras e materiais e gerar páginas pequenas com pais de reserva. Começar por malhas rígidas.

**Aceite**  O mesmo arquivo gera a mesma hierarquia em duas árvores limpas. Validar erros, fronteiras e material por grupo. A representação mais grosseira sozinha desenha o objeto inteiro.

**Depende de**  [R36](CATALOGO.md#r36)  
**Libera diretamente**  [R39](CATALOGO.md#r39)  
**Referências na matriz**  Extensão do plano  
[Abrir no painel](index.html#R38) · [Índice](#area0)

<a id="r39"></a>
### R39 · Carregar páginas de geometria sob orçamento

Geometria · P2 · Proposta · Porte X · assets + render

**Ponto de partida**  LODs e visibilidade resolvem o que desenhar. A residência parcial precisa de seu próprio ciclo de pedidos, cancelamento e liberação.  
[`m11-m12/render/scenerender/uploads.go`](../m11-m12/render/scenerender/uploads.go)

**Trabalho**  Usar fila por importância projetada, manter pais até filhos completos, cancelar pedidos antigos e reciclar somente após liberação da GPU. Definir uma cota de memória temporária.

**Aceite**  Com cache menor que o conjunto de dados, teleportar e voltar sem buracos nem estouro. Medir latência até o detalhe, pico de memória e páginas descartadas sem uso.

**Depende de**  [R18](CATALOGO.md#r18) · [R38](CATALOGO.md#r38)  
**Libera diretamente**  [R40](CATALOGO.md#r40) · [R51](CATALOGO.md#r51)  
**Referências na matriz**  Extensão do plano  
[Abrir no painel](index.html#R39) · [Índice](#area0)

<a id="r40"></a>
### R40 · Selecionar detalhe virtual por erro em tela

Geometria · P3 · Proposta · Porte X · render + gpu

**Ponto de partida**  Há um caminho de compute para descarte. Uma hierarquia paginada requer escolher um conjunto coerente de nós a cada vista.  
[`m11-m12/render/shaders/cull.wgsl`](../m11-m12/render/shaders/cull.wgsl)

**Trabalho**  Percorrer a hierarquia por erro projetado, emitir comandos indiretos e realimentar faltas de página. Respeitar capacidade de buffers e usar seleção convencional em adaptadores limitados.

**Aceite**  Variação contínua de distância sem fendas nem duplicação de pais e filhos. Comparar silhueta e custo com LOD convencional. Manter a opção desligada onde for mais cara.

**Depende de**  [R39](CATALOGO.md#r39) · [R04](CATALOGO.md#r04)  
**Libera diretamente**  —  
**Referências na matriz**  Extensão do plano  
[Abrir no painel](index.html#R40) · [Índice](#area0)

<a id="r41"></a>
### R41 · Reduzir custo de distritos distantes e folhagem

Geometria · P2 · Proposta · Porte G · worlds + render

**Ponto de partida**  O custo em um mundo aberto também depende de objetos pequenos, transparência mascarada e chamadas por material.  
[`m11-m12/render/lod.go`](../m11-m12/render/lod.go)

**Trabalho**  Criar representações agregadas por célula e instâncias agrupadas. Se o conteúdo mudar, invalidar só os agregados afetados. Separar desenho distante das colisões de jogo.

**Aceite**  Percorrer limite de célula nos dois sentidos. Ausência de objetos duplicados, contagem de desenhos reduzida na vista distante, colisão e hashes inalterados.

**Depende de**  [R19](CATALOGO.md#r19) · [R36](CATALOGO.md#r36)  
**Libera diretamente**  [R42](CATALOGO.md#r42)  
**Referências na matriz**  Extensão do plano  
[Abrir no painel](index.html#R41) · [Índice](#area0)

<a id="r42"></a>
### R42 · Avaliar texturas virtuais de terreno

Geometria · P3 · Proposta · Porte X · assets + worlds + render

**Ponto de partida**  Mipmaps reduzem resolução do recurso inteiro. Terrenos extensos podem justificar uma residência espacial mais fina.  
[`m11-m12/render/shaders/material.wgsl`](../m11-m12/render/shaders/material.wgsl)

**Trabalho**  Testar paginação por mosaico com margem para filtragem, página superior sempre residente, retorno de demanda e cache por formato. Comparar com atlas e streaming de mips.

**Aceite**  Registrar memória, falhas, preenchimento e qualidade em voo rápido. Verificar costuras em fronteiras de bioma. Descartar a proposta se o custo não superar a solução simples.

**Depende de**  [R19](CATALOGO.md#r19) · [R41](CATALOGO.md#r41)  
**Libera diretamente**  —  
**Referências na matriz**  Extensão do plano  
[Abrir no painel](index.html#R42) · [Índice](#area0)

<a id="r43"></a>
### R43 · Construir uma galeria de referência para luz e materiais

Iluminação · P1 · Validar · Porte M · render + arte

**Ponto de partida**  A iluminação avalia materiais com fontes diretas e ambiente. Um quadro agradável não isola erros de energia ou escala.  
[`m11-m12/render/shaders/pbr.wgsl`](../m11-m12/render/shaders/pbr.wgsl)

**Trabalho**  Montar esfera de rugosidade variável, caixa difusa com parede vermelha, metal, vidro e exterior. Congelar exposição e separar irradiância, especular, sombra e composição.

**Aceite**  Guardar valores lineares em pontos fixos, imagens com legenda, modelo analítico simples e tempo por passe. Dobrar a fonte direta dobra sua contribuição linear antes do mapeamento de tons.

**Depende de**  [R04](CATALOGO.md#r04)  
**Libera diretamente**  [B45](CATALOGO.md#b45) · [R44](CATALOGO.md#r44) · [R47](CATALOGO.md#r47) · [R48](CATALOGO.md#r48) · [R49](CATALOGO.md#r49) · [R52](CATALOGO.md#r52) · [R53](CATALOGO.md#r53) · [R56](CATALOGO.md#r56) · [R57](CATALOGO.md#r57) · [R58](CATALOGO.md#r58) · [R61](CATALOGO.md#r61) · [R63](CATALOGO.md#r63)  
**Referências na matriz**  Extensão do plano  
[Abrir no painel](index.html#R43) · [Índice](#area0)

<a id="r44"></a>
### R44 · Atualizar irradiância ao mover luzes e portas

Iluminação · P2 · Parcial · Porte G · render + mundos

**Ponto de partida**  O renderizador envia um volume de irradiância versionado à GPU. A versão permite reutilizar o dado estático.  
[`m11-m12/render/gi.go`](../m11-m12/render/gi.go)

**Trabalho**  Marcar regiões afetadas por alterações de geometria, materiais emissivos ou luz. Escalonar a atualização de sondas por importância, com teto de trabalho e visualização de idade.

**Aceite**  Abrir uma porta ilumina a sala vizinha. Fechá-la elimina a luz indireta dentro do prazo configurado. Câmera parada e cena imóvel deixam de atualizar sondas.

**Depende de**  [R43](CATALOGO.md#r43)  
**Libera diretamente**  [R45](CATALOGO.md#r45)  
**Referências na matriz**  Extensão do plano  
[Abrir no painel](index.html#R44) · [Índice](#area0)

<a id="r45"></a>
### R45 · Conter vazamento de luz indireta e estabilizar transições

Iluminação · P2 · Proposta · Porte G · render

**Ponto de partida**  O volume inicial é a referência para comparar a solução dinâmica proposta.  
[`m11-m12/render/shaders/lit.wgsl`](../m11-m12/render/shaders/lit.wgsl)

**Trabalho**  Ponderar sondas por visibilidade, distância, normal e confiança. Realocar amostras dentro de paredes. Invalidar o histórico em teleporte, troca de nível ou corte.

**Aceite**  Em duas caixas separadas medir luminância na face escura, ruído no tempo e atraso após acender a luz. A solução reduz o vazamento frente à interpolação simples sem apagar a abertura.

**Depende de**  [R44](CATALOGO.md#r44) · [R29](CATALOGO.md#r29)  
**Libera diretamente**  —  
**Referências na matriz**  Extensão do plano  
[Abrir no painel](index.html#R45) · [Índice](#area0)

<a id="r46"></a>
### R46 · Combinar reflexos em tela, sondas e traçado

Iluminação · P2 · Proposta · Porte G · render

**Ponto de partida**  Há mapas de ambiente e um caminho computacional de raios. Uma superfície pode refletir conteúdo fora da tela.  
[`m11-m12/render/env.go`](../m11-m12/render/env.go)

**Trabalho**  Traçar na profundidade hierárquica, calcular confiança por espessura, rugosidade e borda. Resolver falhas com sonda local ou raio segundo o perfil. Exibir a origem por pixel.

**Aceite**  Mover uma coluna para fora do enquadramento não zera seu reflexo de forma abrupta. Registrar erro na borda, cobertura de cada fonte e custo contra o espelho de controle.

**Depende de**  [R04](CATALOGO.md#r04) · [R29](CATALOGO.md#r29)  
**Libera diretamente**  [R48](CATALOGO.md#r48) · [R60](CATALOGO.md#r60) · [R63](CATALOGO.md#r63)  
**Referências na matriz**  Extensão do plano  
[Abrir no painel](index.html#R46) · [Índice](#area0)

<a id="r47"></a>
### R47 · Incluir personagens deformados nos raios

Iluminação · P2 · Parcial · Porte G · render + animação

**Ponto de partida**  O traçado por computação ignora instâncias com pele ou morfos.  
[`m11-m12/render/raytrace.go`](../m11-m12/render/raytrace.go)

**Trabalho**  Comparar proxy articulado, atualização dos limites da árvore e reconstrução parcial a partir de vértices deformados. Estimar o custo por personagem próximo e expor quedas de qualidade.

**Aceite**  Uma mão animada oclui a luz e surge no espelho na pose correta. O modo econômico indica quantos objetos usaram proxy. O cenário rígido mantém seu resultado.

**Depende de**  [R37](CATALOGO.md#r37) · [R43](CATALOGO.md#r43)  
**Libera diretamente**  —  
**Referências na matriz**  Extensão do plano  
[Abrir no painel](index.html#R47) · [Índice](#area0)

<a id="r48"></a>
### R48 · Avaliar consultas de raios em hardware

Iluminação · P3 · Investigar · Porte X · GPU + render

**Ponto de partida**  O caminho por computação usa árvores de aceleração em dois níveis e oferece uma referência portátil.  
[`m11-m12/render/raytrace.go`](../m11-m12/render/raytrace.go)

**Trabalho**  Medir disponibilidade na biblioteca GPU, custo de construção e atualização, compactação e suporte por adaptador. Isolar a extensão em uma opção detectada em execução.

**Aceite**  Comparar acertos de um conjunto de raios congelado, tempo total e memória em duas classes de GPU. Sem a capacidade, a mesma cena abre com o traçado portátil. Arquivar a decisão se o ganho não compensar.

**Depende de**  [R43](CATALOGO.md#r43) · [R46](CATALOGO.md#r46)  
**Libera diretamente**  —  
**Referências na matriz**  Extensão do plano  
[Abrir no painel](index.html#R48) · [Índice](#area0)

<a id="r49"></a>
### R49 · Tornar previsível a saturação de luzes e sombras

Iluminação · P1 · Parcial · Porte M · render

**Ponto de partida**  A seleção limita luzes e reserva mais faces para uma fonte pontual do que para um foco.  
[`m11-m12/render/lights.go`](../m11-m12/render/lights.go)

**Trabalho**  Expor contagens por região, seleção, motivo da exclusão e faces ocupadas. Aplicar desempate estável e testar uma zona de transição para luzes próximas do corte.

**Aceite**  Testar limite menos um, limite e limite mais um. Permutar entradas preserva a seleção equivalente. Uma câmera parada não alterna sombras entre fontes empatadas.

**Depende de**  [R43](CATALOGO.md#r43)  
**Libera diretamente**  [R50](CATALOGO.md#r50)  
**Referências na matriz**  Extensão do plano  
[Abrir no painel](index.html#R49) · [Índice](#area0)

<a id="r50"></a>
### R50 · Estabilizar sombras em movimento e a longa distância

Iluminação · P2 · Parcial · Porte G · render

**Ponto de partida**  Há cascatas solares, ajuste de viés e sombras locais. O alcance e o custo afetam a multidão.  
[`m11-m12/render/shaders/shadow.wgsl`](../m11-m12/render/shaders/shadow.wgsl)

**Trabalho**  Ajustar projeção à grade de texels, mesclar a fronteira, calibrar viés por inclinação e permitir filtro por perfil. Produzir sobreposição de cascatas e resolução efetiva.

**Aceite**  Percorrer uma rampa com cerca fina e pés em contato. Medir deslocamento, cintilação e perda de contato no limite de cada cascata, com o mesmo orçamento de mapas.

**Depende de**  [R49](CATALOGO.md#r49)  
**Libera diretamente**  [R51](CATALOGO.md#r51)  
**Referências na matriz**  Extensão do plano  
[Abrir no painel](index.html#R50) · [Índice](#area0)

<a id="r51"></a>
### R51 · Prototipar sombras paginadas por demanda

Iluminação · P3 · Investigar · Porte X · render + GPU

**Ponto de partida**  O caminho atual distribui mapas finitos. A necessidade de páginas deve ser medida em um distrito denso.  
[`m11-m12/render/lights.go`](../m11-m12/render/lights.go)

**Trabalho**  Projetar demanda a partir da profundidade, alocar páginas com limite fixo, invalidar por objeto e luz. Manter uma representação grosseira quando houver falta de páginas.

**Aceite**  Em cena parada, a segunda captura reutiliza páginas. Mover um oclusor invalida a região correta. Sob pressão nenhuma área fica sem sombra por falha de alocação. Comparar com R50.

**Depende de**  [R50](CATALOGO.md#r50) · [R39](CATALOGO.md#r39)  
**Libera diretamente**  —  
**Referências na matriz**  Extensão do plano  
[Abrir no painel](index.html#R51) · [Índice](#area0)

<a id="r52"></a>
### R52 · Espalhar luz em neblina volumétrica local

Atmosfera · P2 · Proposta · Porte G · render + arte

**Ponto de partida**  A névoa atual depende da altura e considera o sol. O primeiro componente do mundo prevalece.  
[`m11-m12/render/shaders/fog.wgsl`](../m11-m12/render/shaders/fog.wgsl)

**Trabalho**  Acumular densidade local em uma grade de câmera, integrar espalhamento de luzes com sombras, compor em profundidade e limitar histórico nas desoclusões.

**Aceite**  Uma lanterna atravessa a névoa apenas na sala definida. Parede interrompe o feixe e o corte de câmera limpa o rastro. Perfil básico reproduz a névoa atual.

**Depende de**  [R29](CATALOGO.md#r29) · [R43](CATALOGO.md#r43)  
**Libera diretamente**  [R54](CATALOGO.md#r54)  
**Referências na matriz**  Extensão do plano  
[Abrir no painel](index.html#R52) · [Índice](#area0)

<a id="r53"></a>
### R53 · Sincronizar céu, exposição e ciclo solar

Atmosfera · P2 · Proposta · Porte G · render + mundos

**Ponto de partida**  O céu é desenhado separadamente. Uma alteração de hora precisa também chegar à iluminação e às sondas.  
[`m11-m12/render/shaders/sky.wgsl`](../m11-m12/render/shaders/sky.wgsl)

**Trabalho**  Definir hora da simulação, direção solar, turbidez e atualização amortizada dos mapas de ambiente. Gravar amanhecer, meio-dia e crepúsculo com o mesmo relógio.

**Aceite**  Restaurar um horário recupera a direção, a sombra e o céu correspondentes. A passagem pela meia-noite é contínua e pausar a simulação não move o sol.

**Depende de**  [R43](CATALOGO.md#r43)  
**Libera diretamente**  [R54](CATALOGO.md#r54)  
**Referências na matriz**  Extensão do plano  
[Abrir no painel](index.html#R53) · [Índice](#area0)

<a id="r54"></a>
### R54 · Experimentar nuvens com sombra e clima regional

Atmosfera · P3 · Investigar · Porte X · render + arte

**Ponto de partida**  A etapa parte do céu e da névoa. O custo de volumes de grande extensão precisa ser demonstrado.  
[`m11-m12/render/shaders/sky.wgsl`](../m11-m12/render/shaders/sky.wgsl)

**Trabalho**  Comparar camadas texturizadas com marcha de raios em resolução reduzida. Derivar vento e cobertura de um campo comum sem alterar a simulação pelo tempo de quadro.

**Aceite**  Duas rotas com a mesma hora e semente encontram a mesma frente. Medir ruído no horizonte, atraso da sombra, VRAM e custo no pior enquadramento. Preservar céu simples.

**Depende de**  [R52](CATALOGO.md#r52) · [R53](CATALOGO.md#r53)  
**Libera diretamente**  —  
**Referências na matriz**  Extensão do plano  
[Abrir no painel](index.html#R54) · [Índice](#area0)

<a id="r55"></a>
### R55 · Aplicar morfos a materiais com shader próprio

Materiais · P1 · Parcial · Porte G · render + materiais

**Ponto de partida**  O caminho padrão deforma antes da pele. O material personalizado desenha a forma de base.  
[`m11-m12/render/morph.go`](../m11-m12/render/morph.go)

**Trabalho**  Compartilhar o contrato de vértices entre programas padrão e personalizados. Validar os atributos e sinalizar incompatibilidade antes de trocar o pipeline.

**Aceite**  Comparar silhueta, seleção, profundidade, sombra e sonda em pesos negativo, zero e positivo. Um shader inválido mantém a última versão funcional.

**Depende de**  [R01](CATALOGO.md#r01)  
**Libera diretamente**  [R57](CATALOGO.md#r57)  
**Referências na matriz**  Extensão do plano  
[Abrir no painel](index.html#R55) · [Índice](#area0)

<a id="r56"></a>
### R56 · Oferecer camadas de material com limites de custo

Materiais · P2 · Proposta · Porte G · render + editor

**Ponto de partida**  A avaliação de materiais serve de base ao grafo de autoria. A composição de várias camadas multiplica variantes.  
[`m11-m12/render/shaders/material.wgsl`](../m11-m12/render/shaders/material.wgsl)

**Trabalho**  Definir entradas tipadas para base, normal, verniz e máscara. Compartilhar amostras, eliminar ramos constantes e mostrar o custo estimado antes de compilar.

**Aceite**  Reabrir uma superfície de pintura molhada preserva o resultado no Studio e no jogo. Uma camada de peso zero gera a imagem de controle. Excesso de recursos aponta o nó.

**Depende de**  [R43](CATALOGO.md#r43) · [A03](CATALOGO.md#a03)  
**Libera diretamente**  —  
**Referências na matriz**  Extensão do plano  
[Abrir no painel](index.html#R56) · [Índice](#area0)

<a id="r57"></a>
### R57 · Diferenciar pele, olhos, cabelo e tecido por distância

Materiais · P2 · Proposta · Porte G · render + personagens

**Ponto de partida**  O ensaio de multidão e os morfos dão uma referência de pose. A qualidade do material precisa de avaliação separada.  
[`m11-m12/render/shaders/pbr.wgsl`](../m11-m12/render/shaders/pbr.wgsl)

**Trabalho**  Experimentar difusão de pele em tela, reflexo de córnea, anisotropia de mechas e brilho de tecido. Prever representação simplificada e transição por tamanho projetado.

**Aceite**  Revisor compara perfil, contraluz e giro sob três luzes. Registrar custo de um rosto e cem figuras. Silhueta do cabelo continua coerente durante a troca.

**Depende de**  [R43](CATALOGO.md#r43) · [R55](CATALOGO.md#r55)  
**Libera diretamente**  —  
**Referências na matriz**  Extensão do plano  
[Abrir no painel](index.html#R57) · [Índice](#area0)

<a id="r58"></a>
### R58 · Ordenar translucência e resolver refração

Materiais · P2 · Parcial · Porte G · render

**Ponto de partida**  Partículas aditivas, transparências e superfícies opacas precisam se combinar em uma ordem definida.  
[`m11-m12/render/passes.go`](../m11-m12/render/passes.go)

**Trabalho**  Separar transmissão de cor aditiva. Comparar ordenação por objeto com acumulação ponderada, limitar deslocamento nas bordas e preservar profundidade dos opacos.

**Aceite**  Vidros cruzados, água e fumaça não desaparecem ao trocar a ordem de criação. Fundo não vaza sobre um oclusor. Registrar erro frente à composição ordenada conhecida.

**Depende de**  [R43](CATALOGO.md#r43)  
**Libera diretamente**  [R60](CATALOGO.md#r60)  
**Referências na matriz**  M3.12  
[Abrir no painel](index.html#R58) · [Índice](#area0)

<a id="r59"></a>
### R59 · Escolher receptores e canais de decalques

Materiais · P1 · Parcial · Porte M · render + editor

**Ponto de partida**  Uma projeção atinge qualquer superfície na caixa, inclusive o personagem que passa.  
[`m11-m12/render/shaders/decal.wgsl`](../m11-m12/render/shaders/decal.wgsl)

**Trabalho**  Adicionar máscara de receptor, canais de cor, normal e rugosidade, prioridade e visualização do limite por vista. Preservar o comportamento de cenas antigas no mesmo formato.

**Aceite**  Uma marca de piso ignora o pé e altera somente o canal escolhido. Sobreposição e excesso de decalques têm ordem estável, contagem e aviso no Studio.

**Depende de**  [R01](CATALOGO.md#r01)  
**Libera diretamente**  —  
**Referências na matriz**  Extensão do plano  
[Abrir no painel](index.html#R59) · [Índice](#area0)

<a id="r60"></a>
### R60 · Desenhar água com profundidade e margem coerente

Materiais · P2 · Proposta · Porte G · render + mundos

**Ponto de partida**  Um curso gerado precisa de uma representação que encontre a margem e acompanhe os níveis de detalhe.  
[`m11-m12/render/shaders/lit.wgsl`](../m11-m12/render/shaders/lit.wgsl)

**Trabalho**  Gerar faixa de superfície, direção de fluxo e distância à borda. Ligar absorção, reflexo, espuma e plano submerso à altura compartilhada com o mundo.

**Aceite**  Cruzar duas células mostra fluxo contínuo. Atravessar o plano de água altera a visibilidade sem buraco no horizonte. O perfil básico funciona sem reflexos em tela.

**Depende de**  [R46](CATALOGO.md#r46) · [R58](CATALOGO.md#r58) · [W21](CATALOGO.md#w21)  
**Libera diretamente**  —  
**Referências na matriz**  Extensão do plano  
[Abrir no painel](index.html#R60) · [Índice](#area0)

<a id="r61"></a>
### R61 · Integrar partículas à profundidade de campo e sombras

Efeitos · P2 · Parcial · Porte G · render + VFX

**Ponto de partida**  Billboards não projetam sombra e a lente usa a distância da superfície atrás deles.  
[`m11-m12/render/shaders/particle.wgsl`](../m11-m12/render/shaders/particle.wgsl)

**Trabalho**  Após a suavização de contato, experimentar profundidade ponderada por opacidade e sombra simplificada para emissores densos. Ignorar faíscas aditivas quando pertinente.

**Aceite**  Com foco alternando entre fumaça e fundo, a camada correta perde nitidez. Repetir em perfil baixo sem profundidade de campo. Medir custo para um e vários emissores.

**Depende de**  [A33](CATALOGO.md#a33) · [R43](CATALOGO.md#r43)  
**Libera diretamente**  —  
**Referências na matriz**  Extensão do plano  
[Abrir no painel](index.html#R61) · [Índice](#area0)

<a id="r62"></a>
### R62 · Definir a lente e a resolução das capturas secundárias

Captura · P2 · Parcial · Porte M · render + câmera

**Ponto de partida**  Capturas recebem névoa e decalques, mas omitem a lente. Uma sonda de luz e uma câmera de filme têm usos diferentes.  
[`m11-m12/render/README.md`](../m11-m12/render/README.md)

**Trabalho**  Separar captura radiométrica de captura final. Optar por lente, perfil e histórico próprios ao gravar uma câmera de jogo e manter sondas lineares.

**Aceite**  Uma câmera secundária exporta a mesma composição final da vista equivalente. Sondas não recebem granulação ou vinheta. Capturar não altera a exposição da tela principal.

**Depende de**  [R22](CATALOGO.md#r22) · [R29](CATALOGO.md#r29)  
**Libera diretamente**  [A30](CATALOGO.md#a30)  
**Referências na matriz**  Extensão do plano  
[Abrir no painel](index.html#R62) · [Índice](#area0)

<a id="r63"></a>
### R63 · Construir uma referência offline para avaliar qualidade

Captura · P3 · Investigar · Porte X · render + ferramentas

**Ponto de partida**  A referência analítica cobre materiais simples. Transporte indireto complexo pede uma referência adicional.  
[`m11-m12/render/raytrace.go`](../m11-m12/render/raytrace.go)

**Trabalho**  Avaliar integrador progressivo de pequena escala ou exportação da cena para um integrador de referência. Fixar semente, amostras, unidades e espaço linear.

**Aceite**  O erro converge em caixa difusa e espelho conhecidos. O relatório mostra diferença por região, desvio estatístico e custo. Nenhuma dependência nova é exigida no jogo.

**Depende de**  [R43](CATALOGO.md#r43) · [R46](CATALOGO.md#r46)  
**Libera diretamente**  —  
**Referências na matriz**  Extensão do plano  
[Abrir no painel](index.html#R63) · [Índice](#area0)

<a id="r64"></a>
### R64 · Inspecionar dependências e memória transitória de passes

Diagnóstico · P1 · Parcial · Porte G · render + ferramentas

**Ponto de partida**  Os alvos dependem de tamanho e configuração. Efeitos avançados acrescentam leituras e vidas úteis sobrepostas.  
[`m11-m12/render/targets.go`](../m11-m12/render/targets.go)

**Trabalho**  Declarar leituras, escritas, formato, tamanho e duração por passe. Detectar leitura antes de escrita, ciclos e sobreposição insegura. Só depois testar reúso de memória.

**Aceite**  Exportar uma linha do tempo de recursos com pico previsto e medido. Um grafo inválido aponta os dois passes envolvidos. O reúso conserva pixels em redimensionamento e captura.

**Depende de**  [R04](CATALOGO.md#r04)  
**Libera diretamente**  —  
**Referências na matriz**  Extensão do plano  
[Abrir no painel](index.html#R64) · [Índice](#area0)

<a id="r65"></a>
### R65 · Entregar perfis de qualidade explicáveis ao jogador

Diagnóstico · P1 · Integrar · Porte M · render + UI

**Ponto de partida**  A resolução interna varia e alguns efeitos já dependem do preset. Falta reunir os controles em uma política testada no aplicativo.  
[`m11-m12/render/docs/dynamic-resolution.md`](../m11-m12/render/docs/dynamic-resolution.md)

**Trabalho**  Combinar perfis, capacidades reais e preferências de nitidez, grão, flashes e movimento. Mostrar o valor efetivo e o motivo de cada redução, com restauração de valores padrão.

**Aceite**  Salvar e reabrir o perfil em adaptador mais fraco produz uma configuração válida, texto nítido e efeitos de conforto preservados. A UI continua utilizável com renderização interna mínima.

**Depende de**  [R20](CATALOGO.md#r20) · [R24](CATALOGO.md#r24)  
**Libera diretamente**  [B47](CATALOGO.md#b47)  
**Referências na matriz**  M3.13  
[Abrir no painel](index.html#R65) · [Índice](#area0)

<a id="r66"></a>
### R66 · Repetir o ensaio visual da multidão e registrar VRAM

Personagens · P1 · Validar · Porte M · render + QA

**Ponto de partida**  O ensaio existente registra tempos e 380 MiB de heap da GPU nas duas cenas. Rever transições em vídeo e conferir o uso total de memória gráfica.  
[`m13-m16/trogon/cmd/internal/crowd`](../m13-m16/trogon/cmd/internal/crowd)

**Trabalho**  Capturar rota idêntica com um rosto e com cem pessoas, mudar distância lentamente, gravar juntas, atualização, triângulos, sombras e memória gráfica por patamar.

**Aceite**  Publicar tempos, heap do processo, heap da GPU e VRAM total com a definição de cada contador. Revisor assina a comparação de olhos, braços, pés e sombras ou abre regressão com quadro e distância exatos.

**Depende de**  [R01](CATALOGO.md#r01) · [B06](CATALOGO.md#b06) · [B18](CATALOGO.md#b18)  
**Libera diretamente**  [B20](CATALOGO.md#b20) · [W33](CATALOGO.md#w33)  
**Referências na matriz**  M9-03, CHARACTERS-03, U22, U22-budget  
[Abrir no painel](index.html#R66) · [Índice](#area0)


<a id="area9"></a>
## M12

<a id="a06"></a>
### A06 · Isolar as projeções 2D e 3D na leitura do mapa

P1 · Parcial · Porte M · editor

**Ponto de partida**  O Studio filtra as peças pela projeção, mas map2d.Read percorre a cena inteira. Em uma sala gerada, caixas 3D podem virar obstáculos extras no plano XY.  
[`m11-m12/editor/docs/layout.md`](../m11-m12/editor/docs/layout.md)

**Trabalho**  Centralizar a seleção de peças por projeção no leitor e usá-la no inspetor, na cópia de jogo e na execução sem janela. Manter a rota vista de cima separada da rota lateral com gravidade.

**Aceite**  Nas 15 sementes do conjunto de salas, comparar a lista de obstáculos e as paradas da rota com cada projeção isolada. Inserir um obstáculo só em 3D não altera o resultado 2D.

**Depende de**  —  
**Libera diretamente**  [A09](CATALOGO.md#a09) · [A12](CATALOGO.md#a12) · [B15](CATALOGO.md#b15)  
**Referências na matriz**  NEXT-02  
[Abrir no painel](index.html#A06) · [Índice](#area0)

<a id="a07"></a>
### A07 · Converter contornos complexos em colisores editáveis

P2 · Parcial · Porte G · editor + physics

**Ponto de partida**  O componente aceita polígonos convexos de três a oito vértices. A leitura do mapa ignora colisores de malha e uma peça côncava precisa de representação adicional.  
[`m11-m12/editor/map2d/polygon.go`](../m11-m12/editor/map2d/polygon.go)

**Trabalho**  Oferecer conversão explícita de contorno simples em partes convexas, com prévia, correspondência estável entre partes e origem e diagnóstico de auto-interseção. Evitar colisões internas duplicadas entre partes do mesmo corpo.

**Aceite**  Uma peça em L deixa livre o canto vazio. O jogador passa pela união sem ressalto e uma carga dinâmica conserva a massa total. Salvar e repetir produz a mesma decomposição e o mesmo resultado.

**Depende de**  —  
**Libera diretamente**  —  
**Referências na matriz**  Extensão do plano  
[Abrir no painel](index.html#A07) · [Índice](#area0)

<a id="a08"></a>
### A08 · Editar vértices diretamente no mapa

P1 · Parcial · Porte M · editor

**Ponto de partida**  Há marcadores e controle numérico do vértice ativo. O fluxo documentado altera X e Y com botões e valida cada edição.  
[`m11-m12/editor/studio/polygon.go`](../m11-m12/editor/studio/polygon.go)

**Trabalho**  Permitir agarrar um vértice, converter a coordenada do ponteiro para o espaço local e mostrar a forma provisória com encaixe na grade. Destacar a aresta inválida antes de recusar um contorno.

**Aceite**  Arrastar em peça rotacionada, espelhada e ampliada. O vértice fica sob o ponteiro dentro de um pixel lógico. Forma côncava e cancelamento mantêm o documento intacto. Um gesto válido gera uma etapa de histórico.

**Depende de**  —  
**Libera diretamente**  —  
**Referências na matriz**  NEXT-03  
[Abrir no painel](index.html#A08) · [Índice](#area0)

<a id="a09"></a>
### A09 · Pintar mapas em camadas com paleta de blocos

P1 · Proposta · Porte G · editor + render

**Ponto de partida**  A camada do mapa envia formas coloridas à passagem 2D. A autoria de blocos no Studio concentra-se em entidades com colisores individuais.  
[`m11-m12/editor/studio/flat_gpu.go`](../m11-m12/editor/studio/flat_gpu.go)

**Trabalho**  Adicionar paleta de atlas, células por camada, pincel, preenchimento, borracha e seleção retangular. Separar arte e colisão, atualizar apenas regiões sujas e registrar uma pincelada inteira no histórico.

**Aceite**  Pintar uma faixa atravessando quatro regiões, ocultar a arte e comparar a colisão. Desfazer e refazer uma vez deve reproduzir o mapa inclusive em coordenadas negativas. Medir regiões atualizadas, memória e desenhos.

**Depende de**  [A06](CATALOGO.md#a06)  
**Libera diretamente**  [B15](CATALOGO.md#b15)  
**Referências na matriz**  NEXT-03  
[Abrir no painel](index.html#A09) · [Índice](#area0)

<a id="a10"></a>
### A10 · Definir parâmetros de movimento por personagem

P1 · Parcial · Porte M · editor + physics

**Ponto de partida**  Velocidade, impulso de salto e gravidade usam valores fixos no percurso. A gravação e a reprodução já compartilham o passo de 60 Hz.  
[`m11-m12/editor/map2d/route.go`](../m11-m12/editor/map2d/route.go)

**Trabalho**  Expor um perfil com unidades e limites no inspetor. Consumir os mesmos parâmetros na gravação, no jogo e no teste sem janela. Registrar no relatório qual perfil originou a rota.

**Aceite**  Com o perfil inicial, repetir os hashes de referência. Aumentar só o impulso muda a altura e o tempo no ar em ambas as execuções. Desfazer volta ao hash anterior. Recusar números não finitos.

**Depende de**  —  
**Libera diretamente**  —  
**Referências na matriz**  Extensão do plano  
[Abrir no painel](index.html#A10) · [Índice](#area0)

<a id="a11"></a>
### A11 · Investigar suporte a dois jogadores no mesmo mapa

P2 · Investigar · Porte G · editor + physics

**Ponto de partida**  A simulação de mapa acompanha um jogador e uma sequência de entradas. A física de caixas e os objetivos já possuem regras de término.  
[`m11-m12/editor/docs/2d.md`](../m11-m12/editor/docs/2d.md)

**Trabalho**  Prototipar vínculos de controle por identidade estável, política de colisão entre jogadores e vitória individual ou conjunta. Gravar canais de entrada independentes e definir a ordem de aplicação no mesmo passo.

**Aceite**  Dois jogadores empurram a mesma caixa em sentidos opostos. Inverter a ordem de criação não muda o resultado. Repetir com controle desconectado, um jogador caído e chegada simultânea.

**Depende de**  —  
**Libera diretamente**  —  
**Referências na matriz**  Extensão do plano  
[Abrir no painel](index.html#A11) · [Índice](#area0)

<a id="a12"></a>
### A12 · Diagnosticar a primeira divergência de uma rota

P1 · Parcial · Porte M · editor + playtest

**Ponto de partida**  O painel edita trechos de entrada e mostra o fim da rota com posição e resumo do hash. Esses dados finais não mostram onde duas tentativas começaram a divergir.  
[`m11-m12/editor/studio/route.go`](../m11-m12/editor/studio/route.go)

**Trabalho**  Guardar pontos de controle opcionais e permitir comparar duas rotas por passo. Mostrar posição, velocidade, contatos, entrada e identidade do primeiro corpo diferente. Manter o registro detalhado fora da via normal de jogo.

**Aceite**  Alterar um único trecho da rota de empurrar a caixa. A comparação identifica o primeiro passo divergente observado na simulação completa. Voltar até ele não toca no mapa salvo.

**Depende de**  [A06](CATALOGO.md#a06)  
**Libera diretamente**  —  
**Referências na matriz**  NEXT-02, NEXT-03  
[Abrir no painel](index.html#A12) · [Índice](#area0)


<a id="area10"></a>
## M13

<a id="a13"></a>
### A13 · Editar a hierarquia e a pose de repouso do esqueleto

P1 · Parcial · Porte G · personagens + editor

**Ponto de partida**  A ferramenta de rig altera o deslocamento local e a rotação dos ossos e edita a ordem dos encaixes. A hierarquia vem do arquivo importado.  
[`m11-m12/editor/docs/characters.md`](../m11-m12/editor/docs/characters.md)

**Trabalho**  Guardar mudanças de nome, pai e pose de repouso como operações do projeto. Atualizar as matrizes de ligação e exibir os encaixes e canais afetados. Oferecer a opção de manter a transformação global ao trocar de pai.

**Aceite**  Reatribuir um osso com acessório e clipe ativos. No modo de preservação, conferir a posição de repouso de todos os vértices com tolerância definida no teste. Um ciclo é recusado. Desfazer recupera a hierarquia e o arquivo glTF continua idêntico.

**Depende de**  —  
**Libera diretamente**  [A14](CATALOGO.md#a14)  
**Referências na matriz**  Extensão do plano  
[Abrir no painel](index.html#A13) · [Índice](#area0)

<a id="a14"></a>
### A14 · Pintar e normalizar pesos de deformação

P2 · Proposta · Porte G · personagens + editor

**Ponto de partida**  A prévia aplica até quatro influências por vértice. Os pesos chegam com a malha e a inspeção do esqueleto não resolve uma dobra ruim no cotovelo.  
[`m11-m12/editor/docs/character-preview.md`](../m11-m12/editor/docs/character-preview.md)

**Trabalho**  Colorir os vértices pela influência selecionada e oferecer pincel com raio, intensidade, suavização e bloqueio de ossos. Salvar as diferenças por malha e detectar mudança de topologia na reimportação.

**Aceite**  Pintar uma dobra e reproduzir três poses. Pesos permanecem finitos, não negativos e com soma entre 0,99999 e 1,00001. Respeitar ossos bloqueados ou explicar o conflito. Reabrir conserva o resultado.

**Depende de**  [A13](CATALOGO.md#a13)  
**Libera diretamente**  —  
**Referências na matriz**  Extensão do plano  
[Abrir no painel](index.html#A14) · [Índice](#area0)

<a id="a15"></a>
### A15 · Resolver referências ao reimportar um personagem

P1 · Parcial · Porte M · personagens + assets

**Ponto de partida**  O importador recebe o estado anterior e verifica peças e alvos de expressão ausentes. Renomear o nó de origem pode quebrar uma identidade baseada no arquivo e no nó.  
[`characters/import.go`](../characters/import.go)

**Trabalho**  Exibir um comparativo de peças, ossos, alvos faciais e clipes afetados. Permitir mapear o item antigo para um substituto compatível, simular o conjunto completo e confirmar tudo em uma gravação.

**Aceite**  Renomear uma peça e retirar um alvo usado na fala. O relatório indica os dois pontos antes de gravar. Cancelar preserva o personagem e seus arquivos. Confirmar o remapeamento mantém a fala e os encaixes após reabrir.

**Depende de**  —  
**Libera diretamente**  [B21](CATALOGO.md#b21)  
**Referências na matriz**  CHARACTERS-01, M3.5  
[Abrir no painel](index.html#A15) · [Índice](#area0)

<a id="a16"></a>
### A16 · Conferir a deformação da prévia no renderizador de jogo

P1 · Integrar · Porte G · personagens + render

**Ponto de partida**  A prévia do personagem desenha na CPU e aceita parte das propriedades de material. Texturas de cor e deformação funcionam com limites próprios de complexidade.  
[`m11-m12/editor/studio/character_mesh.go`](../m11-m12/editor/studio/character_mesh.go)

**Trabalho**  Usar os buffers, a paleta de ossos, as expressões e os materiais do jogo em uma segunda via de prévia. Conservar a via de CPU como referência. Indicar propriedades ignoradas e qual via desenhou o quadro.

**Aceite**  Capturar repouso, passo, sorriso e transparência com a mesma câmera e luz em ambas as vias. Conferir posições deformadas e silhueta com tolerâncias registradas. Comparar os materiais completos com a cena de jogo. Forçar falha da GPU preserva a inspeção.

**Depende de**  [B18](CATALOGO.md#b18)  
**Libera diretamente**  —  
**Referências na matriz**  Extensão do plano  
[Abrir no painel](index.html#A16) · [Índice](#area0)

<a id="a17"></a>
### A17 · Orbitar a malha e explicar falhas da prévia

P1 · Parcial · Porte M · editor

**Ponto de partida**  A prévia frontal pode voltar ao esquema de ossos quando uma peça excede o orçamento ou tem dados incompatíveis. Há limites distintos de vértices, triângulos, deltas e camadas transparentes.  
[`m11-m12/editor/docs/character-preview.md`](../m11-m12/editor/docs/character-preview.md)

**Trabalho**  Adicionar órbita, distância e foco no osso ou peça. Expor a causa da troca para o esquema, o recurso de origem e a contagem observada contra o limite. Separar câmera de inspeção de pose salva.

**Aceite**  Examinar costas e perfil, recuperar a vista frontal e conferir que o personagem não mudou. Testar imediatamente abaixo, no limite e acima de cada orçamento. Exibir o motivo correto com a seleção preservada.

**Depende de**  —  
**Libera diretamente**  —  
**Referências na matriz**  Extensão do plano  
[Abrir no painel](index.html#A17) · [Índice](#area0)

<a id="a18"></a>
### A18 · Criar e corrigir canais de rotação dos clipes

P1 · Parcial · Porte G · animação + editor

**Ponto de partida**  A edição direta cobre chaves de posição e escala em canais existentes. As rotações podem ser ajustadas por uma camada de pose, mas o canal original usa quatérnios.  
[`m11-m12/editor/docs/clip-edit.md`](../m11-m12/editor/docs/clip-edit.md)

**Trabalho**  Criar canais ausentes a partir da pose de repouso. Oferecer edição de rotação em graus com armazenamento normalizado e continuidade entre quatérnios equivalentes. Mostrar o efeito da camada aditiva separadamente.

**Aceite**  Interpolar de 179 para menos 179 graus pelo arco curto. Alternar a camada aditiva não altera as chaves de origem. Salvar e reabrir preserva os tempos e as poses amostradas. Recusar uma rotação de norma zero.

**Depende de**  —  
**Libera diretamente**  —  
**Referências na matriz**  Extensão do plano  
[Abrir no painel](index.html#A18) · [Índice](#area0)

<a id="a19"></a>
### A19 · Importar curvas cúbicas e pesos animados do glTF

P2 · Parcial · Porte G · animação + assets

**Ponto de partida**  O importador lê canais de translação, rotação e escala com interpolação LINEAR ou STEP. Curvas CUBICSPLINE e animação dos pesos de expressão ficam fora do recorte.  
[`m11-m12/editor/character/clip_import.go`](../m11-m12/editor/character/clip_import.go)

**Trabalho**  Decidir entre preservar tangentes e amostrar curvas com erro limitado. Tratar intervalos desiguais, normalização de rotação e ordem dos alvos de cada malha. Aplicar os limites de tamanho antes de alocar as amostras.

**Aceite**  Comparar uma curva de referência no início, no fim e em pontos intermediários de dois intervalos desiguais. Conferir pesos de dois alvos simultâneos. Arquivos truncados e contagens incompatíveis falham sem alterar o clipe anterior.

**Depende de**  —  
**Libera diretamente**  —  
**Referências na matriz**  M3.5  
[Abrir no painel](index.html#A19) · [Índice](#area0)

<a id="a20"></a>
### A20 · Sincronizar gestos faciais a marcações de fala

P2 · Proposta · Porte G · personagens + áudio

**Ponto de partida**  A ferramenta permite ajustar visemas, olhar, piscadas e expressões com duração. O cursor da fala oferece um ponto comum para ajustar a boca ao diálogo.  
[`m11-m12/editor/studio/face.go`](../m11-m12/editor/studio/face.go)

**Trabalho**  Importar marcações temporais de fonemas e associá-las aos visemas disponíveis em cada personagem. Mostrar a forma de onda, permitir correção de início e duração e preservar ajustes manuais ao trocar a gravação.

**Aceite**  Uma fala com pausa, fonema desconhecido e piscada sobreposta mantém silêncio na pausa e aponta o trecho sem correspondência. Reimportar não duplica as chaves nem apaga correções. Comparar o rosto antes e após buscar o mesmo instante. Ao buscar e pausar, o erro da articulação labial em relação à fala não pode exceder um quadro de animação.

**Depende de**  —  
**Libera diretamente**  —  
**Referências na matriz**  CHARACTERS-02  
[Abrir no painel](index.html#A20) · [Índice](#area0)

<a id="a21"></a>
### A21 · Medir a sincronia da prévia de voz do Studio em uma saída física

P1 · Validar · Porte M · áudio + QA

**Ponto de partida**  O Studio decodifica voz em Ogg Vorbis e acompanha o cursor da fala. O ensaio com saída virtual do PipeWire deixa em aberto a latência de uma saída física.  
[`m11-m12/editor/studio/voice.go`](../m11-m12/editor/studio/voice.go)

**Trabalho**  Preparar uma fala sintética com impulsos e mudanças visíveis de boca. Medir atraso inicial, deriva, pausa, busca, troca de saída e interrupção do dispositivo. Registrar equipamento, taxa de amostragem e tamanho do buffer.

**Aceite**  Anexar medições em 44,1 e 48 kHz com duração, erro máximo e percentil 95. Após pausa e busca, nenhuma fala anterior volta a tocar. Comparar o erro ao orçamento audiovisual definido para a máquina antes de aprovar.

**Depende de**  —  
**Libera diretamente**  —  
**Referências na matriz**  CHARACTERS-02, CHARACTERS-04  
[Abrir no painel](index.html#A21) · [Índice](#area0)

<a id="b21"></a>
### B21 · Reabrir um preset e desfazer a troca de peça

P1 · Validar · Porte M · editor + characters

**Ponto de partida**  O Studio possui autoria de personagens. É preciso proteger a identidade dos recursos de origem ao editar uma variante.  
[`m11-m12/editor/character`](../m11-m12/editor/character)

**Trabalho**  Salvar um preset, reabrir, escutar diálogo, trocar a cabeça e desfazer. Importar em projeto limpo com uma pose de ligação incompatível e um encaixe ausente.

**Aceite**  Os hashes dos recursos originais ficam iguais. Pose, morfos e referências do preset voltam após desfazer. As duas incompatibilidades indicam arquivo, peça e articulação.

**Depende de**  [B18](CATALOGO.md#b18) · [A15](CATALOGO.md#a15)  
**Libera diretamente**  —  
**Referências na matriz**  CHARACTERS-01, CHARACTERS-04  
[Abrir no painel](index.html#B21) · [Índice](#area0)


<a id="area11"></a>
## M14

<a id="e15"></a>
### E15 · Provar a reconexão UDP entre duas máquinas

P1 · Validar · Porte M · trogon

**Ponto de partida**  TestUDPProcesses usa dois processos em 127.0.0.1. A variante ARM emulada exercita outra arquitetura no mesmo computador. A rota de rede entre hosts físicos continua pendente.  
[`m13-m16/trogon/examples/multiplayer/process_test.go`](../m13-m16/trogon/examples/multiplayer/process_test.go)

**Trabalho**  Permitir endereço remoto configurável no ensaio e executar com anfitrião amd64 e convidado arm64 físicos. Reproduzir 50 ms por sentido, 5% de perdas e corte de 2,5 s. Guardar o histórico dos dois lados sem registrar convites.

**Aceite**  Ambos detectam a queda e reconectam. O convidado volta a se mover no anfitrião e os 120 hashes confirmados dos passos 4 a 480 coincidem dentro de cada sessão. Os horários reais podem mudar o resultado entre sessões.

**Depende de**  [E14](CATALOGO.md#e14) · [B22](CATALOGO.md#b22)  
**Libera diretamente**  [B24](CATALOGO.md#b24) · [E21](CATALOGO.md#e21)  
**Referências na matriz**  M10-04, M10-05  
[Abrir no painel](index.html#E15) · [Índice](#area0)

<a id="e16"></a>
### E16 · Limitar o histórico mantido pelo anfitrião

P1 · Parcial · Porte G · trogon

**Ponto de partida**  O anfitrião mantém comandos e índices por passo para recuperar convidados. Essa estratégia aumenta a retenção conforme a partida avança.  
[`m13-m16/trogon/netcode/online/online.go`](../m13-m16/trogon/netcode/online/online.go)

**Trabalho**  Definir janela de retenção e pontos de restauração completos, seguidos dos comandos recentes. Tratar explicitamente o convidado que pede uma faixa expirada e conservar o estado necessário às confirmações ainda em trânsito.

**Aceite**  Executar várias rotações da janela e medir bytes retidos. Um convidado tardio e outro desconectado além da janela alcançam o mesmo hash confirmado do anfitrião, sem crescimento proporcional à duração total.

**Depende de**  [E02](CATALOGO.md#e02)  
**Libera diretamente**  [E19](CATALOGO.md#e19) · [E22](CATALOGO.md#e22)  
**Referências na matriz**  M10-04  
[Abrir no painel](index.html#E16) · [Índice](#area0)

<a id="e18"></a>
### E18 · Produzir um caso reproduzível na primeira divergência

P1 · Parcial · Porte M · trogon

**Ponto de partida**  Os testes provocam divergência e trocas de sessão. O erro identifica a diferença de estado, mas a equipe precisa reproduzir a sequência que a causou.  
[`m13-m16/trogon/netcode/online/online_test.go`](../m13-m16/trogon/netcode/online/online_test.go)

**Trabalho**  Anexar à diferença de hashes um registro limitado com versão da simulação, semente, ponto de restauração e sequência de comandos autorizada para diagnóstico. Oferecer reprodução local sem sockets.

**Aceite**  Induzir uma mutação controlada, exportar e reproduzir em outro processo. O primeiro passo divergente e os hashes correspondem ao ensaio e o arquivo não contém chaves, convites ou endereços de pares.

**Depende de**  [E02](CATALOGO.md#e02)  
**Libera diretamente**  [B24](CATALOGO.md#b24)  
**Referências na matriz**  M10-01, M10-04  
[Abrir no painel](index.html#E18) · [Índice](#area0)

<a id="e19"></a>
### E19 · Medir capacidade por quantidade de jogadores

P2 · Investigar · Porte G · trogon

**Ponto de partida**  O protocolo define limites de datagrama, comandos e transferência de estado por par. A capacidade para um jogo depende também do tamanho dos comandos agregados e da frequência de envio.  
[`m13-m16/trogon/netcode/doc.go`](../m13-m16/trogon/netcode/doc.go)

**Trabalho**  Variar jogadores, tamanho de comando até online.MaxCommand, latência, perda e transferência concorrente de pontos de restauração. Medir bytes por jogador, memória, atraso de confirmação e tempo de recuperação.

**Aceite**  Publicar a maior configuração aprovada por cenário com critérios de orçamento explícitos. O primeiro comando acima do limite falha de modo previsível e o tráfego de recuperação não impede o progresso dos demais jogadores.

**Depende de**  [E16](CATALOGO.md#e16)  
**Libera diretamente**  —  
**Referências na matriz**  Extensão do plano  
[Abrir no painel](index.html#E19) · [Índice](#area0)

<a id="e20"></a>
### E20 · Validar compatibilidade da partida e autorização de entrada

P1 · Parcial · Porte M · trogon

**Ponto de partida**  A conexão usa identidade do par e convite. Config.Protocol distingue protocolos, mas o jogo define quais versões de código, regras e conteúdo podem compartilhar a partida.  
[`m13-m16/trogon/docs/multiplayer.md`](../m13-m16/trogon/docs/multiplayer.md)

**Trabalho**  Documentar e exemplificar a negociação de versão e hash de regras e mapa antes do primeiro comando. Associar a autorização a uma vaga e oferecer revogação pelo anfitrião com motivo legível para o convidado.

**Aceite**  Uma versão permitida entra e reconecta. Mapa divergente, vaga revogada e convite de outra partida falham antes de aplicar comandos, sem alterar o estado dos jogadores ativos nem expor segredos no log.

**Depende de**  [E02](CATALOGO.md#e02)  
**Libera diretamente**  [E21](CATALOGO.md#e21) · [E22](CATALOGO.md#e22)  
**Referências na matriz**  M10-02  
[Abrir no painel](index.html#E20) · [Índice](#area0)

<a id="e21"></a>
### E21 · Avaliar descoberta de partidas e retransmissão de tráfego

P3 · Proposta · Porte X · trogon

**Ponto de partida**  A interface de transporte admite diferentes meios de entrega. O pacote documenta que não descobre endereços, não atravessa NAT e não oferece retransmissor.  
[`m13-m16/trogon/netcode/transport.go`](../m13-m16/trogon/netcode/transport.go)

**Trabalho**  Separar o diretório opcional de sessões do transporte. Comparar convite direto, intermediação de conexão e retransmissão com uma rede que bloqueie entrada direta. Medir custo, atraso e disponibilidade.

**Aceite**  Uma partida local continua funcionando sem serviço. O protótipo identifica a rota usada, trata indisponibilidade com prazo limitado e mantém igualdade de hashes entre pares quando existe rota válida.

**Depende de**  [E15](CATALOGO.md#e15) · [E20](CATALOGO.md#e20)  
**Libera diretamente**  —  
**Referências na matriz**  Extensão do plano  
[Abrir no painel](index.html#E21) · [Índice](#area0)

<a id="e22"></a>
### E22 · Ensaiar servidor dedicado e reinício de partida

P2 · Proposta · Porte G · trogon

**Ponto de partida**  O modelo de anfitrião e convidados já trata entrada, saída e outra partida. Operar um processo dedicado exige definir ciclo de vida e continuidade após reinício.  
[`m13-m16/trogon/netcode/online/online.go`](../m13-m16/trogon/netcode/online/online.go)

**Trabalho**  Extrair exemplo sem janela com configuração de sessão, sinal de prontidão, parada ordenada e política explícita de recuperação. Separar retomada válida de uma nova partida com identidade diferente.

**Aceite**  Inicializar sem GPU, admitir dois clientes, interromper e reiniciar o anfitrião. A retomada válida preserva o último estado confirmado. Uma sessão nova rejeita comandos e convites antigos com erro compreensível.

**Depende de**  [E16](CATALOGO.md#e16) · [E20](CATALOGO.md#e20)  
**Libera diretamente**  —  
**Referências na matriz**  Extensão do plano  
[Abrir no painel](index.html#E22) · [Índice](#area0)


<a id="area12"></a>
## M15

<a id="a38"></a>
### A38 · Validar o Studio com Orca em uma sessão real

P1 · Validar · Porte M · acessibilidade + QA

**Ponto de partida**  A ponte AT-SPI opcional oferece leitura e, com opção separada, ativação. Os testes em barramento privado verificam o protocolo e um cliente nativo sem precisar de um leitor de tela.  
[`m11-m12/editor/docs/accessibility.md`](../m11-m12/editor/docs/accessibility.md)

**Trabalho**  Executar um roteiro com Orca em sessão gráfica real. Registrar versão, ambiente, comando, foco esperado e fala observada ao abrir projeto, selecionar entidade, editar e cancelar. Repetir com ações externas ligadas e desligadas.

**Aceite**  Completar o roteiro sem mouse. O leitor anuncia nome, papel, estado e mudança de foco sem duplicações persistentes. Com leitura apenas, nenhuma invocação altera o documento. Desconectar o barramento deixa o Studio operável.

**Depende de**  —  
**Libera diretamente**  —  
**Referências na matriz**  U18  
[Abrir no painel](index.html#A38) · [Índice](#area0)

<a id="a39"></a>
### A39 · Navegar na cena e na tela desenhada por uma árvore acessível

P1 · Parcial · Porte G · editor + acessibilidade

**Ponto de partida**  O instantâneo contém os controles visíveis da tela incorporada em modo de leitura. O desenho livre e os objetos da vista 3D ficam fora do recorte. Os caminhos podem mudar após reordenar controles.  
[`m11-m12/editor/studio/designer_accessibility.go`](../m11-m12/editor/studio/designer_accessibility.go)

**Trabalho**  Oferecer uma representação hierárquica de entidades e elementos desenhados, com nome, tipo, posição e relação de parentesco. Preservar uma identidade estável na mudança de ordem e permitir sincronizar seleção por teclado. Manter dados de campos privados fora da árvore.

**Aceite**  Reordenar dois elementos de mesmo nome e conservar o foco na mesma identidade. Selecionar uma entidade pelo teclado realça o objeto correspondente. Excluir a seleção move o foco para um vizinho anunciado. Nenhum valor privado aparece nos eventos.

**Depende de**  —  
**Libera diretamente**  —  
**Referências na matriz**  U6, U18, M4a.6, M4a.14  
[Abrir no painel](index.html#A39) · [Índice](#area0)

<a id="a40"></a>
### A40 · Conectar os controles do Studio ao UI Automation do Windows

P2 · Proposta · Porte G · plataforma Windows

**Ponto de partida**  Fora do Linux, a opção AT-SPI informa que está indisponível. O Studio fornece instantâneos de controles independentes da ponte do sistema.  
[`m11-m12/editor/internal/atspi/other.go`](../m11-m12/editor/internal/atspi/other.go)

**Trabalho**  Criar adaptador nativo para nome, papel, foco, área, valor, seleção e eventos de mudança. Aplicar a escala da janela e separar leitura de acionamento. Encaminhar ações pela fila existente e invalidar objetos ao mudar de documento.

**Aceite**  Verificar no Windows com Narrador e um cliente de automação. Percorrer lista, caixa de seleção e diálogo em duas escalas de tela. Um controle removido não aceita comandos e um modal não expõe o painel atrás dele.

**Depende de**  —  
**Libera diretamente**  —  
**Referências na matriz**  U18  
[Abrir no painel](index.html#A40) · [Índice](#area0)

<a id="a41"></a>
### A41 · Expor o Studio ao VoiceOver no macOS

P2 · Proposta · Porte G · plataforma macOS

**Ponto de partida**  O Studio publica controles em ordem de teclado com identidade, limites lógicos e estados. A apresentação ao leitor de tela depende de um adaptador do sistema operacional.  
[`m11-m12/editor/studio/accessibility.go`](../m11-m12/editor/studio/accessibility.go)

**Trabalho**  Implementar a tradução para os elementos nativos de acessibilidade, incluindo foco, ações permitidas e conversão de coordenadas entre janela e tela. Coalescer eventos repetidos sem bloquear a atualização da interface.

**Aceite**  Usar VoiceOver para abrir ajustes, trocar um valor e voltar à cena. Conferir posições em tela Retina e ao mover a janela. Uma atualização visual sem mudança semântica não repete o anúncio e fechar a janela remove os elementos.

**Depende de**  —  
**Libera diretamente**  —  
**Referências na matriz**  U18  
[Abrir no painel](index.html#A41) · [Índice](#area0)

<a id="a42"></a>
### A42 · Testar foco, privacidade e cancelamento de ações assistivas

P1 · Validar · Porte M · acessibilidade + QA

**Ponto de partida**  O Studio confere a revisão antes de aceitar uma ativação e dá prioridade à entrada local. Campos do designer ocultam conteúdo, texto de exemplo e comprimento de senha. A ponte pode expor outros valores exibidos pelo editor.  
[`m11-m12/editor/docs/accessibility.md`](../m11-m12/editor/docs/accessibility.md)

**Trabalho**  Criar uma matriz de regressão por tipo de campo e permissão da ponte. Combinar diálogos, arraste, atraso, identificador duplicado, janela inativa e troca de projeto. Examinar instantâneos e eventos usando apenas dados sintéticos.

**Aceite**  Uma ação expirada após 750 ms, ambígua ou de revisão anterior não altera nem salva o documento. Abrir um modal retira os controles do fundo e fechar restaura o foco esperado. Buscar os marcadores sintéticos protegidos nos eventos deve retornar zero ocorrências.

**Depende de**  —  
**Libera diretamente**  —  
**Referências na matriz**  Extensão do plano  
[Abrir no painel](index.html#A42) · [Índice](#area0)


<a id="area13"></a>
## M16

<a id="e01"></a>
### E01 · Fixar a base de integração dos três espaços de trabalho

P0 · Integrar · Porte M · editor + render + trogon

**Ponto de partida**  A raiz usa editor-src, render e trogon. m11-m12 usa cópias próprias do editor e render. m13-m16 aponta para essas duas cópias, check e outro trogon. Há alterações locais além dos commits.  
[`go.work`](../go.work)

**Trabalho**  Registrar por diretório o módulo, versão de Go, revisão, diferenças locais e arquivos novos relevantes. Gerar um inventário verificável com hashes, incluindo o grafo resolvido com o go.work de cada árvore e com GOWORK=off.

**Aceite**  Reproduzir a seleção de módulos em uma cópia isolada. Toda divergência entre raízes deve apontar para uma revisão, mudança local ou artefato classificado, sem descartar arquivos do usuário.

**Depende de**  —  
**Libera diretamente**  [B33](CATALOGO.md#b33) · [E02](CATALOGO.md#e02) · [E07](CATALOGO.md#e07) · [R01](CATALOGO.md#r01)  
**Referências na matriz**  Extensão do plano  
[Abrir no painel](index.html#E01) · [Índice](#area0)

<a id="e02"></a>
### E02 · Integrar as mudanças locais nos módulos de destino

P0 · Integrar · Porte G · editor + render + trogon

**Ponto de partida**  As revisões de editor, render e trogon usadas no conjunto M13–M16 avançaram separadamente das cópias da raiz. Uma execução nesse conjunto só atesta aquela combinação.  
[`m13-m16/go.work`](../m13-m16/go.work)

**Trabalho**  Comparar os ancestrais de cada repositório e separar mudanças por recurso e dependência. Integrar em ramos limpos nos módulos canônicos, preservando o trabalho local e distinguindo editor-src do executável editor. Registrar conflitos e escolhas de API.

**Aceite**  Cada mudança inventariada tem destino ou justificativa de exclusão. Em um checkout limpo o conjunto integrado compila e roda as provas selecionadas sem apontar para m11-m12 nem m13-m16.

**Depende de**  [E01](CATALOGO.md#e01)  
**Libera diretamente**  [B22](CATALOGO.md#b22) · [E03](CATALOGO.md#e03) · [E04](CATALOGO.md#e04) · [E16](CATALOGO.md#e16) · [E17](CATALOGO.md#e17) · [E18](CATALOGO.md#e18) · [E20](CATALOGO.md#e20) · [E23](CATALOGO.md#e23) · [E30](CATALOGO.md#e30)  
**Referências na matriz**  Extensão do plano  
[Abrir no painel](index.html#E02) · [Índice](#area0)

<a id="e04"></a>
### E04 · Repetir a validação por módulo isolado e em conjunto

P1 · Validar · Porte M · trogon

**Ponto de partida**  O script do SDK cobre testes curtos com detector de corrida, variantes de agentapi, análise estática e geração. A composição local pode ocultar regressões de um módulo isolado.  
[`m13-m16/trogon/tools/check.sh`](../m13-m16/trogon/tools/check.sh)

**Trabalho**  Registrar os comandos próprios de cada repositório. Executar as suítes isoladas e integradas, separar testes longos dos curtos e identificar dependências de GPU, sessão gráfica e dispositivo de áudio.

**Aceite**  Os relatórios identificam revisão, tags, máquina, comandos, testes omitidos e duração. Regenerar arquivos não produz diferenças e qualquer falha em um módulo obrigatório interrompe a promoção.

**Depende de**  [E02](CATALOGO.md#e02)  
**Libera diretamente**  [E06](CATALOGO.md#e06)  
**Referências na matriz**  Extensão do plano  
[Abrir no painel](index.html#E04) · [Índice](#area0)

<a id="e06"></a>
### E06 · Tornar os relatórios da validação conjunta reproduzíveis em CI

P1 · Integrar · Porte G · trogon

**Ponto de partida**  validation.json registra 134 execuções, com repetições, em 41 grupos. O executor local inclui ambientes especiais como Mesa, AT-SPI e emulação ARM64. A CI do SDK tem escopo próprio.  
[`m13-m16/check/main.go`](../m13-m16/check/main.go)

**Trabalho**  Versionar o executor junto às referências dos módulos. Dividir a execução por ambiente, publicar resultados e distinguir sucesso, falha, omissão e indisponibilidade. Bloquear o uso de relatórios de outra revisão.

**Aceite**  Uma mudança no hash da árvore invalida a evidência anterior. Remover um executor obrigatório ou provocar falha em uma variante impede o resultado verde e identifica exatamente o grupo afetado.

**Depende de**  [E03](CATALOGO.md#e03) · [E04](CATALOGO.md#e04)  
**Libera diretamente**  [E27](CATALOGO.md#e27) · [E31](CATALOGO.md#e31) · [E35](CATALOGO.md#e35)  
**Referências na matriz**  M3.22  
[Abrir no painel](index.html#E06) · [Índice](#area0)

<a id="e29"></a>
### E29 · Atribuir custos de CPU e memória e verificar PGO

P1 · Validar · Porte G · trogon + waterworks

**Ponto de partida**  Existem provas de alocação por quadro e por passo de física. O custo do jogo completo depende também da coleta de lixo, filas de trabalho e quantidade de núcleos disponíveis.  
[`m13-m16/trogon/cmd/internal/integration/allocbudget_test.go`](../m13-m16/trogon/cmd/internal/integration/allocbudget_test.go)

**Trabalho**  Medir rota fria e aquecida com um núcleo e com a configuração de referência. Registrar bytes por subsistema, pausas, atrasos de entrada e percentis de duração de quadro. Gerar perfil para otimização guiada por perfil e comparar com a compilação comum em rota independente.

**Aceite**  Publicar p50, p95, p99, máximos e comparação com os orçamentos definidos. Identificar revisão e origem do perfil. Só adotar a otimização se o ganho se repetir, sem regressão de hashes nem violação de orçamento.

**Depende de**  [E28](CATALOGO.md#e28)  
**Libera diretamente**  [B49](CATALOGO.md#b49) · [E35](CATALOGO.md#e35)  
**Referências na matriz**  U5, U5-fix, M7.2, M7.3  
[Abrir no painel](index.html#E29) · [Índice](#area0)

<a id="e30"></a>
### E30 · Unificar os relatórios de falha, travamento e quadro lento

P1 · Integrar · Porte M · diagnostics

**Ponto de partida**  O plugin registra histórico de quadros, atrasos, travamentos e falhas. A revisão, o conjunto de módulos e o contexto da reprodução precisam acompanhar as medições para investigar a candidata distribuída.  
[`diagnostics/README.md`](../diagnostics/README.md)

**Trabalho**  Vincular o histórico circular ao identificador de compilação, cena, backend e última operação concluída. Limitar o volume, remover dados privados e fornecer exportação local que funcione sem conexão.

**Aceite**  Provocar separadamente uma falha, um travamento e um quadro lento. Cada relatório identifica a categoria e a última operação. Diretório sem permissão não gera falhas em cascata e a exportação omite segredos e caminhos pessoais.

**Depende de**  [E02](CATALOGO.md#e02)  
**Libera diretamente**  [E34](CATALOGO.md#e34) · [E35](CATALOGO.md#e35)  
**Referências na matriz**  M6.2  
[Abrir no painel](index.html#E30) · [Índice](#area0)

<a id="e31"></a>
### E31 · Conservar casos mínimos de falhas em entradas variáveis

P1 · Parcial · Porte M · trogon

**Ponto de partida**  O módulo de rede já possui testes de fuzzing. O pipeline também interpreta conteúdo externo em cenas, recursos e pacotes de distribuição.  
[`m13-m16/trogon/netcode/fuzz_test.go`](../m13-m16/trogon/netcode/fuzz_test.go)

**Trabalho**  Inventariar os alvos existentes nas revisões escolhidas e completar a cobertura dos leitores críticos. Executar o corpus conhecido por mudança e campanhas mais longas em tarefa agendada com memória e tempo delimitados.

**Aceite**  Truncamentos, tamanhos inválidos e sequências incompletas retornam erros controlados. Uma falha introduzida no ambiente de teste gera caso mínimo reproduzível que volta a rodar na verificação comum.

**Depende de**  [E06](CATALOGO.md#e06)  
**Libera diretamente**  [E35](CATALOGO.md#e35)  
**Referências na matriz**  M7.4  
[Abrir no painel](index.html#E31) · [Índice](#area0)


<a id="area14"></a>
## Animação

<a id="a22"></a>
### A22 · Desenhar e depurar estados de animação

P1 · Proposta · Porte G · animação + editor

**Ponto de partida**  O relógio alterna clipes e controla transições por passos. Só o destino emite marcadores durante uma troca. A aplicação escolhe o índice de clipe a cada avanço.  
[`animation/clock.go`](../animation/clock.go)

**Trabalho**  Definir estados, condições tipadas, prioridades, tempo mínimo e regras de interrupção. Mostrar o estado, o tempo e a condição que venceu no Studio. Salvar o estado da máquina junto ao relógio.

**Aceite**  Testar repouso, corrida, salto e aterrissagem com duas condições válidas no mesmo passo. Restaurar no meio da transição reproduz os mesmos estados e marcadores. Apontar estados inacessíveis e recusar ciclos instantâneos.

**Depende de**  —  
**Libera diretamente**  [A23](CATALOGO.md#a23) · [A26](CATALOGO.md#a26)  
**Referências na matriz**  Extensão do plano  
[Abrir no painel](index.html#A22) · [Índice](#area0)

<a id="a23"></a>
### A23 · Misturar locomoção por direção e ações por região do corpo

P2 · Proposta · Porte G · animação

**Ponto de partida**  A avaliação esquelética combina as poses que o relógio seleciona e gera matrizes para pele e acessórios. Combinar corrida, deslocamento lateral e mira exige controlar os ossos afetados.  
[`animation/pose.go`](../animation/pose.go)

**Trabalho**  Definir amostras por velocidade e direção, calcular pesos contínuos e sincronizar a fase das passadas. Permitir máscara por ramo do esqueleto e camada aditiva de tronco. Escolher uma fonte única para os eventos do pé.

**Aceite**  Percorrer as bordas e o centro da região de mistura e exibir os pesos. A soma permanece unitária dentro da tolerância numérica. Ativar a mira preserva a pose das pernas e cada contato de pé emite um único evento.

**Depende de**  [A22](CATALOGO.md#a22)  
**Libera diretamente**  —  
**Referências na matriz**  Extensão do plano  
[Abrir no painel](index.html#A23) · [Índice](#area0)

<a id="a24"></a>
### A24 · Generalizar o apoio dos pés com cinemática inversa

P2 · Integrar · Porte G · animação + física

**Ponto de partida**  O protótipo de multidão mantém o pé apoiado em uma posição do mundo durante parte da passada. Esse comportamento está ligado à representação do caminhante daquela demonstração.  
[`m13-m16/trogon/cmd/internal/crowd/walk.go`](../m13-m16/trogon/cmd/internal/crowd/walk.go)

**Trabalho**  Adaptar a ideia para cadeias configuráveis de quadril, joelho e tornozelo em esqueletos importados. Expor direção de dobra, extensão máxima, ajuste de bacia e transição para a pose sem apoio.

**Aceite**  Comparar o deslocamento do pé durante o contato antes e depois da correção em rampa e degrau. Medir em duas proporções corporais. Alvo além do alcance conserva o comprimento dos ossos e não inverte o joelho.

**Depende de**  —  
**Libera diretamente**  —  
**Referências na matriz**  M9-02  
[Abrir no painel](index.html#A24) · [Índice](#area0)

<a id="a25"></a>
### A25 · Transferir movimento entre esqueletos de proporções diferentes

P2 · Proposta · Porte X · animação + personagens

**Ponto de partida**  A montagem de um rig associa trilhas ao esqueleto importado. Duas malhas podem usar convenções de nome, eixos de repouso e comprimentos de membros diferentes.  
[`animation/model.go`](../animation/model.go)

**Trabalho**  Definir perfis de cadeias de origem e destino. Alinhar poses de referência e corrigir escala da raiz e orientação dos membros. Exibir simultaneamente as duas poses e o erro dos contatos antes de gerar o clipe.

**Aceite**  Transferir uma caminhada e uma interação de mão entre dois esqueletos com nomes diferentes. Medir deriva dos pés e erro da mão contra pontos marcados. Um osso obrigatório ausente impede a gravação e identifica a cadeia.

**Depende de**  —  
**Libera diretamente**  —  
**Referências na matriz**  Extensão do plano  
[Abrir no painel](index.html#A25) · [Índice](#area0)

<a id="a26"></a>
### A26 · Integrar o deslocamento da raiz à colisão do personagem

P2 · Proposta · Porte G · animação + física

**Ponto de partida**  O módulo avalia poses e acessórios e expõe eventos por passo. Um clipe que avança a raiz precisa de uma regra para decidir quanto desse percurso o corpo físico percorre.  
[`animation/README.md`](../animation/README.md)

**Trabalho**  Extrair deslocamento e rotação por passo, inclusive ao cruzar o fim do ciclo. Resolver a proposta no controlador físico e remover da pose a parcela aplicada. Permitir voltar ao movimento controlado pela entrada.

**Aceite**  Em espaço livre, dois ciclos percorrem duas vezes a distância de um ciclo. Uma parede impede a travessia. Buscar e restaurar no meio da ação não duplica o deslocamento nem o evento de término.

**Depende de**  [A22](CATALOGO.md#a22)  
**Libera diretamente**  —  
**Referências na matriz**  Extensão do plano  
[Abrir no painel](index.html#A26) · [Índice](#area0)


<a id="area15"></a>
## Assets

<a id="e07"></a>
### E07 · Validar identidade e referências antes de empacotar

P1 · Parcial · Porte M · assets

**Ponto de partida**  O fluxo local usa identificadores em arquivos .meta e oferece bake.Check e Baker.Problems. A revisão efetivamente consumida precisa ser confrontada com essa base.  
[`assets/README.md`](../assets/README.md)

**Trabalho**  Executar validação somente leitura antes da distribuição. Relacionar identificadores duplicados, referências ausentes, metadados órfãos e colisões de caixa aos arquivos e cenas dependentes.

**Aceite**  Mover um recurso com seu .meta preserva as referências. Um corpus com duplicata, órfão, colisão de caixa e referência quebrada produz diagnósticos por arquivo sem alterar o projeto.

**Depende de**  [E01](CATALOGO.md#e01)  
**Libera diretamente**  [B34](CATALOGO.md#b34) · [E08](CATALOGO.md#e08) · [E09](CATALOGO.md#e09) · [E10](CATALOGO.md#e10)  
**Referências na matriz**  M3.21, M4a.13, M4b.10  
[Abrir no painel](index.html#E07) · [Índice](#area0)

<a id="e08"></a>
### E08 · Provar a invalidação do cache de conversão

P1 · Validar · Porte G · assets

**Ponto de partida**  O cache mantém um manifesto e objetos .g3b identificados por hash. É preciso medir a equivalência entre conversão incremental e reconstrução limpa.  
[`assets/bake/cache.go`](../assets/bake/cache.go)

**Trabalho**  Rastrear dependências de origem, importador, opções e alvo. Ensaiar interrupção durante a escrita, entrada removida e objeto corrompido. Publicar o manifesto só depois de conferir os objetos.

**Aceite**  Uma alteração de textura reconverte os dependentes necessários e preserva os demais. Após cada falha induzida, a recuperação gera o mesmo conjunto de hashes da conversão limpa.

**Depende de**  [E07](CATALOGO.md#e07) · [B03](CATALOGO.md#b03)  
**Libera diretamente**  [B45](CATALOGO.md#b45) · [E11](CATALOGO.md#e11)  
**Referências na matriz**  NEXT-04, M6.1, M6.11  
[Abrir no painel](index.html#E08) · [Índice](#area0)

<a id="e09"></a>
### E09 · Garantir recarga consistente em lotes de recursos

P1 · Parcial · Porte G · assets

**Ponto de partida**  Há cobertura de recarga e de esgotamento do observador de arquivos. A troca simultânea de recursos interdependentes exige verificar o que o jogo vê em cada quadro.  
[`assets/hotreload_test.go`](../assets/hotreload_test.go)

**Trabalho**  Agrupar mudanças dependentes, validar a nova versão antes da troca e conservar a última versão válida em erro. Reexaminar o diretório após perda de eventos e liberar recursos antigos depois do último uso.

**Aceite**  Salvar material e textura em sequência, corromper um deles e corrigir. Nenhum quadro combina versões incompatíveis. Após cancelar a observação, repetir o ciclo sem crescimento de observadores ativos.

**Depende de**  [E07](CATALOGO.md#e07)  
**Libera diretamente**  —  
**Referências na matriz**  M4b.6  
[Abrir no painel](index.html#E09) · [Índice](#area0)

<a id="e10"></a>
### E10 · Definir diagnósticos de importação por perfil de entrega

P1 · Parcial · Porte M · assets

**Ponto de partida**  O importador emite avisos sobre extensões glTF opcionais. O assetbake do SDK também trata medição de volume de áudio. Um aviso pode representar perda de conteúdo relevante para o projeto.  
[`assets/bake/gltf_warn_test.go`](../assets/bake/gltf_warn_test.go)

**Trabalho**  Classificar limitações por importador e permitir que o projeto eleve avisos escolhidos a erros. Incluir arquivo, elemento, motivo, ação sugerida e valores medidos de áudio no relatório.

**Aceite**  Um glTF com extensão opcional ignorada é diagnosticado. Uma extensão obrigatória incompatível bloqueia o pacote. Testar áudio abaixo, dentro e acima da tolerância declarada e reproduzir o relatório em CI.

**Depende de**  [E07](CATALOGO.md#e07)  
**Libera diretamente**  [E11](CATALOGO.md#e11)  
**Referências na matriz**  Extensão do plano  
[Abrir no painel](index.html#E10) · [Índice](#area0)

<a id="e13"></a>
### E13 · Planejar atualizações diferenciais com recuperação

P2 · Proposta · Porte G · assets

**Ponto de partida**  A camada de arquivos virtuais dá acesso ao conteúdo empacotado. A entrega de diferenças entre versões exige definir identidade da base, remoção de arquivos e recuperação.  
[`assets/bake/vfs/vfs.go`](../assets/bake/vfs/vfs.go)

**Trabalho**  Prototipar manifesto de blocos com hashes, versão de origem e destino, espaço necessário e objetos removidos. Montar primeiro em área temporária e trocar a versão ativa após validação.

**Aceite**  Aplicar a atualização e comparar o destino ao pacote completo. Interromper no meio, simular disco cheio e base divergente. A versão anterior continua legível em cada falha.

**Depende de**  [E11](CATALOGO.md#e11)  
**Libera diretamente**  —  
**Referências na matriz**  Extensão do plano  
[Abrir no painel](index.html#E13) · [Índice](#area0)


<a id="area16"></a>
## Cinemática

<a id="a27"></a>
### A27 · Montar uma sequência com várias entidades e trilhas

P2 · Proposta · Porte X · editor + animação

**Ponto de partida**  O editor de pose depende de uma fala selecionada e usa uma cópia isolada para a prévia. O cursor de edição fica preservado ao interromper a reprodução.  
[`m11-m12/editor/studio/pose.go`](../m11-m12/editor/studio/pose.go)

**Trabalho**  Criar um documento de sequência com taxa de quadros racional, intervalos, vínculos estáveis de entidades e trilhas de transformação, clipe e evento. Separar a avaliação de um instante do disparo de eventos durante o avanço.

**Aceite**  Montar uma cena com duas personagens e um objeto. Avaliar o mesmo quadro por reprodução, salto e retorno produz as mesmas poses. Arrastar o cursor não dispara ações de jogo. Sair sem gravar restaura a cena.

**Depende de**  —  
**Libera diretamente**  [A28](CATALOGO.md#a28) · [A29](CATALOGO.md#a29) · [A30](CATALOGO.md#a30)  
**Referências na matriz**  Extensão do plano  
[Abrir no painel](index.html#A27) · [Índice](#area0)

<a id="a28"></a>
### A28 · Dirigir cortes e movimentos de câmera

P2 · Proposta · Porte G · editor + render

**Ponto de partida**  O Studio possui câmera para inspecionar a cena. Em uma sequência, a câmera escolhida em cada trecho deve ser independente da navegação do artista.  
[`m11-m12/editor/studio/viewport.go`](../m11-m12/editor/studio/viewport.go)

**Trabalho**  Vincular câmeras a intervalos e animar posição, orientação e ângulo de visão. Oferecer corte seco, transição de duração definida, alvo móvel e moldura do enquadramento final. Invalidar históricos temporais em cortes.

**Aceite**  Produzir dois cortes e uma transição. Conferir câmera ativa no quadro anterior, no exato início e no seguinte a cada troca. A primeira imagem após o corte não contém resíduo do plano anterior. Fechar devolve a câmera de edição.

**Depende de**  [A27](CATALOGO.md#a27) · [R29](CATALOGO.md#r29)  
**Libera diretamente**  [A30](CATALOGO.md#a30)  
**Referências na matriz**  Extensão do plano  
[Abrir no painel](index.html#A28) · [Índice](#area0)

<a id="a29"></a>
### A29 · Coordenar falas, legendas e retorno ao jogo

P2 · Integrar · Porte G · editor + áudio

**Ponto de partida**  O editor trata falas de personagens e suas gravações. Uma cena com duas vozes precisa coordenar os intervalos de reprodução e o controle do jogador ao terminar.  
[`m11-m12/editor/studio/dialogue.go`](../m11-m12/editor/studio/dialogue.go)

**Trabalho**  Vincular voz, texto por idioma e marcações de rosto ao tempo da cena. Definir pausa, busca, sobreposição, avanço para o final e devolução dos controles. Indicar quais ações são obrigatórias ao pular o trecho.

**Aceite**  Reproduzir duas falas sobrepostas em dois idiomas. Buscar dentro de uma fala começa no ponto certo. Pular durante a segunda interrompe ambas as vozes, remove legendas e entrega o controle uma vez. Eventos obrigatórios não se repetem.

**Depende de**  [A27](CATALOGO.md#a27)  
**Libera diretamente**  [A30](CATALOGO.md#a30)  
**Referências na matriz**  Extensão do plano  
[Abrir no painel](index.html#A29) · [Índice](#area0)

<a id="a30"></a>
### A30 · Exportar sequências quadro a quadro com áudio

P3 · Proposta · Porte G · render + ferramentas

**Ponto de partida**  O teste de captura grava as vistas do Studio em PNG. A área 3D mostra a cor de fundo porque é transparente nessa captura. A exportação precisa obter o quadro renderizado e sincronizá-lo ao áudio.  
[`m11-m12/editor/studio/capture_test.go`](../m11-m12/editor/studio/capture_test.go)

**Trabalho**  Criar fila de trabalhos com resolução, intervalo, taxa de quadros e destino. Gerar imagens numeradas e áudio sem compressão, com manifesto de entradas e falhas. Controlar o aquecimento dos efeitos temporais ao retomar.

**Aceite**  Exportar dez segundos a 24 e 30 quadros por segundo. Conferir 240 e 300 imagens e 480 mil amostras por canal a 48 kHz. Interromper e retomar sem lacunas, duplicatas ou arquivos incompletos marcados como prontos.

**Depende de**  [A27](CATALOGO.md#a27) · [A28](CATALOGO.md#a28) · [A29](CATALOGO.md#a29) · [R62](CATALOGO.md#r62)  
**Libera diretamente**  —  
**Referências na matriz**  Extensão do plano  
[Abrir no painel](index.html#A30) · [Índice](#area0)


<a id="area17"></a>
## Física

<a id="b37"></a>
### B37 · Avaliar destruição localizada e custo dos fragmentos

P3 · Investigar · Porte X · física + gameplay

**Ponto de partida**  Corpos e juntas permitem começar com peças pré-fraturadas. Uma solução completa requer limites explícitos por plataforma.  
[`physics`](../physics)

**Trabalho**  Criar um muro com ligações rompíveis, separar fragmentos relevantes de detritos visuais, limitar a quantidade ativa e recompor a partir de um estado salvo. Medir custo de colisão e do tráfego de eventos.

**Aceite**  Um impacto abre a mesma passagem ao repetir a entrada. Restaurar conserva as peças relevantes. Duplicar detritos não muda o resultado do jogo. Aprovar a expansão apenas se couber nos limites medidos.

**Depende de**  [W23](CATALOGO.md#w23)  
**Libera diretamente**  —  
**Referências na matriz**  Extensão do plano  
[Abrir no painel](index.html#B37) · [Índice](#area0)

<a id="b44"></a>
### B44 · Verificar empurradores, sensores e personagens filhos

P1 · Validar · Porte M · physics + gameplay

**Ponto de partida**  A lista histórica liga colisores cinemáticos, sobreposições e hierarquia. A versão resolvida do módulo pode mudar a cobertura.  
[`physics`](../physics)

**Trabalho**  Mover uma plataforma sob um personagem com pai transformado, um corpo dinâmico e uma caixa de gatilho. Salvar enquanto há contato, restaurar e inverter o movimento.

**Aceite**  Cada tipo de corpo produz uma entrada e uma saída por contato. Não há teleporte, perda do deslocamento herdado nem evento duplicado depois da restauração.

**Depende de**  [B43](CATALOGO.md#b43)  
**Libera diretamente**  —  
**Referências na matriz**  M3.3  
[Abrir no painel](index.html#B44) · [Índice](#area0)

<a id="w22"></a>
### W22 · Medir atravessamento de colisores finos em 3D

P1 · Investigar · Porte G · physics

**Ponto de partida**  A composição com o editor seleciona physics v0.1.0-alpha.5. O comportamento de objetos rápidos precisa ser medido nessa versão para evitar conclusões baseadas apenas na árvore local.  
[`m11-m12/editor/go.mod`](../m11-m12/editor/go.mod)

**Trabalho**  Variar a razão entre deslocamento por tick e espessura de parede para esfera, cápsula e caixa. Se houver perda de contato, avaliar varredura até o primeiro impacto e limites de subpassos.

**Aceite**  Registrar a primeira velocidade problemática por forma e o custo por corpo. Para a faixa declarada, nenhum objeto cruza a barreira sem contato e o replay mantém a ordem dos impactos.

**Depende de**  —  
**Libera diretamente**  —  
**Referências na matriz**  M3.3  
[Abrir no painel](index.html#W22) · [Índice](#area0)

<a id="w23"></a>
### W23 · Controlar repouso, rolamento e estabilidade de juntas

P2 · Parcial · Porte G · physics

**Ponto de partida**  A versão selecionada tem corpos, atrito e juntas. Esferas rolando e correntes sob carga exigem medições de dissipação e alongamento próprias.  
[`m11-m12/editor/go.mod`](../m11-m12/editor/go.mod)

**Trabalho**  Criar ensaios de esfera em plano e rampa, pilha e corrente de dez elos. Comparar resistência ao rolamento configurável e iterações do solucionador, preservando o comportamento anterior por padrão.

**Aceite**  Publicar energia, tempo até repouso, alongamento máximo e custo por configuração. O repouso se mantém sem impulsos externos e restaurar no meio preserva os resultados.

**Depende de**  —  
**Libera diretamente**  [B37](CATALOGO.md#b37)  
**Referências na matriz**  Extensão do plano  
[Abrir no painel](index.html#W23) · [Índice](#area0)

<a id="w24"></a>
### W24 · Tratar cavernas e pontes sobre terreno sólido

P1 · Integrar · Porte G · physics

**Ponto de partida**  O terreno por altura representa solo maciço abaixo da superfície. Uma passagem subterrânea precisa de uma abertura e de colisores que distingam teto e piso.  
[`m13-m16/trogon/cmd/internal/tour/tour.go`](../m13-m16/trogon/cmd/internal/tour/tour.go)

**Trabalho**  Definir onde retirar a superfície contínua e inserir geometria local de colisão. Sincronizar a troca com o carregamento da célula e com as consultas de chão.

**Aceite**  Percorrer o teto da caverna, seu interior e uma ponte em dois sentidos. Cada consulta identifica a superfície esperada e o personagem não é expulso para o nível superior após recarga.

**Depende de**  —  
**Libera diretamente**  [W28](CATALOGO.md#w28)  
**Referências na matriz**  M8-01  
[Abrir no painel](index.html#W24) · [Índice](#area0)

<a id="w25"></a>
### W25 · Prototipar veículos com suspensão e contato por roda

P3 · Proposta · Porte X · physics

**Ponto de partida**  Os testes de estrada fornecem trajetos para avaliar extensão da física. O comportamento de um veículo exige distinguir contato, suspensão e aderência de cada roda.  
[`worlds/roadtest`](../worlds/roadtest)

**Trabalho**  Montar um veículo de referência com direção, freio, torque e suspensão regulável. Registrar forças por roda e testar transições entre solo, ponte e rampa.

**Aceite**  Comparar frenagem em duas aderências, partida em rampa, perda de contato e retorno ao solo. A mesma sequência de entradas repete distância de parada e contatos dentro da tolerância documentada.

**Depende de**  —  
**Libera diretamente**  —  
**Referências na matriz**  Extensão do plano  
[Abrir no painel](index.html#W25) · [Índice](#area0)


<a id="area18"></a>
## Gameplay

<a id="b31"></a>
### B31 · Remapear controles por ação, dispositivo e contexto

P1 · Proposta · Porte G · input + gameplay

**Ponto de partida**  Menu e jogo já consomem entrada. Um perfil editável precisa conciliar ações simultâneas e preferências de acessibilidade.  
[`gameui/input.go`](../gameui/input.go)

**Trabalho**  Separar dispositivo físico e ação lógica. Definir zonas mortas, curvas, alternância ou retenção, prioridade do menu e tratamento de conflito. Recarregar o perfil após reconexão.

**Aceite**  Alternar teclado e controle atualiza as dicas. Um conflito pode ser cancelado sem perder o perfil, sempre existe uma forma de voltar e a rota lógica reproduz o mesmo resultado.

**Depende de**  [B17](CATALOGO.md#b17)  
**Libera diretamente**  —  
**Referências na matriz**  U19, U19-editor, U19-labels, M3.2, M6.5  
[Abrir no painel](index.html#B31) · [Índice](#area0)

<a id="w12"></a>
### W12 · Versionar o progresso salvo entre revisões do jogo

P1 · Proposta · Porte G · gameplay

**Ponto de partida**  A sessão tem checkpoints de simulação. Evoluir o conteúdo exige decidir como tratar campos antigos e entidades removidas do progresso persistente.  
[`waterworks/game/session/checkpoint.go`](../waterworks/game/session/checkpoint.go)

**Trabalho**  Definir um registro de progresso com versão, IDs estáveis e migrações testáveis. Separar informações permanentes do estado transitório e manter uma cópia recuperável na gravação.

**Aceite**  Carregar um save anterior após renomear um item e remover uma sala. Confirmar o destino definido na migração, recusar versão futura e recuperar o último save íntegro após escrita interrompida.

**Depende de**  —  
**Libera diretamente**  —  
**Referências na matriz**  M6.3  
[Abrir no painel](index.html#W12) · [Índice](#area0)

<a id="w13"></a>
### W13 · Extrair interações e objetivos reutilizáveis

P1 · Proposta · Porte G · gameplay

**Ponto de partida**  Waterworks liga ações a objetos e ao estado da sessão. Outro projeto precisa conseguir definir condições, resultados e cancelamento sem depender dessas salas.  
[`waterworks/game/session/controller.go`](../waterworks/game/session/controller.go)

**Trabalho**  Criar operações para obter item, consumir, ativar e avançar objetivo com pré-condições explícitas. Tratar duas ativações no mesmo tick e interrupção por saída da área.

**Aceite**  Recriar a sequência fusível e bomba e uma variante de chave e porta em outro mapa. Cada item é consumido no máximo uma vez e restaurar no meio preserva o objetivo.

**Depende de**  —  
**Libera diretamente**  —  
**Referências na matriz**  Extensão do plano  
[Abrir no painel](index.html#W13) · [Índice](#area0)

<a id="w14"></a>
### W14 · Modelar habilidades, atributos e efeitos temporários

P2 · Proposta · Porte G · gameplay

**Ponto de partida**  O núcleo oferece ações de entrada. Habilidades precisam de regras próprias de custo, duração, bloqueio e combinação de efeitos.  
[`core/actions.go`](../core/actions.go)

**Trabalho**  Implementar definições por dados com atributos, etiquetas de estado, recarga em ticks e efeitos acumuláveis ou exclusivos. Definir ordem de expiração, interrupção e reembolso.

**Aceite**  Testar uma corrida que consome energia, um atordoamento que a interrompe e dois bônus simultâneos. O replay e o checkpoint no meio do efeito reproduzem os mesmos valores por tick.

**Depende de**  —  
**Libera diretamente**  —  
**Referências na matriz**  Extensão do plano  
[Abrir no painel](index.html#W14) · [Índice](#area0)


<a id="area19"></a>
## IA

<a id="w30"></a>
### W30 · Reutilizar percepção e memória de estímulos

P2 · Proposta · Porte G · ai

**Ponto de partida**  A sessão testa diálogo condicionado à visibilidade e também possui distrações. São cenários concretos para extrair um modelo de percepção reutilizável.  
[`waterworks/game/session/dialogue_test.go`](../waterworks/game/session/dialogue_test.go)

**Trabalho**  Representar fonte, sentido, posição percebida, intensidade e validade em ticks. Aplicar alcance, visão obstruída e prioridade entre ruídos e alvos, com explicação do descarte.

**Aceite**  Uma porta fechada corta a visão e o som segue a atenuação definida. A distração expira no tick esperado e restaurar a memória reproduz a escolha entre duas fontes.

**Depende de**  —  
**Libera diretamente**  [W31](CATALOGO.md#w31)  
**Referências na matriz**  Extensão do plano  
[Abrir no painel](index.html#W30) · [Índice](#area0)

<a id="w31"></a>
### W31 · Compor comportamentos com interrupções rastreáveis

P2 · Proposta · Porte G · ai

**Ponto de partida**  A patrulha coordena destinos e movimento por código do jogo. Um comportamento configurável precisa explicar por que uma tarefa começou ou foi interrompida.  
[`waterworks/game/session/patrol.go`](../waterworks/game/session/patrol.go)

**Trabalho**  Modelar estados de patrulha, investigação e retorno com memória tipada e condições de transição. Cancelar solicitações de caminho antigas e registrar a regra que venceu em cada tick.

**Aceite**  Durante uma investigação, fechar a passagem e emitir outro estímulo. A resposta antiga é descartada, o agente retoma a patrulha e a sequência de transições permanece igual no replay.

**Depende de**  [W30](CATALOGO.md#w30)  
**Libera diretamente**  —  
**Referências na matriz**  Extensão do plano  
[Abrir no painel](index.html#W31) · [Índice](#area0)

<a id="w32"></a>
### W32 · Selecionar posições por consultas espaciais pontuadas

P2 · Proposta · Porte G · ai

**Ponto de partida**  A grade fornece transitabilidade e consulta de caminho. Escolher uma posição de cobertura exige comparar vários candidatos válidos.  
[`navigation/grid.go`](../navigation/grid.go)

**Trabalho**  Gerar pontos próximos, filtrar por alcance, visibilidade e acesso, pontuar distância e custo de trajeto. Definir desempate estável e registrar a contribuição de cada critério.

**Aceite**  Em um mapa com duas coberturas equivalentes, inverter a ordem de enumeração conserva a escolha. Bloquear a primeira seleciona a segunda e bloquear ambas devolve ausência de posição válida.

**Depende de**  —  
**Libera diretamente**  —  
**Referências na matriz**  Extensão do plano  
[Abrir no painel](index.html#W32) · [Índice](#area0)


<a id="area20"></a>
## Mundos

<a id="b12"></a>
### B12 · Provar que terrenos e biomas vêm do grafo

P1 · Validar · Porte M · worlds + procedural

**Ponto de partida**  Há geração de alturas e recortes. A relação com as saídas tipadas deve ser rastreável até a fronteira.  
[`worlds/terrain.go`](../worlds/terrain.go)

**Trabalho**  Ligar os campos de altura, umidade e cobertura a uma semente comum. Comparar geração por região, por vizinho e em lote, incluindo transição entre biomas.

**Aceite**  Células vizinhas concordam em altura e normal. O mapa de cobertura mantém continuidade e mudar uma regra local identifica precisamente as células afetadas.

**Depende de**  [B09](CATALOGO.md#b09) · [W16](CATALOGO.md#w16)  
**Libera diretamente**  [B13](CATALOGO.md#b13)  
**Referências na matriz**  WORLDS-01  
[Abrir no painel](index.html#B12) · [Índice](#area0)

<a id="b13"></a>
### B13 · Validar estradas e marcos em cem sementes

P1 · Validar · Porte M · worlds + navegação

**Ponto de partida**  Há gerador de estradas e ensaios de rota. A conectividade precisa chegar ao agente com suas restrições reais.  
[`worlds/roads.go`](../worlds/roads.go)

**Trabalho**  Fixar cem sementes no relatório. Percorrer do ponto central a cada destino obrigatório com o mesmo raio e degrau do agente. Introduzir uma encosta intransponível de controle.

**Aceite**  Cada destino das cem sementes é alcançável ou o caso fica aberto com semente, célula bloqueada e regra. O caso negativo acusa a subida impossível sem teletransportar o agente.

**Depende de**  [B12](CATALOGO.md#b12) · [W05](CATALOGO.md#w05)  
**Libera diretamente**  —  
**Referências na matriz**  M8-04, WORLDS-02  
[Abrir no painel](index.html#B13) · [Índice](#area0)

<a id="b14"></a>
### B14 · Impedir a publicação de um interior sem solução

P1 · Validar · Porte M · worlds + gameplay

**Ponto de partida**  O módulo de interiores contém um solucionador. A validade depende de chaves, portas e objetivo.  
[`worlds/solve.go`](../worlds/solve.go)

**Trabalho**  Gerar o trajeto inicial, simular inventário e ordem de portas e tentar colocar a chave atrás da própria fechadura. Conferir a solução no jogo.

**Aceite**  O percurso válido chega ao objetivo a partir da entrada. O inválido identifica chave e porta, rejeita a publicação e mantém a última sala jogável.

**Depende de**  [B09](CATALOGO.md#b09) · [W05](CATALOGO.md#w05)  
**Libera diretamente**  [B15](CATALOGO.md#b15)  
**Referências na matriz**  WORLDS-03  
[Abrir no painel](index.html#B14) · [Índice](#area0)

<a id="b15"></a>
### B15 · Jogar o mesmo desenho em duas e três dimensões

P1 · Integrar · Porte G · editor + worlds

**Ponto de partida**  Existe uma representação de layout e há duas projeções. A equivalência deve ser definida em marcos lógicos.  
[`procedural/layout.go`](../procedural/layout.go)

**Trabalho**  Mapear IDs de sala, ligação e objetivo para colisores de cada projeção. Gravar a rota, travar uma sala e regenerar suas vizinhas.

**Aceite**  As duas execuções visitam os mesmos marcos na mesma ordem e terminam no mesmo estado lógico. A sala travada e suas saídas permanecem válidas.

**Depende de**  [B14](CATALOGO.md#b14) · [B10](CATALOGO.md#b10) · [A06](CATALOGO.md#a06) · [A09](CATALOGO.md#a09)  
**Libera diretamente**  —  
**Referências na matriz**  WORLDS-04  
[Abrir no painel](index.html#B15) · [Índice](#area0)

<a id="b36"></a>
### B36 · Esculpir o terreno e pintar vegetação em camadas

P2 · Proposta · Porte G · editor + worlds

**Ponto de partida**  Campos de altura e biomas dão uma base gerada. A intervenção manual deve sobreviver a nova semente.  
[`worlds/terrain.go`](../worlds/terrain.go)

**Trabalho**  Guardar pinceladas separadas da geração, com intensidade, suavização e máscara de exclusão. Atualizar colisão, navegação e distribuição de vegetação apenas nas regiões afetadas.

**Aceite**  Uma trilha pintada cruza uma costura sem degrau ou árvore no caminho. Trocar a semente preserva a intervenção e desfazer restaura geometria e navegação anteriores.

**Depende de**  [B08](CATALOGO.md#b08) · [W17](CATALOGO.md#w17)  
**Libera diretamente**  —  
**Referências na matriz**  Extensão do plano  
[Abrir no painel](index.html#B36) · [Índice](#area0)


<a id="area21"></a>
## Operação

<a id="e34"></a>
### E34 · Ensaiar implantação gradual e retorno à versão anterior

P3 · Proposta · Porte G · trogon

**Ponto de partida**  A ativação local das ferramentas é um ponto de partida. Uma distribuição contínua de jogos precisa definir quem recebe a versão, como reconhecer regressões e como preservar os dados do jogador.  
[`m13-m16/trogon/packaging/sdk-tools.sh`](../m13-m16/trogon/packaging/sdk-tools.sh)

**Trabalho**  Criar ambiente de ensaio com grupo piloto, versão estável e critérios de interrupção. Usar métricas agregadas opcionais de inicialização, falhas e reconexão. Verificar compatibilidade de dados antes de reverter e manter cópia recuperável.

**Aceite**  Simular aumento de falhas, interromper a promoção e restaurar a versão estável no grupo piloto. O restante permanece inalterado. Usuários sem coleta habilitada continuam jogando e os arquivos de progresso permanecem recuperáveis.

**Depende de**  [E30](CATALOGO.md#e30) · [E33](CATALOGO.md#e33)  
**Libera diretamente**  —  
**Referências na matriz**  Extensão do plano  
[Abrir no painel](index.html#E34) · [Índice](#area0)


<a id="area22"></a>
## Plataformas

<a id="b32"></a>
### B32 · Testar monitor, apresentação e captura de ponteiro

P1 · Validar · Porte M · plataforma + render

**Ponto de partida**  O suporte por janela varia. O calendário distingue identificação da tela, modos de apresentação e bloqueio do ponteiro.  
[`m13-m16/trogon/docs/platforms.md`](../m13-m16/trogon/docs/platforms.md)

**Trabalho**  Trocar monitor em janela e em tela cheia, recusar captura, alternar foco e pedir um modo indisponível. Registrar taxa, escala, área útil e modo realmente usado.

**Aceite**  A janela volta à área visível ao remover a tela. Perder foco solta o ponteiro. O modo alternativo é indicado e o relatório de latência registra o monitor correto.

**Depende de**  [E23](CATALOGO.md#e23)  
**Libera diretamente**  —  
**Referências na matriz**  U24, U20-restore, U20, U21, M3.2, M4a.16, M6.8  
[Abrir no painel](index.html#B32) · [Índice](#area0)

<a id="e23"></a>
### E23 · Revalidar Linux em X11, Wayland e XWayland

P1 · Validar · Porte M · trogon + upstream

**Ponto de partida**  Há relatos históricos de movimento espúrio com ponteiro capturado e escala de 150%, além de observações sobre inicialização em XWayland. É preciso repetir os casos na revisão integrada.  
[`m13-m16/trogon/docs/upstream/x11-scaled-lock.md`](../m13-m16/trogon/docs/upstream/x11-scaled-lock.md)

**Trabalho**  Registrar compositor, escala, driver e backend efetivo. Medir início a frio, captura do mouse parado, troca de monitor, perda e retorno de foco e composição de texto com método de entrada. Verificar também o executável nas distribuições e runtimes Linux declarados, incluindo sobreposição de jogo quando suportada.

**Aceite**  Em 100% e 150% de escala, o cursor parado não move a câmera, a captura é liberada ao sair, o texto é confirmado uma única vez e a primeira imagem aparece dentro do prazo registrado pelo ensaio.

**Depende de**  [E02](CATALOGO.md#e02)  
**Libera diretamente**  [B32](CATALOGO.md#b32) · [E27](CATALOGO.md#e27) · [E35](CATALOGO.md#e35)  
**Referências na matriz**  U7b, U7c  
[Abrir no painel](index.html#E23) · [Índice](#area0)

<a id="e24"></a>
### E24 · Executar a distribuição Windows em instalação limpa

P2 · Validar · Porte G · trogon

**Ponto de partida**  O SDK fornece uma ferramenta para o manifesto do Windows e a matriz registra compilação cruzada. Manifesto e compilação não exercitam dispositivos nem instalação nativa.  
[`m13-m16/trogon/tools/winmanifest`](../m13-m16/trogon/tools/winmanifest)

**Trabalho**  Quando a plataforma entrar no escopo de homologação, verificar o manifesto incorporado e abrir uma amostra empacotada em cada arquitetura Windows anunciada. Testar caminho com Unicode, DPI por monitor, troca de dispositivo de áudio, controle, suspensão e retorno.

**Aceite**  Sem Go nem checkout, o jogo inicia com usuário comum, carrega a cena, salva dados em área gravável e retorna da suspensão sem duplicar comandos. Anexar evidência de áudio, foco e DPI por arquitetura testada.

**Depende de**  [E03](CATALOGO.md#e03)  
**Libera diretamente**  —  
**Referências na matriz**  M7.9  
[Abrir no painel](index.html#E24) · [Índice](#area0)

<a id="e25"></a>
### E25 · Validar o aplicativo macOS fora da máquina de desenvolvimento

P2 · Validar · Porte G · trogon

**Ponto de partida**  A ferramenta macapp prepara a estrutura do aplicativo. O pacote precisa ser exercitado nas arquiteturas macOS declaradas e pelo canal de distribuição escolhido.  
[`m13-m16/trogon/tools/macapp`](../m13-m16/trogon/tools/macapp)

**Trabalho**  Quando a plataforma entrar no escopo de homologação, conferir Info.plist, caminhos de recursos, identidade do aplicativo e permissões de escrita. Verificar assinatura e avaliação do sistema quando o canal as exigir. Ensaiar abertura pelo Finder, tela cheia, áudio e reativação.

**Aceite**  Em cada arquitetura testada, uma conta limpa abre a cópia distribuída sem depender do diretório corrente, muda de monitor, retoma o som e encerra sem processo residual. Registrar restrições específicas do canal.

**Depende de**  [E03](CATALOGO.md#e03)  
**Libera diretamente**  —  
**Referências na matriz**  M7.9  
[Abrir no painel](index.html#E25) · [Índice](#area0)

<a id="e26"></a>
### E26 · Verificar o jogo WebAssembly no navegador

P2 · Validar · Porte G · trogon

**Ponto de partida**  O arquivo de compilações inclui js/wasm. A compilação cobre o binário e deixa em aberto o carregamento no navegador e as restrições de APIs da Web.  
[`m13-m16/builds.json`](../m13-m16/builds.json)

**Trabalho**  Preparar página com o carregador compatível com a versão de Go, recursos servidos por HTTP e indicação de progresso. Ensaiar ativação de áudio, captura do ponteiro, troca de aba, limites de armazenamento e ausência de UDP direto.

**Aceite**  Em cada navegador anunciado, carregar a cena com cache frio e quente e retomar após ocultar a aba. Simular recurso ausente e permissão negada. A página mostra falha recuperável e identifica recursos indisponíveis.

**Depende de**  [E03](CATALOGO.md#e03)  
**Libera diretamente**  —  
**Referências na matriz**  M7.5  
[Abrir no painel](index.html#E26) · [Índice](#area0)

<a id="e27"></a>
### E27 · Manter uma matriz de suporte por recurso e ambiente

P1 · Integrar · Porte M · trogon

**Ponto de partida**  A tabela distingue compilação, CI, informação de origem e medição. Os sete alvos compilados não têm necessariamente a mesma cobertura de execução.  
[`m13-m16/trogon/docs/platforms.md`](../m13-m16/trogon/docs/platforms.md)

**Trabalho**  Gerar uma linha por alvo e colunas para janela, GPU, áudio, controle, rede, editor e ferramentas. Ligar cada afirmação à revisão e ao ensaio nativo, emulado ou cruzado correspondente. Registrar alternativas e limitações.

**Aceite**  Todos os alvos dos builds aparecem, inclusive os sem hardware disponível. Apenas resultados na revisão escolhida promovem um recurso a testado. Uma prova ausente ou desatualizada aparece explicitamente como pendência.

**Depende de**  [E06](CATALOGO.md#e06) · [E23](CATALOGO.md#e23)  
**Libera diretamente**  [E35](CATALOGO.md#e35)  
**Referências na matriz**  NEXT-07, M7.8  
[Abrir no painel](index.html#E27) · [Índice](#area0)


<a id="area23"></a>
## Procedural

<a id="b09"></a>
### B09 · Reutilizar nós tipados entre floresta e cenário interno

P1 · Validar · Porte M · procedural

**Ponto de partida**  O código contém validação de grafo. A abrangência deve ser demonstrada por saídas espaciais diferentes.  
[`procedural/graph.go`](../procedural/graph.go)

**Trabalho**  Compartilhar amostragem e filtros entre distribuição de árvores e colocação de objetos numa sala. Injetar uma conexão incompatível e um ciclo em subgrafo.

**Aceite**  Os dois grafos válidos repetem as saídas a cada semente. Os inválidos identificam nós e portas antes da execução e não publicam fragmentos.

**Depende de**  —  
**Libera diretamente**  [B10](CATALOGO.md#b10) · [B12](CATALOGO.md#b12) · [B14](CATALOGO.md#b14) · [W16](CATALOGO.md#w16) · [W17](CATALOGO.md#w17)  
**Referências na matriz**  PROCEDURAL-01  
[Abrir no painel](index.html#B09) · [Índice](#area0)

<a id="b10"></a>
### B10 · Inspecionar, executar e aplicar um ramo no Studio

P1 · Integrar · Porte G · editor + procedural

**Ponto de partida**  A edição e a validação do grafo têm código próprio. A entrega inclui o percurso com viewport e desfazer.  
[`m11-m12/editor/procgraph/check.go`](../m11-m12/editor/procgraph/check.go)

**Trabalho**  Navegar do erro até a ligação, destacar saídas da célula, refazer apenas o ramo e comparar com a versão anterior. Aplicar a prévia como uma transação única.

**Aceite**  Uma ligação inválida é selecionável, ramos alheios não são recalculados e uma instância bloqueada permanece igual. Desfazer reverte a geração inteira.

**Depende de**  [B09](CATALOGO.md#b09) · [B04](CATALOGO.md#b04)  
**Libera diretamente**  [B11](CATALOGO.md#b11) · [B15](CATALOGO.md#b15)  
**Referências na matriz**  PROCEDURAL-03  
[Abrir no painel](index.html#B10) · [Índice](#area0)

<a id="b11"></a>
### B11 · Comparar uma proposta procedural sem alterar a cena

P1 · Integrar · Porte M · agentes + editor

**Ponto de partida**  Mudanças de grafo e sugestões do laboratório têm fluxos distintos.  
[`m11-m12/editor/procgraph/edits.go`](../m11-m12/editor/procgraph/edits.go)

**Trabalho**  Executar a proposta em cópia isolada para sementes fixas. Mostrar alterações por célula e por regra. Verificar versão de origem e intervalos antes da aplicação.

**Aceite**  Casos locais recusam proposta antiga ou fora da faixa. Cancelar preserva os dois hashes originais. Aceitar registra o autor e permite desfazer em uma operação.

**Depende de**  [B10](CATALOGO.md#b10) · [W16](CATALOGO.md#w16) · [W07](CATALOGO.md#w07)  
**Libera diretamente**  —  
**Referências na matriz**  PROCEDURAL-04  
[Abrir no painel](index.html#B11) · [Índice](#area0)

<a id="w15"></a>
### W15 · Rastrear a origem de cada instância gerada

P1 · Parcial · Porte M · procedural

**Ponto de partida**  O grafo já tipa as ligações e controla a avaliação. Para investigar uma instância deslocada interessa saber quais entradas e operações a produziram.  
[`procedural/graph.go`](../procedural/graph.go)

**Trabalho**  Adicionar rastreamento opcional por ID de saída, nó, semente, célula e entradas. Permitir reproduzir apenas o trecho relevante e limitar a memória reservada para o histórico.

**Aceite**  Ao deslocar uma entrada, identificar a primeira operação que mudou a posição. Os hashes das saídas coincidem com o rastreamento ligado e desligado.

**Depende de**  —  
**Libera diretamente**  —  
**Referências na matriz**  PROCEDURAL-03  
[Abrir no painel](index.html#W15) · [Índice](#area0)

<a id="w16"></a>
### W16 · Conferir reconstrução incremental nas bordas

P1 · Validar · Porte M · procedural

**Ponto de partida**  O gerador trata alcance das alterações e cancelamento por células. Alterações na fronteira podem afetar mais de uma vizinha.  
[`procedural/cells.go`](../procedural/cells.go)

**Trabalho**  Comparar geração completa e incremental para edições no centro, na aresta e no canto. Cancelar durante uma atualização e repetir em outra ordem de células.

**Aceite**  Os conjuntos ordenados de IDs, transformações e limites são iguais para cada semente. O cancelamento conserva a última versão válida e células fora do alcance permanecem intactas.

**Depende de**  [B09](CATALOGO.md#b09)  
**Libera diretamente**  [B11](CATALOGO.md#b11) · [B12](CATALOGO.md#b12) · [W17](CATALOGO.md#w17)  
**Referências na matriz**  PROCEDURAL-02  
[Abrir no painel](index.html#W16) · [Índice](#area0)

<a id="w21"></a>
### W21 · Gerar cursos de água e travessias coerentes

P2 · Proposta · Porte G · worlds

**Ponto de partida**  A geração de estradas considera água e declive. Redes de drenagem e travessias exigem coordenar as alturas e rotas em células vizinhas.  
[`worlds/roads.go`](../worlds/roads.go)

**Trabalho**  Derivar canais e bacias da elevação, reservar margens e permitir pontes ou desvios segundo as restrições da rota. Explicar falhas com semente e trecho afetado.

**Aceite**  Em mapas com vale, ilha e planalto, verificar continuidade nas bordas e ausência de trechos que sobem contra o fluxo definido. Cada destino fica acessível ou recebe uma justificativa reproduzível.

**Depende de**  —  
**Libera diretamente**  [R60](CATALOGO.md#r60)  
**Referências na matriz**  Extensão do plano  
[Abrir no painel](index.html#W21) · [Índice](#area0)


<a id="area24"></a>
## SDK

<a id="b33"></a>
### B33 · Auditar cada correção mantida em fork

P1 · Integrar · Porte M · SDK + mantenedores

**Ponto de partida**  A agenda separa itens planejados, enviados, adiados, mantidos localmente e concluídos. Uma mudança aceita pode ainda não existir na versão fixada.  
[`m13-m16/trogon/docs/upstream/README.md`](../m13-m16/trogon/docs/upstream/README.md)

**Trabalho**  Para cada linha da matriz, registrar revisão, reprodução mínima e comportamento com e sem o ajuste. Conferir também diferenças de UI, GoGPU, wgpu e texto que não têm uma nova versão publicada.

**Aceite**  Cada ajuste tem responsável e condição objetiva de retirada. Só remover em uma cópia de teste após reproduzir a solução na versão escolhida e passar os dois consumidores. Nenhuma publicação automática.

**Depende de**  [E01](CATALOGO.md#e01)  
**Libera diretamente**  —  
**Referências na matriz**  M3.1, M3.23  
[Abrir no painel](index.html#B33) · [Índice](#area0)

<a id="b35"></a>
### B35 · Versionar e distribuir extensões de projeto

P2 · Proposta · Porte G · SDK + editor

**Ponto de partida**  O editor já expõe extensão. O plano amplia a distribuição e a compatibilidade em projetos distintos.  
[`m11-m12/editor/extension/extension.go`](../m11-m12/editor/extension/extension.go)

**Trabalho**  Definir manifesto, dependências, versão de API, alvos, comandos e recursos. Resolver ordem, rejeitar ciclos e oferecer inicialização com extensões opcionais desativadas.

**Aceite**  Instalar o exemplo em dois projetos limpos, atualizar e reverter. Versão incompatível indica o intervalo aceito antes de iniciar e desativar conserva dados do projeto.

**Depende de**  [E05](CATALOGO.md#e05)  
**Libera diretamente**  —  
**Referências na matriz**  Extensão do plano  
[Abrir no painel](index.html#B35) · [Índice](#area0)

<a id="e03"></a>
### E03 · Fixar dependências publicáveis do SDK

P0 · Integrar · Porte M · trogon

**Ponto de partida**  As pseudoversões de editor e render em go.mod diferem dos diretórios usados por go.work. Um consumidor externo resolve as versões publicadas.  
[`m13-m16/trogon/go.mod`](../m13-m16/trogon/go.mod)

**Trabalho**  Disponibilizar primeiro as revisões de dependências e atualizar go.mod, go.sum e a tabela de versões do SDK. Revisar alterações transitivas e eliminar dependência de caminhos locais.

**Aceite**  Com cache limpo e GOWORK=off, go mod verify e go list -m all confirmam as revisões escolhidas. Uma segunda execução de go mod tidy deixa a árvore intacta.

**Depende de**  [E02](CATALOGO.md#e02)  
**Libera diretamente**  [E05](CATALOGO.md#e05) · [E06](CATALOGO.md#e06) · [E11](CATALOGO.md#e11) · [E12](CATALOGO.md#e12) · [E14](CATALOGO.md#e14) · [E24](CATALOGO.md#e24) · [E25](CATALOGO.md#e25) · [E26](CATALOGO.md#e26) · [E32](CATALOGO.md#e32)  
**Referências na matriz**  U0, M3.1  
[Abrir no painel](index.html#E03) · [Índice](#area0)

<a id="e05"></a>
### E05 · Ensaiar a atualização e a reversão em projetos consumidores

P1 · Validar · Porte M · trogon

**Ponto de partida**  O sdkverify exercita Waterworks e Playtest com a dependência original, a candidata e a reversão. A ferramenta registra saídas e resultados de execução.  
[`m13-m16/trogon/tools/sdkverify`](../m13-m16/trogon/tools/sdkverify)

**Trabalho**  Rodar a sequência para a versão candidata em diretórios descartáveis de consumidor. Anexar os diffs de dependências e explicar alterações de comportamento ou hashes previstas para a versão.

**Aceite**  Os dois projetos compilam e executam nas três etapas. A reversão restaura as dependências e os resultados iniciais. Uma versão propositalmente indisponível gera falha identificável.

**Depende de**  [E03](CATALOGO.md#e03) · [W05](CATALOGO.md#w05)  
**Libera diretamente**  [B35](CATALOGO.md#b35) · [E12](CATALOGO.md#e12) · [E35](CATALOGO.md#e35)  
**Referências na matriz**  NEXT-05, M7.10  
[Abrir no painel](index.html#E05) · [Índice](#area0)

<a id="e12"></a>
### E12 · Distribuir as ferramentas do SDK em ambiente limpo

P1 · Integrar · Porte M · trogon

**Ponto de partida**  O empacotamento das ferramentas cobre Linux amd64 e há ensaio em contêiner sem rede, Go ou Git. Esse resultado é separado do pacote do jogo.  
[`m13-m16/trogon/packaging/clean-machine.sh`](../m13-m16/trogon/packaging/clean-machine.sh)

**Trabalho**  Ligar a prova ao processo de lançamento. Verificar assetbake, scenefmt, toolcheck, versions.json, arquivo exportado, importação e reversão com usuário sem privilégios.

**Aceite**  Construir duas vezes da mesma revisão, comparar os arquivos distribuídos e executar o conjunto em contêiner limpo. Corromper um arquivo deve impedir ativação e manter utilizável a instalação anterior.

**Depende de**  [E03](CATALOGO.md#e03) · [E05](CATALOGO.md#e05)  
**Libera diretamente**  [B48](CATALOGO.md#b48) · [E33](CATALOGO.md#e33)  
**Referências na matriz**  NEXT-06  
[Abrir no painel](index.html#E12) · [Índice](#area0)

<a id="e32"></a>
### E32 · Separar alertas de dependências das atualizações aprovadas

P2 · Integrar · Porte M · trogon

**Ponto de partida**  O canário semanal testa dependências e versões candidatas de Go em cópia temporária. Ele pode encerrar com sucesso mesmo ao registrar regressões. O atualizador de plugins tem política própria para versões elegíveis.  
[`m13-m16/trogon/tools/canary/main.go`](../m13-m16/trogon/tools/canary/main.go)

**Trabalho**  Interpretar o relatório de cada etapa, classificar incompatibilidade de API, falha de download, alteração em fork e regressão de testes. Encaminhar a atualização escolhida ao fluxo de revisão e de verificação dos consumidores.

**Aceite**  Uma dependência incompatível produz alerta com módulo, versão e primeira prova afetada mesmo quando o canário sai com código zero. A execução consultiva deixa go.mod e go.sum intactos e a CI da candidata permanece independente.

**Depende de**  [E03](CATALOGO.md#e03)  
**Libera diretamente**  —  
**Referências na matriz**  Extensão do plano  
[Abrir no painel](index.html#E32) · [Índice](#area0)

<a id="e33"></a>
### E33 · Rastrear a procedência do pacote distribuído

P1 · Parcial · Porte M · trogon

**Ponto de partida**  O pacote de ferramentas inclui verificações de versão e integridade. Jogo, ferramentas, bibliotecas, forks e conteúdo artístico exigem uma relação verificável entre os itens entregues e as origens usadas.  
[`m13-m16/trogon/packaging/README.md`](../m13-m16/trogon/packaging/README.md)

**Trabalho**  Gerar inventário de componentes e ativos com versão, origem, hashes, avisos de licença e atribuição disponíveis. Vincular o manifesto à revisão e ao mecanismo de autenticidade escolhido para cada canal. Separar integridade local de confirmação de autoria.

**Aceite**  Rastrear um binário e um recurso até a origem registrada. Sinalizar itens sem informação de distribuição. Uma substituição do pacote e do arquivo de hashes é detectada por uma referência de confiança independente no canal que a exigir.

**Depende de**  [E11](CATALOGO.md#e11) · [E12](CATALOGO.md#e12)  
**Libera diretamente**  [E34](CATALOGO.md#e34) · [E35](CATALOGO.md#e35)  
**Referências na matriz**  M3.21, M6.2  
[Abrir no painel](index.html#E33) · [Índice](#area0)

<a id="w09"></a>
### W09 · Comparar extensões Go, Rust e C++ no mesmo cenário

P1 · Validar · Porte M · sdk

**Ponto de partida**  Os exemplos de extensão por processo resolvem o mesmo fluxo. Os testes podem pular uma linguagem sem compilador disponível.  
[`m13-m16/trogon/plugin/README.md`](../m13-m16/trogon/plugin/README.md)

**Trabalho**  Rodar a mesma entrada nos três executáveis, guardar a sequência de respostas e simular encerramento durante uma chamada. Distinguir linguagem indisponível de teste aprovado.

**Aceite**  Em 13 ticks, cada exemplo reproduz um agente isolado, um campo construído e 12 reutilizações. A interrupção libera o processo e impede aplicar resposta parcial.

**Depende de**  —  
**Libera diretamente**  —  
**Referências na matriz**  Extensão do plano  
[Abrir no painel](index.html#W09) · [Índice](#area0)

<a id="w10"></a>
### W10 · Recarregar lógica sem corromper tarefas suspensas

P2 · Investigar · Porte G · core

**Ponto de partida**  A execução de scripts associa tarefas ao proprietário e fixa a ordem por tick. Uma tarefa suspensa contém estado que pode depender da versão antiga.  
[`core/script/script.go`](../core/script/script.go)

**Trabalho**  Definir os pontos em que se pode trocar a lógica. Testar recriação de tarefas a partir de estado declarado e recusar trocas sem migração quando houver execução em curso.

**Aceite**  Trocar a lógica durante uma espera, remover o proprietário e restaurar o estado em casos separados. Nenhum evento dispara duas vezes e uma troca incompatível mantém a versão anterior executável.

**Depende de**  —  
**Libera diretamente**  —  
**Referências na matriz**  M3.4  
[Abrir no painel](index.html#W10) · [Índice](#area0)

<a id="w11"></a>
### W11 · Compilar lógica visual para execução determinística

P2 · Proposta · Porte X · scripting

**Ponto de partida**  O driver fornece a base temporal da execução. Para criar regras por grafo é preciso definir tipos, fluxo e limites da linguagem.  
[`core/script/driver.go`](../core/script/driver.go)

**Trabalho**  Começar por eventos, condições, valores, ações e espera. Compilar para instruções versionadas com identificação do nó, limite de passos e diagnóstico de ciclos sem espera.

**Aceite**  Reproduzir uma porta com temporizador por código e por grafo. Ambos geram a mesma sequência de ações e um ciclo inválido aponta o nó antes de iniciar a partida.

**Depende de**  —  
**Libera diretamente**  [A04](CATALOGO.md#a04)  
**Referências na matriz**  Extensão do plano  
[Abrir no painel](index.html#W11) · [Índice](#area0)


<a id="area25"></a>
## Studio

<a id="a01"></a>
### A01 · Manipular posição, rotação e escala no espaço 3D

P1 · Parcial · Porte G · editor

**Ponto de partida**  O arraste move o marcador em um plano e só grava ao soltar. Uma seleção pode conter várias entidades, mas o gesto guarda um único identificador.  
[`m11-m12/editor/studio/drag.go`](../m11-m12/editor/studio/drag.go)

**Trabalho**  Desenhar alças de eixo e de plano, anéis de rotação e escala uniforme. Oferecer pivô local ou global e converter o resultado para o espaço do pai sem transformar o filho duas vezes.

**Aceite**  Mover pai e filho selecionados sob escala não uniforme. O filho recebe o deslocamento uma vez, Esc cancela o gesto e desfazer restaura ambos em uma etapa. Testar câmera ortográfica e perspectiva quando disponíveis.

**Depende de**  —  
**Libera diretamente**  [R23](CATALOGO.md#r23)  
**Referências na matriz**  M4a.15, M4b.2  
[Abrir no painel](index.html#A01) · [Índice](#area0)

<a id="a02"></a>
### A02 · Comparar e aplicar alterações de prefabs

P1 · Integrar · Porte G · editor

**Ponto de partida**  O documento expande instâncias aninhadas e mantém referências à base e aos campos tocados. O artista precisa entender o efeito de mudar a origem sobre as outras cópias.  
[`m11-m12/editor/document/prefab.go`](../m11-m12/editor/document/prefab.go)

**Trabalho**  Mostrar base, valor local e valor resolvido por propriedade. Permitir reverter um campo, promover uma mudança à base e revisar a lista de instâncias afetadas antes de gravar.

**Aceite**  Criar três instâncias, uma aninhada e uma com exceção local. Promover a cor de uma, preservar a exceção da outra e desfazer após reabrir. Fonte ausente gera diagnóstico sem apagar a instância.

**Depende de**  —  
**Libera diretamente**  —  
**Referências na matriz**  M4a.1, M4b.4  
[Abrir no painel](index.html#A02) · [Índice](#area0)

<a id="a03"></a>
### A03 · Editar materiais em um grafo com prévia

P2 · Proposta · Porte X · editor + render

**Ponto de partida**  O editor gerencia materiais por GUID e separa cor linear de cor exibida. O mecanismo já aceita programas de material e recarga de shaders.  
[`m11-m12/editor/material/document.go`](../m11-m12/editor/material/document.go)

**Trabalho**  Criar nós tipados para textura, UV, parâmetro, mistura e saídas PBR. Gerar o programa e uma tabela que associe erros do compilador aos nós. Conservar a última versão válida em execução.

**Aceite**  Comparar uma esfera com o material atual e a versão equivalente do grafo. Ciclo, textura ausente e conexão de tipos incompatíveis apontam a origem. Desfazer restaura a aparência sem reiniciar.

**Depende de**  —  
**Libera diretamente**  [R56](CATALOGO.md#r56)  
**Referências na matriz**  M4b.11  
[Abrir no painel](index.html#A03) · [Índice](#area0)

<a id="a04"></a>
### A04 · Desenhar grafos de lógica e depurar conexões no Studio

P2 · Proposta · Porte G · editor

**Ponto de partida**  As ferramentas ao vivo do Studio executam operações delimitadas sobre a seleção. Isso atende a comandos do editor, enquanto um jogo exige eventos, estado e execução em cada passo.  
[`m11-m12/editor/README.md`](../m11-m12/editor/README.md)

**Trabalho**  Criar uma biblioteca pesquisável de nós, conexões tipadas, comentários e agrupamentos. Manter posições e pontos de parada separados da lógica compilada. Associar o rastro de execução do jogo a cada nó e porta para inspecionar valores a cada passo.

**Aceite**  Criar uma alavanca ligada a duas lâmpadas. Alterar apenas a posição dos nós e comparar os dados executáveis antes e depois. Pausar na segunda conexão exibe o estado da primeira lâmpada. Clicar no diagnóstico de uma porta inválida seleciona o nó responsável.

**Depende de**  [W11](CATALOGO.md#w11)  
**Libera diretamente**  —  
**Referências na matriz**  Extensão do plano  
[Abrir no painel](index.html#A04) · [Índice](#area0)

<a id="a05"></a>
### A05 · Inspecionar dependências antes de mover recursos

P1 · Integrar · Porte M · editor + assets

**Ponto de partida**  O navegador indexa caminhos, importadores e GUIDs sem executar uma importação que altere o projeto. Materiais, peças de personagem e cenas podem apontar para o mesmo arquivo por meios diferentes.  
[`m11-m12/editor/browser/browser.go`](../m11-m12/editor/browser/browser.go)

**Trabalho**  Montar índices direto e inverso incluindo referências por caminho. Exibir recursos órfãos, consumidores e referências quebradas. Preparar uma prévia da movimentação com arquivos e vínculos afetados.

**Aceite**  Mover uma textura usada por dois materiais e uma peça usada por dois personagens. Reconstruir em pasta limpa e comparar os vínculos. Interromper antes da confirmação não modifica arquivos.

**Depende de**  —  
**Libera diretamente**  —  
**Referências na matriz**  M4b.3  
[Abrir no painel](index.html#A05) · [Índice](#area0)

<a id="b27"></a>
### B27 · Restaurar painéis, encaixe e densidade entre monitores

P1 · Integrar · Porte M · editor + ui

**Ponto de partida**  O Studio organiza painéis. O calendário distingue redimensionamento, persistência e encaixe por arraste.  
[`m11-m12/editor/layout/layout.go`](../m11-m12/editor/layout/layout.go)

**Trabalho**  Mover divisórias, trocar painéis, salvar a disposição e desconectar o monitor de maior escala. Simular arquivo de layout inválido e recuperar o padrão.

**Aceite**  Nenhum painel necessário fica inacessível. Conteúdo e cursor coincidem a 100%, 150% e 200%. Reabrir preserva a disposição válida e oferece restauração em uma ação.

**Depende de**  —  
**Libera diretamente**  [B46](CATALOGO.md#b46)  
**Referências na matriz**  U3, U11a, U20-restore, U11b, U20, U11c, M4a.4, M4a.16, M4b.7  
[Abrir no painel](index.html#B27) · [Índice](#area0)

<a id="b28"></a>
### B28 · Consolidar edição numérica, cor, arraste e comandos

P1 · Parcial · Porte M · editor + ui

**Ponto de partida**  O inspetor e os controles dependem de eventos de início, atualização, confirmação e cancelamento.  
[`m11-m12/editor/inspector`](../m11-m12/editor/inspector)

**Trabalho**  Aplicar o mesmo contrato a um campo numérico, uma amostra de cor e uma referência arrastada. Verificar teclado, menu, Esc e perda de foco durante a prévia.

**Aceite**  Cem eventos de arraste geram uma edição desfeita de uma vez. Esc produz zero alterações e um recurso de tipo incorreto deixa o valor anterior. Menu e atalho têm o mesmo efeito.

**Depende de**  —  
**Libera diretamente**  —  
**Referências na matriz**  U14a, U13a, U13b, U15, U13c, M4a.7, M4b.3, M4b.11  
[Abrir no painel](index.html#B28) · [Índice](#area0)

<a id="b34"></a>
### B34 · Revisar alterações de recursos e cenas por autor

P2 · Proposta · Porte G · editor + ferramentas

**Ponto de partida**  A resolução de conflitos tem suporte local. Equipes também precisam entender o impacto antes de salvar em conjunto.  
[`m11-m12/editor/document/git_conflict.go`](../m11-m12/editor/document/git_conflict.go)

**Trabalho**  Exibir mudanças semânticas de entidades, prévias de ativos, origem e dependentes. Consultar o estado do provedor e bloquear edição concorrente de binário quando houver reserva explícita.

**Aceite**  Dois autores alteram cenas independentes sem bloqueio indevido. Um binário reservado é sinalizado e o modo desconectado não perde o trabalho nem publica alterações.

**Depende de**  [E07](CATALOGO.md#e07) · [B01](CATALOGO.md#b01)  
**Libera diretamente**  —  
**Referências na matriz**  M5.6  
[Abrir no painel](index.html#B34) · [Índice](#area0)

<a id="b46"></a>
### B46 · Verificar seleção, suspensão e retomada do viewport

P1 · Validar · Porte M · editor + render

**Ponto de partida**  O viewport serve para selecionar e inspecionar a cena. O pacote histórico inclui renderização sob demanda.  
[`m11-m12/editor/studio`](../m11-m12/editor/studio)

**Trabalho**  Sobrepor entidades a profundidades distintas e mover a câmera com escala fracionária. Deixar a janela imóvel, retomar por evento, redimensionar e medir o primeiro quadro.

**Aceite**  A leitura de ID escolhe o objeto visível sob o cursor. A decoração não altera a seleção. Em repouso não há redesenho contínuo sem motivo e o primeiro evento volta a apresentar.

**Depende de**  [B27](CATALOGO.md#b27)  
**Libera diretamente**  —  
**Referências na matriz**  M4a.5, M4a.6, M4a.8, M4b.1, M4b.9  
[Abrir no painel](index.html#B46) · [Índice](#area0)


<a id="area26"></a>
## UI

<a id="a35"></a>
### A35 · Ligar a prévia das telas aos dados e ações do jogo

P1 · Integrar · Porte G · UI + editor

**Ponto de partida**  O Studio edita arquivos .screen do pacote ui/screen e usa valores de exemplo para nomes definidos pelo programa. O pacote gameui possui seu próprio compilador de componentes e vínculos.  
[`m11-m12/editor/docs/screens.md`](../m11-m12/editor/docs/screens.md)

**Trabalho**  Definir quais controles e dados são compartilháveis entre os dois caminhos. Oferecer dados de teste tipados e registro de ações na prévia, sem executar comandos externos. Identificar propriedades sem equivalente antes de exportar. Montar também um inventário por arraste sem escrever código.

**Aceite**  Montar um medidor de vida e menu de pausa com dados conhecidos. Comparar os valores, ações e foco da prévia com os do jogo. Renomear um vínculo deve identificar o controle afetado e impedir uma tradução silenciosa.

**Depende de**  [B16](CATALOGO.md#b16)  
**Libera diretamente**  [B17](CATALOGO.md#b17)  
**Referências na matriz**  GAMEUI-02  
[Abrir no painel](index.html#A35) · [Índice](#area0)

<a id="a36"></a>
### A36 · Verificar navegação e legibilidade em combinações de tela

P1 · Integrar · Porte M · UI + QA

**Ponto de partida**  O roteador restaura foco, consome entradas e permite reduzir o movimento. O Studio já testa o encaixe das telas em três proporções e em uma língua artificial expandida.  
[`gameui/router.go`](../gameui/router.go)

**Trabalho**  Construir testes de percurso por teclado e controle, escala de texto, contraste de estados e movimento reduzido. Listar itens sem caminho de foco ou com rótulo cortado e anexar uma captura por falha. Distinguir os dois sistemas de telas no relatório.

**Aceite**  Em 4 por 3, 16 por 9 e 21 por 9, abrir pausa, entrar nas opções e voltar com textos expandidos. O foco retorna ao item anterior e a tecla de confirmação não alcança o jogo. Uma falha de contraste intencional identifica o par de cores.

**Depende de**  —  
**Libera diretamente**  —  
**Referências na matriz**  GAMEUI-02, GAMEUI-03, U12, U12-pad, M6.9  
[Abrir no painel](index.html#A36) · [Índice](#area0)

<a id="a37"></a>
### A37 · Inspecionar painéis interativos dentro da cena 3D

P2 · Integrar · Porte M · UI + render

**Ponto de partida**  A passagem desenha painéis após o mapeamento de tons e confronta cada pixel com a profundidade da cena. A implementação já permite sondar um ponto de tela.  
[`m11-m12/render/worldui/pass.go`](../m11-m12/render/worldui/pass.go)

**Trabalho**  Exibir no Studio a área de cada painel e o caminho entre pixel, coordenada local e controle. Distinguir painel ocluído, controle desabilitado e disputa de entrada entre dois painéis em vistas distintas.

**Aceite**  Colocar dois painéis atrás de uma coluna e testar a área exposta e a oculta. O clique atinge apenas o painel visível mais próximo. Repetir em duas vistas com escalas diferentes e conferir o identificador retornado.

**Depende de**  [B16](CATALOGO.md#b16)  
**Libera diretamente**  —  
**Referências na matriz**  GAMEUI-04  
[Abrir no painel](index.html#A37) · [Índice](#area0)

<a id="b16"></a>
### B16 · Montar HUD e pausa sem módulos do Studio

P1 · Validar · Porte M · gameui

**Ponto de partida**  O módulo de UI do jogo expõe componentes e navegação. A distribuição deve manter a independência da ferramenta.  
[`gameui/component.go`](../gameui/component.go)

**Trabalho**  Criar um aplicativo mínimo sem janela com HUD e menu, validar caminhos de dados e ciclos entre componentes. Reordenar itens sem trocar suas identidades.

**Aceite**  IDs estáveis preservam foco e estado. O aplicativo compila sem dependência do editor. Ligações inexistentes e referências circulares falham com localização antes do primeiro quadro.

**Depende de**  —  
**Libera diretamente**  [A35](CATALOGO.md#a35) · [A37](CATALOGO.md#a37) · [B17](CATALOGO.md#b17)  
**Referências na matriz**  GAMEUI-01, M3.10  
[Abrir no painel](index.html#B16) · [Índice](#area0)

<a id="b17"></a>
### B17 · Provar foco e consumo de ações durante animações

P1 · Validar · Porte M · gameui + input

**Ponto de partida**  Há um roteador e navegação. Uma confirmação no encerramento do menu pode chegar também ao jogo.  
[`gameui/router.go`](../gameui/router.go)

**Trabalho**  Abrir e fechar pausa com teclado e controle enquanto a transição está em curso. Desconectar o controle e trocar o widget selecionado durante a animação.

**Aceite**  O foco retorna ao controle válido mais próximo. Um comando dispara uma ação. O botão usado para continuar não causa salto ou ataque no primeiro tick do jogo.

**Depende de**  [B16](CATALOGO.md#b16) · [A35](CATALOGO.md#a35)  
**Libera diretamente**  [B31](CATALOGO.md#b31) · [B47](CATALOGO.md#b47)  
**Referências na matriz**  GAMEUI-03, U2, U12, U16, U12-pad, M3.10  
[Abrir no painel](index.html#B17) · [Índice](#area0)

<a id="b29"></a>
### B29 · Validar métricas, escrita bidirecional e fontes de reserva

P1 · Parcial · Porte G · texto + ui

**Ponto de partida**  O calendário registra correção de seleção do cursor e ressalvas de movimento visual para texto bidirecional.  
[`m13-m16/trogon/docs/upstream/README.md`](../m13-m16/trogon/docs/upstream/README.md)

**Trabalho**  Testar árabe com dígitos, português acentuado, emoji composto e japonês. Compartilhar métricas entre medição, quebra e desenho. Verificar movimento, deleção e seleção por agrupamento visual.

**Aceite**  Texto não corta glifos nem divide combinações. Cursor e seleção coincidem em escalas fracionárias. Capturar custos de layout quente e demonstrar reaproveitamento de fontes.

**Depende de**  [B05](CATALOGO.md#b05)  
**Libera diretamente**  [B30](CATALOGO.md#b30)  
**Referências na matriz**  M4-06, U8, U5, U9, U10, U10-editor, U10-game, U5-fix, M3.9, M4a.16, M6.4  
[Abrir no painel](index.html#B29) · [Índice](#area0)

<a id="b30"></a>
### B30 · Localizar um jogo sem reconstruir suas cenas

P2 · Proposta · Porte G · UI + ferramentas

**Ponto de partida**  As telas e o texto fornecem os pontos de consumo. A entrega proposta inclui todo o ciclo de tradução.  
[`gameui/gameui.go`](../gameui/gameui.go)

**Trabalho**  Extrair chaves estáveis, contexto, variáveis e plurais. Importar catálogos, detectar argumentos ausentes e criar idioma de teste expandido. Trocar idioma em execução com reserva por chave.

**Aceite**  Português, idioma da direita para a esquerda e texto expandido mantêm valores, foco e navegação. Uma tradução inválida aponta chave e variável sem deixar a tela vazia.

**Depende de**  [B29](CATALOGO.md#b29)  
**Libera diretamente**  —  
**Referências na matriz**  U10, U10-editor, U10-game, M3.19, M6.4  
[Abrir no painel](index.html#B30) · [Índice](#area0)


<a id="area27"></a>
## VFX

<a id="a31"></a>
### A31 · Montar efeitos com emissores reutilizáveis

P2 · Proposta · Porte G · editor + VFX

**Ponto de partida**  O emissor de CPU gera partículas orientadas para a câmera a partir do passo, do identificador e das propriedades de movimento e aparência. A duração e o tamanho interpolado têm regras fixas.  
[`effects/emitter.go`](../effects/emitter.go)

**Trabalho**  Criar um recurso editável com emissão contínua ou em rajadas, formas de origem, intervalos, curvas de tamanho e opacidade e material por emissor. Mostrar reprodução, pausa e busca em uma cena de teste. Conservar o formato simples como predefinição.

**Aceite**  Reproduzir o exemplo de vapor com os mesmos valores da API. Combinar uma rajada e fumaça contínua. Na mesma semente e instante, salvar e reabrir gera as mesmas posições, idades e contagens.

**Depende de**  —  
**Libera diretamente**  [A32](CATALOGO.md#a32) · [A34](CATALOGO.md#a34)  
**Referências na matriz**  M3.12  
[Abrir no painel](index.html#A31) · [Índice](#area0)

<a id="a32"></a>
### A32 · Desenhar rastros e faixas ao longo de uma trajetória

P2 · Proposta · Porte G · VFX + render

**Ponto de partida**  A passagem atual prepara quadriláteros independentes com mistura aditiva ou por transparência. Um rastro de espada ou de projétil precisa conectar pontos de amostras sucessivas.  
[`m11-m12/render/billboard.go`](../m11-m12/render/billboard.go)

**Trabalho**  Adicionar um caminho de desenho para faixas com largura e cor por idade, distância mínima entre amostras e textura ao longo do percurso. Quebrar o trecho em teletransportes e limitar o histórico por efeito.

**Aceite**  Desenhar uma curva, uma parada e um teletransporte. O rastro não cria ponte entre os extremos do salto e desaparece ao expirar. Girar a câmera ao longo do eixo da faixa não gera valores inválidos.

**Depende de**  [A31](CATALOGO.md#a31)  
**Libera diretamente**  —  
**Referências na matriz**  Extensão do plano  
[Abrir no painel](index.html#A32) · [Índice](#area0)

<a id="a33"></a>
### A33 · Suavizar a interseção de partículas com a cena

P2 · Parcial · Porte M · render

**Ponto de partida**  As partículas podem receber luz e neblina. A geometria opaca limita a visibilidade, mas a profundidade própria da partícula não é escrita para os efeitos posteriores.  
[`m11-m12/render/README.md`](../m11-m12/render/README.md)

**Trabalho**  Ler a profundidade opaca e calcular a distância até o fragmento em unidades da cena. Expor a distância de suavização por material. Manter a opção desligada para sprites que precisam de bordas nítidas.

**Aceite**  Cruzar uma parede com uma nuvem de fumaça. Medir a redução gradual da opacidade na faixa configurada e confirmar que o efeito não atravessa a parede. Com distância zero, recuperar a imagem anterior.

**Depende de**  —  
**Libera diretamente**  [R33](CATALOGO.md#r33) · [R61](CATALOGO.md#r61)  
**Referências na matriz**  Extensão do plano  
[Abrir no painel](index.html#A33) · [Índice](#area0)

<a id="a34"></a>
### A34 · Medir a viabilidade de simulação em GPU

P3 · Investigar · Porte X · VFX + render

**Ponto de partida**  A CPU calcula todas as partículas a cada amostragem e adiciona uma entrada por partícula ao pacote do quadro. Esse caminho permite repetir a amostragem sem uma GPU.  
[`effects/README.md`](../effects/README.md)

**Trabalho**  Prototipar atualização, descarte e contagem em buffers da GPU sem leitura de volta a cada quadro. Comparar com a CPU em cenas idênticas. Separar efeitos puramente visuais de qualquer evento que altere a simulação.

**Aceite**  Registrar tempo de CPU, GPU, memória e tráfego de dados em três volumes de emissão e duas resoluções. Publicar o ponto de equilíbrio ou recomendar manter a CPU. Desligar a nova via preserva o estado de jogo e a reprodução.

**Depende de**  [A31](CATALOGO.md#a31) · [R04](CATALOGO.md#r04)  
**Libera diretamente**  —  
**Referências na matriz**  Extensão do plano  
[Abrir no painel](index.html#A34) · [Índice](#area0)


<a id="area28"></a>
## Vida no mundo

<a id="l01"></a>
### L01 · Escolher recursos por campanha sem alterar jogos existentes

Opcional · P1 · Integrar · Porte M · SDK + editor

**Ponto de partida**  O exemplo nativo Pineford oferece quatro opções independentes na linha de comando, desligadas por padrão. As 16 combinações passaram no teste de estado e recarga. O Studio ainda não expõe essas opções.  
[`village/main.go`](../village/main.go)

**Trabalho**  Mostrar rotinas, passeios, pedidos e objetos persistentes como escolhas independentes. O jogo sem opções deve continuar pelo caminho original. Identificar a seleção no salvamento e preservar o arquivo se ela for incompatível.

**Aceite**  Testar as 16 combinações no jogo integrado. Tudo desligado preserva a rota, o pacote de dados e o custo de referência. Ativar apenas objetos dispensa personagens e relógio de IA.

**Depende de**  —  
**Libera diretamente**  [L02](CATALOGO.md#l02) · [L03](CATALOGO.md#l03) · [L06](CATALOGO.md#l06) · [L07](CATALOGO.md#l07) · [L08](CATALOGO.md#l08) · [L11](CATALOGO.md#l11)  
**Referências na matriz**  Extensão do plano  
[Abrir no painel](index.html#L01) · [Índice](#area0)

<a id="l02"></a>
### L02 · Dar uma rotina diária a cada morador

Opcional · P1 · Integrar · Porte G · IA + editor

**Ponto de partida**  Pineford exibe quatro moradores. Nia e Tom têm turnos de trabalho, pausa e descanso. O jogo começa às oito e permite esperar quatro horas. O exemplo usa rotinas escritas em Go.  
[`village/game.go`](../village/game.go)

**Trabalho**  Editar horários, local de trabalho, descanso e tempo livre. Associar o ID do morador ao personagem visível e ao relógio do jogo. Mostrar a diferença entre viajar para o trabalho e já estar trabalhando.

**Aceite**  Seguir um morador por dois dias. Ele sai de casa, chega ao trabalho, descansa e volta. O início de uma animação de trabalho depende da chegada. Uma escala inválida aponta o horário ou destino.

**Depende de**  [L01](CATALOGO.md#l01)  
**Libera diretamente**  [L04](CATALOGO.md#l04) · [L05](CATALOGO.md#l05) · [L12](CATALOGO.md#l12)  
**Referências na matriz**  Extensão do plano  
[Abrir no painel](index.html#L02) · [Índice](#area0)

<a id="l03"></a>
### L03 · Permitir passeios autônomos entre pontos de interesse

Opcional · P1 · Parcial · Porte G · IA + navegação

**Ponto de partida**  O exemplo já interpola o movimento entre células e mostra os personagens na vila. O percurso depende da semente e da visita. Os agentes ainda não negociam passagem entre si.  
[`village/view.go`](../village/view.go)

**Trabalho**  Aplicar raio permitido, preferências, custos, portas fechadas e desvio local. Permitir passeios sem agenda e agenda sem passeios.

**Aceite**  Observar um morador livre visitar locais diferentes, contornar uma passagem bloqueada ou aguardar se todos os caminhos fecharem. Nenhum salto de posição ou colisão atravessada. Repetir com uma semente fixa.

**Depende de**  [L01](CATALOGO.md#l01)  
**Libera diretamente**  [L12](CATALOGO.md#l12)  
**Referências na matriz**  Extensão do plano  
[Abrir no painel](index.html#L03) · [Índice](#area0)

<a id="l04"></a>
### L04 · Interromper e retomar atividades em resposta a eventos

Opcional · P1 · Parcial · Porte G · IA + gameplay

**Ponto de partida**  A tecla B faz moradores com rotinas procurarem abrigo por 90 segundos. Um evento pode passar de um turno para outro. O alarme é global e ainda não considera a percepção individual.  
[`village/game.go`](../village/game.go)

**Trabalho**  Ligar perigo, pedido de socorro e conversa aos sentidos do personagem. Dar precedência à fuga, expirar estímulos, reservar vagas em abrigo e invalidar uma atividade cujo alvo deixou de existir.

**Aceite**  Acionar um alarme no fim do expediente. Só quem o percebe procura abrigo. Quando acabar, cada morador segue o turno atual. Salvar durante o alarme e repetir sem duplicar a reação.

**Depende de**  [L02](CATALOGO.md#l02)  
**Libera diretamente**  [L12](CATALOGO.md#l12)  
**Referências na matriz**  Extensão do plano  
[Abrir no painel](index.html#L04) · [Índice](#area0)

<a id="l05"></a>
### L05 · Compartilhar recursos e oportunidades entre moradores

Opcional · P2 · Proposta · Porte G · IA + gameplay

**Ponto de partida**  A agenda tem destinos, mas não decide quem usa uma bancada, uma cama ou uma cadeira já ocupada.  
[`worlds/life/life.go`](../worlds/life/life.go)

**Trabalho**  Declarar posições de uso, capacidade e prazo das reservas. Pontuar escolhas por necessidade, preferência e caminhada. Liberar a vaga se o morador desistir, desaparecer ou for interrompido.

**Aceite**  Com dois trabalhadores e uma bancada, apenas um a utiliza. O outro espera ou encontra alternativa. O salvamento no meio da disputa mantém o mesmo vencedor e permite reutilizar a vaga.

**Depende de**  [L02](CATALOGO.md#l02)  
**Libera diretamente**  —  
**Referências na matriz**  Extensão do plano  
[Abrir no painel](index.html#L05) · [Índice](#area0)

<a id="l06"></a>
### L06 · Gerar pedidos com base em quem está no mundo

Opcional · P1 · Parcial · Porte G · gameplay + missões

**Ponto de partida**  Em Pineford, E solicita ou entrega uma carta. O mapa mostra a posição do destinatário e o jogo concede uma moeda na entrega. O teste de reinício verifica a persistência do pedido e da recompensa.  
[`village/game.go`](../village/game.go)

**Trabalho**  Separar oferta, aceite e recusa, guardar o diálogo no diário e permitir desistência. Acrescentar modelos de busca e ajuda com pré-condições, locais elegíveis, alternativas e tempo de espera. Usar os registros do jogo se os demais recursos estiverem desligados.

**Aceite**  Gerar uma entrega com moradores parados e outra com passeios. Exigir presença no endereço atual do destinatário, persistir a aceitação, premiar uma vez e impedir repetição no mesmo dia. Sem candidato, explicar o motivo.

**Depende de**  [L01](CATALOGO.md#l01)  
**Libera diretamente**  [L12](CATALOGO.md#l12)  
**Referências na matriz**  Extensão do plano  
[Abrir no painel](index.html#L06) · [Índice](#area0)

<a id="l07"></a>
### L07 · Simular moradores fora da região visível

Opcional · P1 · Integrar · Porte G · mundos + IA

**Ponto de partida**  Advance salta períodos ociosos e avança trechos inteiros de rota até a próxima decisão. Um teste atravessa meia-noite, alarme e troca de turno. O resultado coincide com o avanço de segundo em segundo.  
[`worlds/life/life.go`](../worlds/life/life.go)

**Trabalho**  Integrar o registro ao carregamento real de terrenos e interiores. Medir o custo de procura de caminhos ao avançar dias e preservar as decisões nas transições de região.

**Aceite**  Viajar para longe, dormir e regressar. Comparar com execução contínua em passos curtos. Mesmos destinos, pedidos e prazos, sem duplicar moradores. Registrar custo para 100 e 1.000 pessoas.

**Depende de**  [L01](CATALOGO.md#l01)  
**Libera diretamente**  [L12](CATALOGO.md#l12)  
**Referências na matriz**  Extensão do plano  
[Abrir no painel](index.html#L07) · [Índice](#area0)

<a id="l08"></a>
### L08 · Manter no chão cada objeto largado

Opcional · P1 · Parcial · Porte G · gameplay + física

**Ponto de partida**  Pineford permite largar uma lanterna e um martelo. A queda usa uma trajetória vertical calculada até o solo. É possível salvar durante a queda e recuperar a mesma imagem. Não há empilhamento físico nem interior.  
[`village/view.go`](../village/view.go)

**Trabalho**  Ligar inventário real, lançamento e repouso físico. Registrar a pose final na região correta. Acrescentar espaços internos distintos, escala, modificadores e objetos em movimento ao salvar. Evitar IDs ligados ao tempo de vida de uma cena.

**Aceite**  Largar duas peças do mesmo tipo em superfícies diferentes. Sair, passar vários dias, reiniciar e comparar ID, estado e pose. Recolher uma deixa apenas a outra. Nenhum limite de tempo remove objetos do jogador.

**Depende de**  [L01](CATALOGO.md#l01)  
**Libera diretamente**  [L09](CATALOGO.md#l09) · [L10](CATALOGO.md#l10)  
**Referências na matriz**  Extensão do plano  
[Abrir no painel](index.html#L08) · [Índice](#area0)

<a id="l09"></a>
### L09 · Restaurar cada objeto uma vez ao voltar à região

Opcional · P1 · Integrar · Porte G · mundos + salvamento

**Ponto de partida**  O exemplo desenha apenas os objetos na vizinhança. TestRestart sai dessa região, retoma uma gravação em outro processo, volta e recolhe uma das duas ferramentas. Não há duplicação.  
[`village/game_test.go`](../village/game_test.go)

**Trabalho**  Usar o ID persistente para criar ou atualizar uma única entidade. Guardar alterações em objetos vindos do cenário para que a geração original não os recoloque no chão. Reconciliar fronteiras, recarga e transferência para contêiner.

**Aceite**  Retirar um objeto original da mesa, largá-lo na região vizinha, cruzar dez vezes a fronteira e reabrir a campanha. Nunca reaparece na mesa. O item existe uma vez no destino ou no inventário.

**Depende de**  [L08](CATALOGO.md#l08)  
**Libera diretamente**  [L12](CATALOGO.md#l12)  
**Referências na matriz**  Extensão do plano  
[Abrir no painel](index.html#L09) · [Índice](#area0)

<a id="l10"></a>
### L10 · Definir quem pode pegar, guardar ou reivindicar objetos

Opcional · P2 · Proposta · Porte G · gameplay + IA

**Ponto de partida**  A posse física é separada da propriedade. A biblioteca não escolhe permissões, punições nem a reação de terceiros.  
[`worlds/life/items.go`](../worlds/life/items.go)

**Trabalho**  Deixar o jogo autorizar ou proibir a coleta por terceiros. Excluir itens protegidos ou de missão da limpeza e da coleta automática. Separar objetos abandonados explicitamente de objetos deixados temporariamente.

**Aceite**  Sem autorização, um morador passa por uma ferramenta do jogador e ela permanece onde estava. Com autorização explícita, uma única pessoa recolhe a ferramenta. Reabrir mostra o portador e proprietário corretos.

**Depende de**  [L08](CATALOGO.md#l08)  
**Libera diretamente**  —  
**Referências na matriz**  Extensão do plano  
[Abrir no painel](index.html#L10) · [Índice](#area0)

<a id="l11"></a>
### L11 · Verificar o salvamento completo no jogo distribuído

Opcional · P1 · Validar · Porte M · QA + SDK

**Ponto de partida**  Pineford grava o estado do jogador, a posição dos personagens, o inventário, os pedidos e as recompensas em um arquivo temporário antes da troca. Os testes recusam arquivo truncado, outra semente ou opções incompatíveis.  
[`village/save.go`](../village/save.go)

**Trabalho**  Gravar a seção opcional junto com a partida numa única operação recuperável. Incluir relógio, pedidos, inventário e entidades. Simular escrita interrompida e troca da semente. Não alterar a última cópia válida.

**Aceite**  Encerrar o programa e abrir em outro processo. Comparar posição, IDs, pedidos e objetos. Uma falha de leitura deixa a partida corrente intacta. Verificar também uma campanha com apenas objetos ativados.

**Depende de**  [L01](CATALOGO.md#l01)  
**Libera diretamente**  [L12](CATALOGO.md#l12)  
**Referências na matriz**  Extensão do plano  
[Abrir no painel](index.html#L11) · [Índice](#area0)

<a id="l12"></a>
### L12 · Provar uma viagem completa com eventos e objetos

Opcional · P1 · Validar · Porte M · QA + gameplay

**Ponto de partida**  Um teste em dois processos já combina alarme, espera, saída da região, entrega e coleta. O exemplo iniciou em Xvfb e o teste de imagem com Vulkan por software confirmou igualdade de pixels ao restaurar o jogo. Falta validar em hardware físico e em uma partida com áudio.  
[`village/game_test.go`](../village/game_test.go)

**Trabalho**  Em uma vila original, acompanhar uma entrega, provocar um alarme, largar duas ferramentas e atravessar uma fronteira. Salvar, fechar, reabrir e procurar o destinatário no novo local. Repetir com cada opção desligada separadamente.

**Aceite**  Concluir a entrega uma vez e verificar os dois objetos. Recolher um, voltar depois de nova viagem e encontrar só o outro. Desligar qualquer recurso preserva os comportamentos contratados pelos recursos restantes.

**Depende de**  [L02](CATALOGO.md#l02) · [L03](CATALOGO.md#l03) · [L04](CATALOGO.md#l04) · [L06](CATALOGO.md#l06) · [L07](CATALOGO.md#l07) · [L09](CATALOGO.md#l09) · [L11](CATALOGO.md#l11)  
**Libera diretamente**  —  
**Referências na matriz**  Extensão do plano  
[Abrir no painel](index.html#L12) · [Índice](#area0)


<a id="area29"></a>
## Áudio

<a id="w35"></a>
### W35 · Medir continuidade espacial de fontes em movimento

P1 · Validar · Porte M · audio3d

**Ponto de partida**  O módulo já testa passagens de fontes e efeito Doppler. A escuta contínua depende também da movimentação do ouvinte e dos limites entre blocos.  
[`audio3d/flyby_test.go`](../audio3d/flyby_test.go)

**Trabalho**  Simular na CPU aproximação, repouso, afastamento, passagem lateral, rotação do ouvinte e teleporte marcado como descontinuidade. Variar o tamanho do bloco e comparar ganho, frequência e posição percebida.

**Aceite**  A frequência segue o sentido previsto antes e depois da passagem. Publicar o maior salto entre blocos, verificar ausência de valores inválidos e confirmar por escuta a direção do movimento.

**Depende de**  [W34](CATALOGO.md#w34)  
**Libera diretamente**  —  
**Referências na matriz**  NEXT-01  
[Abrir no painel](index.html#W35) · [Índice](#area0)

<a id="w36"></a>
### W36 · Combinar salas, obstrução e reverberação nas passagens

P2 · Integrar · Porte G · audio3d

**Ponto de partida**  Waterworks organiza as fontes do ambiente e a pilha de áudio possui geometria, salas e efeitos. A transição entre recintos reúne esses mecanismos.  
[`waterworks/game/sound/scene.go`](../waterworks/game/sound/scene.go)

**Trabalho**  Vincular aberturas ao estado das portas, suavizar ganho direto e envio à reverberação e invalidar os trajetos ao descarregar uma sala. Manter o cálculo de geometria fora da rotina de saída de áudio.

**Aceite**  Gravar a mesma bomba com porta aberta, fechada e durante a travessia. Verificar a ordem esperada dos ganhos, ausência de vozes órfãs e nenhuma alocação na mistura após aquecimento.

**Depende de**  —  
**Libera diretamente**  —  
**Referências na matriz**  M3.8  
[Abrir no painel](index.html#W36) · [Índice](#area0)

<a id="w37"></a>
### W37 · Criar música adaptativa e eventos de som por dados

P2 · Proposta · Porte G · mixer

**Ponto de partida**  O jogo já define eventos sonoros e o Mixer oferece barramentos e efeitos. Uma partitura interativa precisa agendar mudanças no tempo musical.  
[`waterworks/game/sound/cues.go`](../waterworks/game/sound/cues.go)

**Trabalho**  Definir camadas, andamento, compassos, transições e limites de vozes em um recurso validado. Compilar as mudanças antes da mistura e permitir que o estado das bombas controle a intensidade.

**Aceite**  Disparar o mesmo evento em três pontos de um compasso. A camada entra no limite configurado com o mesmo índice de amostra para tamanhos de bloco diferentes e respeita o limite de vozes.

**Depende de**  —  
**Libera diretamente**  —  
**Referências na matriz**  Extensão do plano  
[Abrir no painel](index.html#W37) · [Índice](#area0)
