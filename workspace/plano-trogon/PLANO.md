# Trogon Engine · Plano de engenharia e validação

**17 de dezembro de 2026 · Revisão 3 · Proposta para decisão técnica**

[Painel interativo](index.html) · [Catálogo com as 244 tarefas](CATALOGO.md) · [Matriz de origem](RASTREABILIDADE.md) · [CSV para planejamento](backlog.csv)

## 1. Decisão recomendada

**Começar por [E01](CATALOGO.md#e01).** Há três espaços de trabalho que resolvem combinações diferentes de módulos. Um teste bem-sucedido no ambiente experimental pode desaparecer ao instalar o SDK. O primeiro resultado útil é conseguir reconstruir a mesma versão fora da máquina de desenvolvimento. Em paralelo, preparar o percurso de Waterworks, os casos de edição e as máquinas de teste.

**Primeira entrega jogável proposta** — em Linux amd64, uma pessoa abre o Studio, altera o ambiente visual de uma sala, grava uma rota, testa o jogo, desfaz a edição e gera um pacote que outra pessoa consegue executar. O segundo projeto é um mapa 2D que permite repetir uma falha sem depender de Waterworks. Para cada exemplo, preservar o estado salvo, reproduzir o resultado e explicar divergências. Avaliar Windows, macOS, ARM64 e navegador em linhas separadas.

**O que significa cobertura completa aqui.** A [fila do SDK](../m13-m16/trogon/docs/roadmap.md) tem **58 resultados e os 58 estão mapeados**. A matriz cobre também **82 pacotes históricos** de M3 a M7 e **38 linhas do calendário** associadas a 30 identificadores de dependências externas. Há sobreposição entre essas fontes. A cobertura diz quais perguntas têm um plano de verificação. Ela não mede a porcentagem de engine pronta, a situação de todos os repositórios remotos ou paridade integral com outra engine.

O nome M11 segue a [documentação local de renderização](../m11-m12/README.md). O termo “Electro” não identifica um marco distinto nas fontes usadas. A comparação com a Unreal orienta propostas de produto. Datas de entrega, equipe, orçamento e hardware disponível ainda não foram confirmados. Os marcos históricos M1 e M2 entram pelas pendências transferidas para etapas posteriores.

| Situação de partida | Total | No M11 | Próxima decisão |
|---|---:|---:|---|
| Validar | 73 | 13 | Reproduzir na versão candidata. Aceitar se passar ou abrir o defeito específico. |
| Integrar | 38 | 4 | Conectar o que já existe e mostrar funcionando no consumidor final. |
| Parcial | 57 | 21 | Completar o comportamento descrito e proteger o caminho já suportado. |
| Proposta | 62 | 25 | Confirmar o caso de uso e selecionar uma primeira versão útil. |
| Investigar | 14 | 6 | Fazer um experimento com limite de custo e decidir se vale continuar. |
| **Total** | **244** | **69** | **30 áreas. Os 76 itens de proposta ou pesquisa podem ser recusados ou adiados.** |

Cada registro contém equipe sugerida, prioridade, porte, arquivo ou diretório inicial, evidência disponível, trabalho, critério de aceite, dependências e tarefas liberadas. Os prefixos R, A, W, E e B organizam os dados por origem. Use **Área** para descobrir tudo que pertence a um marco. M11 inclui R01–R66 e B25, B26 e B45.

## 2. O que já existe e o que ainda precisa ser provado

| Frente | Evidência local disponível | O que impede o encerramento |
|---|---|---|
| Integração | O [workspace da raiz](../go.work) usa cópias próprias. [M11–M12](../m11-m12/go.work) parte de editor ee48d05 e render 139ff36. [M13–M16](../m13-m16/go.work) reutiliza essas cópias e inclui o SDK b263ee3 com mudanças locais. | Guardar revisões, arquivos novos, diferenças e grafo de módulos. Verificar a versão que chega ao consumidor com o workspace desligado. E01–E06. |
| Validação | O [relatório existente](../m13-m16/validation.json) registra 41 grupos com 134 ocorrências de testes exigidos no Linux amd64. Há repetição de nomes em contextos diferentes. O [relatório de compilação](../m13-m16/builds.json) lista sete alvos. | Reexecutar na mesma candidata que será distribuída. Um binário compilado pode falhar ao abrir janela, reproduzir áudio ou criar um dispositivo. |
| M11 | Há [volumes](../m11-m12/render/docs/post-processing.md), [escala dinâmica](../m11-m12/render/docs/dynamic-resolution.md), [limites do adaptador](../m11-m12/render/docs/limits.md) e [sombreadores nativos Vulkan](../m11-m12/render/docs/native-shaders.md). Há imagens em lavapipe e RTX 3070 Ti. | Integrar cena, Studio e aplicação, medir em tela física e repetir comparações históricas. DX12 e Metal requerem seus próprios testes. |
| M12 | O [mapa 2D](../m11-m12/editor/docs/2d.md) permite registrar e editar entradas. O relatório inclui plataformas de sentido único, polígonos convexos, corpos rígidos e repetição. | Isolar colisores 2D de 3D, editar contornos e camadas, ajustar movimento por personagem e localizar a primeira divergência. A06–A12. |
| M13 | O [Studio experimental](../m13-m16/README.md) inclui rig, deslocamentos, importação de movimento, chaves, prévia de luz e fala. | Editar a hierarquia e os pesos, reimportar sem perder identidade, conferir GPU e medir diálogo na saída física. A13–A21 e B21. |
| M14 | O [ensaio multijogador](../m13-m16/trogon/docs/multiplayer.md) usou dois processos locais e um convidado ARM64 emulado. Há 120 hashes confirmados iguais até o tick 480. | Repetir em dois computadores, limitar o histórico do anfitrião, comprovar reconexão e evitar eventos duplicados durante a correção. E14–E22 e B22–B24. |
| M15 | A [integração AT-SPI](../m11-m12/editor/docs/accessibility.md) tem ensaio em barramento privado. As ações têm ativação separada. | Testar com Orca em sessão real, abrir modal, editar e cancelar pelo teclado e verificar a leitura do canvas. Tratar Windows e macOS separadamente. A38–A42. |
| M16 | O [verificador](../m13-m16/check/main.go) exige aprovação explícita dos testes selecionados. | Guardar saída, versão e ambiente de cada alvo. Distinguir falha, teste ausente e ambiente indisponível. Fechar por plataforma com E35. |

Os números acima vieram dos arquivos existentes. Pineford e worlds/life têm testes locais adicionais descritos na seção 3. A homologação integral do motor permanece pendente.

## 3. Como executar em ordem

### Critério de prioridade e estimativa

- **P0 · 7 tarefas.** E01, E02, E03, R01 e R02 são a base da recomendação. R08 impede certificar DX12 físico e R09 impede certificar Metal físico. Ambos podem andar em paralelo com Linux. Nenhum dos dois substitui os testes do aplicativo completo.
- **P1 · 151 tarefas.** Confiabilidade e melhorias prioritárias dos fluxos escolhidos. O conjunto de P1 inclui trabalho para várias entregas. Definir a seleção da próxima versão antes de estimar prazo.
- **P2 · 74 tarefas.** Extensões de produção ou alvos adicionais. Para prometer um desses recursos, promover os testes correspondentes a obrigatórios naquela versão.
- **P3 · 12 tarefas.** Pesquisa e investimento de prazo maior. Interromper quando a alternativa existente atender ao caso ou o custo superar o limite definido.

Os portes são relativos. **M** indica uma mudança delimitada ou ensaio reproduzível. **G** pede integração de sistemas ou matriz de execução. **X** pede decomposição e prova técnica antes de aceitar custo de produção. Há 104 M, 120 G e 20 X. Para um G, separar contrato, primeira execução, tratamento de falhas e prova de integração. Para um X, primeiro definir uma cena, uma alternativa simples e um critério de abandono. Medir a capacidade após dois ciclos por porte e por equipe. Dividir o volume selecionado pela vazão observada e somar as esperas de hardware na cadeia dependente. Publicar faixa de previsão, com data de revisão, quando houver esses dados.

### Primeiros dois ciclos propostos

| Frente | Ciclo inicial | Ciclo seguinte | Artefato que libera a próxima etapa |
|---|---|---|---|
| Integração | E01, depois E02 em cópias limpas. Levantar diferenças de forks em B33. | E03, E04, E06 e E05 após W05. | Dois consumidores resolvem as versões pretendidas e conseguem reverter. |
| Render | R01 após E01. Preparar R02, B25 e B26. Reservar as máquinas de R08 e R09. | Executar os pares de desempenho, R03 e R04. Corrigir o primeiro desvio confirmado. | Referência reproduzível, custo por sala e registro dos casos de imagem. |
| Studio | B01, B03, A01 e A06. Preparar projeto mínimo 2D. | B02, B04, A12 e W04 conforme as dependências. | Cena salva intacta após interrupção, conflito e saída do jogo. Rota identifica o erro. |
| Jogo e laboratório | W01, W02, W05 e W34. Preparar os casos M8 e M9. | W06 e W08 após W03. B07 e W40 depois de R01. | Outra pessoa reproduz a falha pela CLI e pelo editor. O passeio preserva os hashes. |
| Plataforma e QA | Conferir disponibilidade de Linux físico, ARM64, Windows, Mac, áudio e leitor de tela. | E23, A38 e as provas nativas liberadas pela candidata. | Uma linha por combinação de versão, sistema, dispositivo, entrada e saída. |

Os ciclos representam a ordem de puxar trabalho. Não há promessa de terminar todas as colunas em duas semanas. Para uma pessoa, seguir E01 → R01 → E02 → E03, intercalando R02 assim que houver monitor e ambiente controlado. Para várias pessoas, separar alterações de contratos compartilhados das mudanças de implementação. Cada revisão precisa de um responsável pela integração.

### Ondas e critérios de passagem

| Onda | Resultado demonstrável | Entrada e caminho de trabalho | Condição de saída |
|---|---|---|---|
| 0 · Base | Uma versão pode ser reconstruída. | E01–E06, B33 e R01. | Grafo de módulos e comandos reproduzidos em cópia limpa. Divergências classificadas. |
| 1 · Confiança | Uma falha de jogo é localizada, corrigida e desfeita. | M3, M4 e M5. W01–W08, B01–B06, B38 e B40–B44. | Um segundo operador repete o primeiro erro. A cena não perde edições. O cancelamento não publica resultados. |
| 2 · Beta focada | Studio e pacote Linux executam os exemplos 3D e 2D. | M11 de base, A06–A12 selecionados, E07–E12, E23 e M15 Linux. | Passar a lista de publicação da seção 8 para a configuração prometida. Demonstrar a rota 2D e os volumes editáveis. |
| 3 · Mundo habitado | O mesmo mundo sustenta passeio, multidão e partida compartilhada. | B07–B24, W15–W29, W38, W40, R66 e E14–E20. | M8 preserva hashes, M9 tem revisão visual e de fala, M10 e M14 convergem entre máquinas. |
| 4 · Produção de conteúdo | Artista cria personagem, material, tela, movimento e sequência sem editar o arquivo à mão. | A01–A05, A13–A37, W09–W14, B27–B36. Desenvolver por exemplo de ponta a ponta. | Um segundo projeto importa os recursos, edita, reproduz, empacota e reverte uma alteração. |
| 5 · Escala e qualidade | Perfis gráficos e simulação adaptam o custo à cena. | R25–R65 selecionados, W18–W37, B37 e B49. | Comparação de imagem e custo aceita por perfil. Cada extensão opcional possui alternativa e limite de memória. |
| 6 · Distribuição ampliada | Cada alvo tem uma versão instalável e um procedimento de recuperação. | E13, E21–E35, A40–A42, B39, B47 e B48 conforme o produto. | Decisão E35 por plataforma. Repetir a cada candidata, inclusive na onda 2. |

Os intervalos indicam famílias de tarefas e podem se sobrepor. A ordem técnica detalhada está nos campos **Depende de** e **Libera diretamente**. O nível do painel é a maior distância até uma tarefa sem pré-requisito registrado. Nível zero não garante que exista aparelho, orçamento ou responsável disponível.

### Vida no mundo como opção de projeto

O [exemplo 3D Pineford](../village/README.md) usa a simulação de worlds/life. Execute `go run . -all` dentro de village para experimentar os quatro recursos. Todos começam desligados. O projeto pode ignorar o pacote inteiro. Não ativar essas opções só porque o jogo usa terrenos, personagens, a renderização M11 ou um nível de qualidade alto.

| Escolha | Comportamento disponível no módulo | Integração pendente |
|---|---|---|
| Rotinas | Turnos diários, destino de trabalho e descanso. Eventos podem interromper a rotina por prazo definido. | [L02](CATALOGO.md#l02), L04 e L05. Ligar percepção, animação e recursos disputados. |
| Passeios | Viagens por estradas entre pontos alcançáveis, com uma pausa de 15 segundos. Funcionam mesmo sem horários. | [L03](CATALOGO.md#l03) e L07. Tratar bloqueios, desvio local e carregamento de regiões distantes. |
| Pedidos dinâmicos | Um recado usa duas pessoas presentes no mundo. O destinatário pode mudar de lugar. Entrega e espera são registradas. | [L06](CATALOGO.md#l06). Acrescentar diário, recusa e outros tipos de objetivo. |
| Objetos persistentes | A posição e a rotação de cada pilha no exterior sobrevivem a uma recarga. O objeto pode ser recolhido uma única vez. | [L08](CATALOGO.md#l08) a L11. Acrescentar colisão entre itens, interiores e permissões. |

O teste de [L12](CATALOGO.md#l12) em dois processos recuperou a entrega e dois objetos. Apenas um objeto ficou no chão após a coleta. A janela abriu em Xvfb com Vulkan por software. O Studio e a execução em máquina física ainda precisam de validação. Esta linha de trabalho é independente do aceite do M11. Uma campanha criada com outras opções deve continuar disponível sem sobrescrever seus dados. Mudar opções durante uma partida existente ainda não é suportado.

## 4. M11 em profundidade

**Recursos gráficos opcionais.** A proposta mantém a geometria virtualizada e a iluminação global dinâmica independentes e desligadas por padrão. Testar as quatro combinações. O perfil básico deve continuar usando os níveis de detalhe e as sondas existentes, sem reservar memória para as alternativas desligadas. As duas técnicas ainda são trabalho futuro.

**Primeiro objetivo de produto** — uma sala com dois volumes de cor editáveis, uma câmera de jogo e outra de prévia, texto em resolução nativa e medição que explique por que o quadro ficou lento. O artista deve conseguir mudar o ambiente e recuperar a cena anterior. O jogador precisa poder reduzir o custo sem perder a legibilidade da interface.

| Sequência técnica | Implementação e ensaio | Decisão para avançar |
|---|---|---|
| [R01](CATALOGO.md#r01) → [R02](CATALOGO.md#r02) e R03–R05 | Congelar revisão, rota, resolução, monitor, versão do driver e preset. Relacionar entrada, tick, preparação, submissão, GPU e apresentação por identificador de quadro. | Onde a apresentação real não puder ser observada, declarar a última etapa medida. Nunca estimar latência física apenas pelo tempo da CPU. |
| B25, B26 e R06–R15 | Isolar diferenças de imagem e ciclo de vida. Verificar propriedade do dispositivo, filas, limites e perda de superfície. Rodar as duas variantes de shader separadamente. | Manter o caminho portátil em DX12 e Metal até haver imagem equivalente, execução nativa e recuperação sem vazamento. |
| R16–R20 e R64 | Medir compilação fria, antecipar variantes, controlar descarte, mips e alvos temporários. Ligar o tempo medido ao controlador por renderizador. | Alternar 100%, 75% e 50% de cada dimensão. UI e coordenadas do ponteiro permanecem na saída. Amostra inválida não pode induzir oscilação de escala. |
| R21 → R22 → [R23](CATALOGO.md#r23) → R24 | Serializar forma, extensão, prioridade, transição e parâmetros do volume. Extrair por mundo e câmera. Editar alças, duplicar, cancelar, desfazer e reabrir. | Comparar [frio](../m11-m12/looks/cool.png), [neutro](../m11-m12/looks/neutral.png) e [quente](../m11-m12/looks/warm.png). Testar sobreposição, empate e câmera fora da região. |
| R25–R28, R62 e R65 | Adicionar perfis reutilizáveis, tabela de cor, medição de exposição, captura por lente e saída HDR opcional. | Selecionar o espaço de cor de cada etapa. Medir em monitor compatível e exercitar monitor SDR, troca de tela e preferências de conforto. |
| R29 → R30 → R31/R32 → R33 → [R34](CATALOGO.md#r34) | Reservar histórico por vista e gerar velocidades. Começar por geometria rígida, acrescentar pele e vegetação, resolver desoclusões e transparência e só então ampliar a resolução. R35 usa o mesmo movimento. | Mostrar recorte de cerca, cabelo, partículas e texto em movimento. Corte, teleporte e mudança de escala não reutilizam pixels inválidos. Comparar nitidez, rastros e custo com a opção simples. |
| R36–R42 | Validar descarte atual antes de criar hierarquias, páginas e representação distante. Verificar limites de deformação com animações extremas e testar câmera rápida. | Não aceitar buracos na geometria. Orçamento de memória e fila de leitura devem continuar limitados quando a câmera cruza células em sequência. |
| R43–R51, B45 | Referência de materiais, irradiância dinâmica, reflexos, personagens em raios, sombras estáveis e pesquisa de páginas. | Medir com cena imóvel, porta abrindo e luz em movimento. Mostrar vazamento, custo de atualização e efeito das capacidades opcionais. |
| R52–R61, R63 e R66 | Névoa, ciclo solar, clima, água, cabelo, pele, decalques e partículas. Priorizar R55 e R59, que tratam limitações documentadas hoje. | Conservar uma cena de controle por efeito. Aprovar os detalhes em movimento e verificar uma multidão no perfil econômico. |

### Protocolo de desempenho e imagem

1. **Fixar o experimento.** Compilar ambas as versões antes. Gravar processador, placa, memória, driver, modo de energia, monitor, taxa, sincronização, tamanho da janela, preset, cena, semente e comandos. Separar partida fria, execução aquecida e falta de recursos.
2. **Executar pares comparáveis.** Adotar inicialmente o [método histórico](../migration/god3-final/docs/blueprint/13-roadmap.md) de 10 segundos de aquecimento e 30 segundos de rota para o teste de intervalo. Proponho seis pares alternando a ordem A/B e B/A por configuração. Informar os atrasos máximos mesmo quando outra atividade invalidar uma sessão. Repetir o par afetado.
3. **Distinguir as métricas.** Relatar p50, p95, p99, p99,9 e máximo do intervalo exibido, além de custo CPU, GPU por passe, espera, ticks por quadro, bytes alocados, memória gráfica e contagem de chamadas. O p99 marca o ponto abaixo do qual se encontram cerca de 99% das amostras. 16,67 ms a 60 Hz e 33,33 ms a 30 Hz são orçamentos ilustrativos. Definir o alvo por perfil antes de medir.
4. **Comparar com a referência correta.** Para a simulação, igualar ticks e comandos. Para imagem, igualar câmera, instante, exposição e resolução. Diferenciar comparações de pixels exatos, tolerância declarada e avaliação humana. Registrar hashes antigo e novo, justificativa e revisor antes de trocar uma referência.
5. **Decidir.** Falha funcional, corrupção ou memória sem limite bloqueia a configuração. Se o ruído impedir a conclusão sobre velocidade, manter o resultado inconclusivo. Para uma mudança opcional, conservar a versão anterior até medir benefício e custo com o mesmo conteúdo.

| Medida existente | Como interpretar e repetir |
|---|---|
| [Waterworks em Xvfb](../m11-m12/render/docs/native-shaders.md) · p99 mediano de 57,906 ms na base e 59,275 ms no M11, com uma execução em 239,838 ms | As séries têm condições de carga e contagens de ticks diferentes. Não atribuir a diferença ao novo renderizador sem R02. Comparar o estado no mesmo tick. |
| [Corredor 6](../m11-m12/README.md) · 1.977 de 42.074 grupos de triângulos visíveis, descarte de 95,3% | Repetir R36 com o descarte desligado como referência. O mínimo de 70% pertence a esse caso específico e exige equivalência visual. |
| [Quatro referências e ciclo Vulkan](../m13-m16/trogon/docs/upstream/README.md) | B25 compara 72, 79, 137 e 62 pixels históricos acima do erro 8 com o limite de 36. A última referência teve SSIM de 0,98352, abaixo de 0,990. B26 repete 32 criações para investigar a falha histórica na 19ª solicitação. |
| [Multidão do M9](../m13-m16/trogon/docs/roadmap.md) · RTX 3070 Ti a 1080p, sem janela | Três séries de 250 quadros, p99 mediano de 7,12 ms na multidão e 6,55 ms no rosto. O heap da GPU relatado foi de 380 MiB. Identificar o que o contador inclui antes de comparar com VRAM total ou heap do processo. |

## 5. Referências da Unreal e decisões para a Trogon

Os links da primeira coluna apontam para referências funcionais da Epic. Geometria virtualizada e iluminação global dinâmica têm nomes descritivos e são propostas opcionais, desativadas por padrão e independentes entre si. As entregas propostas têm arquitetura e testes próprios. O plano não pressupõe compatibilidade de projetos, arquivos, interfaces ou implementação interna.

| Referência funcional | Primeira entrega útil na Trogon | Trabalho posterior e limite |
|---|---|---|
| [Efeitos de pós-processamento](https://dev.epicgames.com/documentation/en-us/unreal-engine/post-process-effects-in-unreal-engine) | R21–R24, editar no nível e conferir o resultado no jogo. | R25–R28, compartilhar perfis e calibrar cor e câmera. |
| [Resolução dinâmica](https://dev.epicgames.com/documentation/en-us/unreal-engine/dynamic-resolution-in-unreal-engine) e [reconstrução temporal](https://dev.epicgames.com/documentation/en-us/unreal-engine/temporal-super-resolution-in-unreal-engine) | R04 e R20, controlar escala com custo observado. | R29–R34, tratar movimento, transparência e mudanças de histórico. Desativar se causar rastros que prejudiquem o jogo. |
| Geometria virtualizada | R36–R38, testar grupos deformados e preparar níveis hierárquicos. | R39–R42, comparar páginas por demanda com LOD convencional em disco lento e memória limitada. |
| Iluminação global dinâmica | R43–R46, atualizar luz indireta de uma sala e resolver falhas de reflexo. | R47–R48, comparar proxies e raios acelerados. Continuar oferecendo sondas e modo portátil. |
| [Mapas virtuais de sombra](https://dev.epicgames.com/documentation/en-us/unreal-engine/virtual-shadow-maps-in-unreal-engine) | R49–R50, explicar seleção e estabilizar cascatas. | R51, medir páginas em distrito denso antes de substituir a abordagem simples. |
| [World Partition](https://dev.epicgames.com/documentation/en-us/unreal-engine/world-partition-in-unreal-engine) | W16–W19, B07 e B08, controlar fontes de carregamento e preservar alterações por região. | W20, B34, B36 e R41, coordenadas distantes, colaboração, pincéis e detalhe distante. |
| [Blueprints](https://dev.epicgames.com/documentation/en-us/unreal-engine/blueprints-visual-scripting-in-unreal-engine) | W11 e A04, desenhar a regra de uma porta e depurar sua execução por tick. | W10 e W14, recarga e habilidades. Garantir os mesmos eventos no jogo e na repetição. |
| [Control Rig](https://dev.epicgames.com/documentation/en-us/unreal-engine/control-rig-in-unreal-engine) | A13–A16, editar hierarquia e conferir a deformação real. | A22–A26, estados, cinemática inversa e transferência de movimento. Não alterar o resultado físico só para corrigir a pose. |
| [Sequencer e produção cinematográfica](https://dev.epicgames.com/documentation/en-us/unreal-engine/cinematics-and-movie-making-in-unreal-engine) | A27–A29, montar diálogo com cortes, legendas e retorno ao jogo. | A30 e R62, renderizar quadros e áudio com relógio controlado. |
| [Niagara](https://dev.epicgames.com/documentation/en-us/unreal-engine/creating-visual-effects-in-niagara-for-unreal-engine) | A31–A33, compor emissores e suavizar contato. | A34 e R61, trilhas complexas, custo de GPU e interação com a lente. |
| [Unreal Insights](https://dev.epicgames.com/documentation/en-us/unreal-engine/unreal-insights-in-unreal-engine) | R03–R05 e E30, localizar uma travada em um quadro. | R64 e E29, cruzar ciclos de memória, GPU, coleta de lixo e trabalho assíncrono. |

Outros investimentos foram separados no catálogo. Incluem física de veículos e destruição, memória de IA, consultas espaciais, música adaptativa, mapas em camadas, tradução, extensões, atualizações diferenciais e servidor dedicado. Para avaliar um novo pedido, registrar o problema do criador ou jogador, um exemplo mínimo, a alternativa que já funciona e a mudança mensurável esperada. Plataformas móveis, consoles, XR, produção virtual e serviços comerciais não têm compromisso de entrega nesta revisão. Precisariam de alvo, caso de uso e matriz de testes próprios.

## 6. Demonstrações que encerram cada fluxo

| Fluxo | Sequência de aceitação | Falha que precisa ser detectada |
|---|---|---|
| Waterworks e laboratório | Rodar a sessão gravada, localizar o primeiro desvio e exportar um caso para outra cópia. No exemplo do fusível, mostrar a mudança no tick 529 antes da falha de objetivo no 729. | Falta de captura, semente diferente ou saída com dados privados. W01–W08 e W39. |
| Studio e agentes | Interromper uma edição em duas salas, recuperar o histórico, comparar duas propostas e desfazer por autor. Percorrer 4–6 e verificar 7–8 com propostas locais. | Conflito silencioso, comando duplicado ou estado simulado gravado no documento. B01–B05, B40–B42 e W04. |
| Terreno e interiores | Com a mesma semente, sair do centro, alcançar cada marco e restaurar na metade do passeio. Comparar janela, execução sem janela e restauração. Executar cem sementes para as estradas. | Fresta, degrau impossível, chave atrás da própria porta ou terreno reconstruído sem alteração. B07–B15 e W40. |
| Personagem e multidão | Reimportar um preset, dirigir corpo, olhar e boca, caminhar sobre rampa, iniciar fala aos dez segundos e retomar movimento. Repetir para cem agentes. | Troca indevida de identidade, pernas atravessando piso, fala defasada ou queda visual repentina de detalhe. B18–B21, R66 e W38. |
| Rede | Colocar amd64 e ARM64 físicos em rede. Fixar a definição de atraso no relatório, distinguindo ida e volta de atraso por sentido. Testar 100 ms e perda de 5%, desconexão, reentrada e atraso além da janela de histórico. | Primeiro tick divergente, efeito repetido, crescimento ilimitado de histórico ou cliente sem caminho de retorno. B22–B24 e E14–E20. |
| M12 | Jogar o mapa lateral e o de vista superior, inserir um obstáculo só em 3D e repetir 15 sementes. Comparar escala inteira e fracionária, sobreposição e clique. Gravar, cancelar, salvar, reabrir e alterar uma entrada. | Colisor fantasma, posição diferente depois de recarregar ou erro mostrado apenas no fim da rota. A06–A12 e B15. |
| UI e áudio | Desenhar vida e inventário, navegar com controle e teclado, testar textos longos em 16:9, 21:9 e 4:3. Ouvir uma fala, desconectar a saída física e registrar dez minutos de continuidade. | Foco perdido, ação duplicada, texto cortado, ausência de retomada ou perda de áudio sem diagnóstico. B16, B17, B29–B31 e W34–W38. |
| Acessibilidade | Usar Orca para abrir cena, selecionar, editar um campo, cancelar uma janela modal e voltar à cena. Repetir no adaptador correspondente dos sistemas prometidos. | Controle sem nome, valor privado exposto, ação sem consentimento ou foco preso. A38–A42. |
| Distribuição | Criar projeto em pasta limpa, converter ativos, empacotar, instalar, jogar, salvar e reverter uma atualização com o perfil preservado. | Dependência oculta de workspace, recurso antigo no cache, pacote inconsistente ou salvamento inacessível. E05, E07–E13, B39 e B48. |

## 7. Matriz de máquinas e comandos

Consultar a [matriz de plataformas do SDK](../m13-m16/trogon/docs/platforms.md) como referência inicial. Em cada célula indicar **compilado**, **executado em ambiente virtual**, **medido no alvo**, **falhou** ou **sem ensaio**, com link para o relatório da mesma revisão. Resultados de bibliotecas e testes do aplicativo devem permanecer separados.

| Alvo | Condições necessárias para declarar suporte no plano |
|---|---|
| Linux amd64 · software e lavapipe | Testes sem janela, alocação e imagens de controle. Registrar o adaptador selecionado. Xvfb serve ao teste funcional de janela. |
| Linux amd64 · Vulkan físico | RTX como referência, ampliar para AMD e Intel com R10. X11, Wayland e XWayland em sessões distintas. Verificar início no GNOME, ponteiro a 150%, foco, apresentação, áudio e leitor de tela. |
| Linux ARM64 físico | Rodar sem variável de emulação, comparar hashes com amd64 e testar uma conexão em rede. Declarar separadamente o suporte gráfico e de entrada. |
| Windows amd64 e ARM64 | Um relatório por arquitetura. DX12 físico, inicialização limpa, DPI, teclado, áudio, instalação, recuperação de janela e controle assistivo quando oferecido. Identificar WARP separadamente. |
| macOS Apple Silicon e Intel | Metal físico para o chip anunciado, dimensionamento, filas, liberação de recursos, áudio e distribuição. Uma execução virtual não certifica os dois chips. |
| Web js/wasm | Abrir em navegador identificado, observar primeiro gesto e áudio, persistência, perda de foco, restauração e custo de carregamento. Manter explícitas as limitações do backend. |

### Receitas para executar durante a implementação

A partir da raiz, em cópia de trabalho preparada, utilizar os comandos abaixo como entradas para os ensaios. Eles não foram executados para gerar este plano. Consultar as [instruções de M11–M12](../m11-m12/README.md) e de [M13–M16](../m13-m16/README.md) para requisitos de sessão gráfica, Go e dispositivos.

```sh
# Seleção de módulos com e sem o workspace
(cd m13-m16/trogon && go env GOWORK && go list -m all)
(cd m13-m16/trogon && GOWORK=off go list -m all)

# Verificador integrado e compilação cruzada, em execuções separadas
(cd m13-m16 && go test ./check)
(cd m13-m16 && go run ./check)
(cd m13-m16 && go run ./check -builds-only)

# Vulkan, amostra de câmera e sobreposição 2D
(cd m13-m16 && go run ./check -vulkan -matrix)
(cd m11-m12/render && CGO_ENABLED=0 go run ./cmd/looks)
(cd m11-m12/render && CGO_ENABLED=0 go test -count=1 -v ./scene2d)
(cd m11-m12/render && CGO_ENABLED=0 go run ./cmd/scene2d -integer -3d)

# Studio e exemplo da rede pública
(cd m11-m12/editor && CGO_ENABLED=0 go run ./cmd/editor -scene scenes/platform.scene)
(cd m13-m16 && CGO_ENABLED=0 go run ./trogon/examples/multiplayer)
```

Em **m13-m16**, executar `go run ./check -dx12` no Windows, `go run ./check -metal` no macOS e `go run ./check -arm64 -udp` em ARM64 nativo com `TROGON_QEMU_AARCH64` ausente. O parâmetro `-udp` inicia processos locais. E15 exige ainda ligação real entre máquinas. O parâmetro `-atspi` requer o barramento privado e as [dependências de acessibilidade](../m11-m12/editor/docs/accessibility.md). Guardar saída padrão, erros, versão e código de saída separadamente. Uma prova obrigatória pulada continua pendente.

## 8. Regras para encerrar trabalho e publicar

### Registro mínimo de uma execução

| Campo | Conteúdo a anexar à tarefa |
|---|---|
| Identidade | ID, resultado de origem, revisão por módulo, mudanças locais relevantes, responsável e revisor. |
| Ambiente | Sistema, arquitetura, Go, placa, driver, tela, backend real, resolução, preset e condição física ou emulada. |
| Preparação | Projeto, recurso e seu hash, semente, rota, comando, configuração e regra de sucesso definida antes do teste. |
| Resultado | Valor esperado e observado, unidade, série bruta, imagem ou captura, primeiro quadro ou tick diferente, log sem dados privados. |
| Controle | Caso negativo que deve falhar, teste da versão anterior, efeito de desativar a função e prova de que o caminho existente continua operacional. |
| Decisão | Aceito, falhou, bloqueado, adiado ou descartado com motivo. Anexar próximo responsável, procedimento de reversão e condição para reabrir. |

### Riscos que mudam a decisão

| Sinal de risco | Resposta operacional | Condição para liberar |
|---|---|---|
| Só funciona na cópia experimental | Repetir em módulo isolado e guardar o grafo efetivo. Revisar E01–E05. | Dois consumidores externos resolvem as versões corretas. |
| Dados perdidos ao salvar, importar ou interromper | Suspender o fluxo afetado, reproduzir em cópia descartável e proteger o último documento válido. | B01–B04 passam após falhas induzidas e reinício. |
| Desempenho muda entre execuções | Separar aquecimento, compilação, driver e espera de apresentação. Preservar todas as observações. | R02 e E29 com orçamento acordado, amostras comparáveis e explicação dos extremos. |
| Imagem nova mascara defeito | Congelar a referência, comparar o primeiro passe divergente e pedir revisão visual. | B25 ou caso correspondente com hashes e parecer humano. |
| Cliente diverge ou acumula memória | Localizar o primeiro estado diferente, limitar histórico e ensaiar retorno desde ponto de controle. | E16–E18 e B24 repetidos com falha intencional detectada. |
| Hardware ou integração externa indisponível | Registrar alvo como sem prova e manter a alternativa já validada. | Evidência nativa ou retirada explícita da alegação de suporte. |
| Solução avançada ultrapassa custo | Confinar o experimento a uma opção desligada por padrão e comparar com o método simples. | Ganho observável na cena de uso, custo dentro do perfil e reversão testada. |

### Lista de publicação por plataforma

- [ ] A candidata é reconstruível e cada dependência externa tem versão e procedência identificadas.
- [ ] Os testes exigidos passam explicitamente. Os negativos detectam o defeito introduzido. As imagens alteradas foram revisadas.
- [ ] Os exemplos selecionados abrem fora do repositório e os dados de usuário sobrevivem a interrupção e reversão.
- [ ] A matriz tem evidência de dispositivo para cada alegação feita. Entrada, apresentação, áudio e acessibilidade estão discriminados.
- [ ] O ensaio prolongado de E28 e os orçamentos de E29 têm resultados. A proposta recupera o mínimo histórico de dez mil passos por mundo sem janela e quatro horas em janela em cada configuração gráfica de referência.
- [ ] Pacote, guia, revisão, notas de incompatibilidade e procedimento de retorno concordam. Conferir a [política de versões](../m13-m16/trogon/docs/versions.md).
- [ ] O responsável de E35 registra decisão por alvo, com bloqueios e motivo de cada exclusão. Uma célula sem teste continua sem teste.

## 9. Uso e manutenção

1. Abra o [painel](index.html) e selecione **Só M11** ou pesquise um ID como **M8-03**. Clique nas dependências para navegar. **Sem bloqueio registrado** considera somente as relações do plano e as evidências locais.
2. O painel inicia sem marcações de execução. Ao registrar uma evidência, inclua revisão, ambiente, resultado e referência ao relatório. Os registros ficam no navegador e podem ser exportados e importados em JSON. Não há envio de dados, login ou sincronização. A contagem registra anotações e não concede aprovação automática.
3. Para revisar a cobertura, abra a [matriz](RASTREABILIDADE.md). Um resultado pode exigir várias tarefas e uma tarefa pode atender a várias fontes. Uma extensão sugerida só entra na publicação por decisão explícita.
4. A fonte das tarefas está em [dados](dados/). Os arquivos JSONL têm um objeto por linha. As tabelas de correspondência usam um ID de origem seguido dos IDs de trabalho e uma descrição. Depois de editar, rode `python3 plano-trogon/gerar.py` na raiz e `python3 plano-trogon/gerar.py --check` para verificar os artefatos. A geração requer Python 3.10 ou superior e markdown-it-py 4.0.0. A leitura dispensa instalação. Revisar manualmente os totais deste documento ao mudar o escopo.
5. O catálogo e o CSV são gerados. O CSV usa UTF-8 e separador de ponto e vírgula. Os links para evidências do repositório pressupõem que a pasta do plano esteja na raiz da Trogon. O painel e os textos de planejamento são legíveis offline. As referências externas requerem internet.
