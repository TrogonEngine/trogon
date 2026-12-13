# Trogon · Ferramentas de criação

[Roadmap e rascunhos de issues](roadmap.md) · [Divisão dos repositórios](repositories.md) · [Exemplo do Ridgeline](../examples/ridgeline/README.md)

A primeira demonstração proposta é uma vila atravessada por uma estrada. O criador gera o terreno, fixa uma casa à mão e muda a densidade das árvores. Uma personagem indica o caminho até a casa. O jogador conversa com ela e acompanha o objetivo no HUD. Um teste automático confirma que a estrada continua livre após a mudança.

**O que roda hoje** é o protótipo do Switchyard com o exemplo do Ridgeline. Juntos, geram alturas, classificam o terreno e preservam um corredor. O designer visual, a edição de personagens e a geração de mundos completos estão no roteiro. A vila é uma meta de integração.

## 1. Trogon Switchyard · grafos de geração procedural

No Switchyard, cada nó transforma dados. O Ridgeline liga esses nós para gerar terrenos, distribuir objetos e reservar caminhos. Outro projeto poderá usar o mesmo mecanismo para distribuir objetos em interiores ou variar a vegetação em uma área desenhada à mão.

No [protótipo](../switchyard/graph.go), cada nó tem um nome estável, entradas ordenadas e uma função. O compilador valida o grafo inteiro, rejeita ciclos e referências ausentes e executa apenas o que alimenta as saídas escolhidas. Uma amostra aleatória depende da semente, do nó, das coordenadas globais e do canal. Mudar a ordem de visita das células preserva o resultado. Renomear o identificador de um nó aleatório muda sua sequência.

| Etapa | O que o criador poderá fazer | Como verificar |
| --- | --- | --- |
| SWITCHYARD-01 | Ligar pontos, transformações, atributos, curvas, superfícies e volumes em subgrafos reutilizáveis | Reutilizar um dispersor na floresta e em uma estante. Uma conexão incompatível identifica os dois pinos |
| SWITCHYARD-02 | Regenerar somente a área afetada, com limites de memória e tempo | Trocar a ordem das regiões e a quantidade de trabalhadores. Comparar IDs e resultados. Cancelar sem alterar a cena |
| SWITCHYARD-03 | Inspecionar valores intermediários, custo de cada nó e diferenças na cena antes de aplicar | Alterar um parâmetro, manter a casa marcada como manual e desfazer a aplicação inteira em um passo |
| SWITCHYARD-04 | Pedir ao Codex ou Claude Code uma variação dentro de limites explícitos | Comparar a mesma lista de sementes, mostrar a pior regressão e aguardar aprovação. Testar com respostas locais na CI |

O editor manterá o grafo como documento. A prévia será descartável. Ao aplicar, uma camada gerada registrará a origem de cada instância. Uma edição manual poderá fixar uma instância ou excluir uma área. O teste de regressão deve guardar a semente, o hash do grafo, as versões dos recursos, a região e o primeiro nó divergente.

## 2. Trogon Ridgeline · terrenos e mapas

A geração de mapas 3D começa pela topografia e pelas restrições de jogo. Árvores e rochas entram depois que as rotas essenciais estão reservadas. O mesmo desenho lógico poderá alimentar uma projeção 2D.

| Etapa | Entrega | Falha que deve aparecer no editor |
| --- | --- | --- |
| RIDGELINE-01 | Terreno em blocos, água, biomas, materiais e níveis de detalhe | Fenda entre blocos ou normal descontínua na mudança de detalhe |
| RIDGELINE-02 | Estradas, trilhas e pontos de interesse com navegação | A semente produz uma subida fora do limite do personagem. Marcar a célula e a regra responsável |
| RIDGELINE-03 | Interiores modulares, encaixes, portas e objetivos | A chave ficou atrás da própria porta. Rejeitar a proposta antes de modificar a cena |
| RIDGELINE-04 | Adaptadores para tiles 2D e prefabs 3D | Uma rota deixa de alcançar o mesmo objetivo nas duas projeções |

O [exemplo executável](../examples/ridgeline/main.go) usa uma faixa reta reservada em Z = 0. Ele ainda não resolve declives, pontes, colisões, rotas em malha ou carregamento ao redor do jogador.

## 3. Trogon Bezel · interfaces para jogos

No Bezel, o criador poderá montar um HUD sobre uma cena em execução, simular diferentes estados do jogador e testar a navegação sem sair da prévia. O Trogon já tem contratos para painéis, HUD, textos e ações. O novo designer deve compartilhar com o jogo as regras de layout, escala e foco.

| Etapa | Entrega | Demonstração proposta |
| --- | --- | --- |
| BEZEL-01 | Árvore de componentes, âncoras, margens, estilos, dados observáveis e eventos tipados | Um teste sem janela mede a posição do HUD e detecta uma referência de dados inválida |
| BEZEL-02 | Paleta e hierarquia à esquerda, canvas ao centro, propriedades à direita e prévia em diferentes resoluções | Arrastar uma barra, ligá-la à vida do jogador, trocar o idioma e conferir os limites em 4:3, 16:9 e 21:9 |
| BEZEL-03 | Linha do tempo, transições, foco, teclado, controle e redução de movimento | Fechar o inventário devolve o foco ao jogo sem disparar a ação de confirmação novamente |
| BEZEL-04 | Componentes interativos sobre superfícies 3D e na tela | Um terminal atrás de uma parede não recebe cliques. O mesmo componente funciona no HUD |

O runtime deve carregar as telas sem importar o aplicativo de edição. O módulo proposto se chama `bezel`. O repositório `ui` atual continua sendo o fork da biblioteca de widgets.

## 4. Trogon Marrow · criação e animação de personagens

O primeiro objetivo é criar uma personagem editável que anda, olha para o interlocutor e reproduz uma fala sincronizada. Usar um personagem original ou licenciado para os testes e registrar a procedência de cada parte.

| Etapa | Entrega | Verificação |
| --- | --- | --- |
| MARROW-01 | Importar corpo, rosto, rig, alvos de deformação facial, olhos, dentes, cabelo e roupa | A reimportação mantém nomes, IDs e encaixes. Uma pose de referência incompatível gera diagnóstico |
| MARROW-02 | Adaptar movimentos entre proporções, combinar expressões, piscar, olhar e sincronizar visemas | Pausar e buscar um trecho da fala preserva o sincronismo em até um quadro de animação |
| MARROW-03 | Sombreamento de pele, olhos e cabelo com qualidade escalável | Medir tempo de quadro e VRAM em close e multidão na RTX. Revisar visualmente as transições |
| MARROW-04 | Editor de rosto e corpo, roupas, penteados, expressões e prévia de diálogo | Salvar uma personagem, reabrir e desfazer uma troca de roupa sem duplicar as malhas de origem |

## Sequência proposta

1. Começar com SWITCHYARD-01, BEZEL-01 e MARROW-01 em paralelo. Cada contrato tem seu próprio exemplo mínimo.
2. Usar SWITCHYARD-02 e RIDGELINE-01 para gerar terreno contínuo. Desenvolver o canvas de UI e a animação facial nos respectivos módulos.
3. Integrar o editor de grafos e validar as rotas da vila. Testar a interface com teclado e controle e revisar as capturas da personagem.
4. Permitir sugestões dos agentes em cópias da cena. Registrar a comparação, pedir aprovação e aplicar com undo. Waterworks permanece um exemplo independente.

Os nomes `switchyard`, `ridgeline`, `bezel` e `marrow` são candidatos a módulos separados. Cada proposta aponta para o repositório atual que consegue demonstrar a primeira entrega.
